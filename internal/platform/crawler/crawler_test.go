package crawler

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeResolver struct {
	ptr     map[string][]string
	forward map[string][]string
	ptrErr  error
	calls   atomic.Int32
}

func (r *fakeResolver) LookupAddr(_ context.Context, addr string) ([]string, error) {
	r.calls.Add(1)
	if r.ptrErr != nil {
		return nil, r.ptrErr
	}
	names, ok := r.ptr[addr]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
	}
	return names, nil
}

func (r *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	raw, ok := r.forward[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	ips := make([]netip.Addr, 0, len(raw))
	for _, s := range raw {
		ips = append(ips, netip.MustParseAddr(s))
	}
	return ips, nil
}

func newTestVerifier(r Resolver) (*Verifier, *time.Time) {
	v := NewVerifier(r)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	v.now = func() time.Time { return now }
	return v, &now
}

func TestIsSearchBot(t *testing.T) {
	t.Parallel()
	r := &fakeResolver{
		ptr: map[string][]string{
			"66.249.66.1":  {"crawl-66-249-66-1.googlebot.com."},
			"66.249.66.2":  {"rate-limited-proxy-66-249-66-2.google.com."},
			"5.255.253.1":  {"5-255-253-1.spider.yandex.com."},
			"2a02:6b8::1":  {"spider-2a02-6b8--1.yandex.ru."},
			"203.0.113.1":  {"crawl.evilgooglebot.com."},
			"203.0.113.2":  {"googlebot.com."},
			"203.0.113.3":  {"vm.bc.googleusercontent.com."},
			"203.0.113.4":  {"crawl-fake.googlebot.com."},
			"203.0.113.5":  {"host.example.com.", "CRAWL-203-0-113-5.GoogleBot.com."},
			"203.0.113.6":  {"yandex.ru.attacker.net."},
			"198.51.100.1": {"crawl-198-51-100-1.googlebot.com."},
			"2001:db8::1":  {"crawl.googlebot.com."},
			"203.0.113.7":  {"crawl-unresolvable.googlebot.com."},
			"192.0.2.10":   {"crawl-192-0-2-10.yandex.net."},
		},
		forward: map[string][]string{
			"crawl-66-249-66-1.googlebot.com":           {"66.249.66.1"},
			"rate-limited-proxy-66-249-66-2.google.com": {"66.249.66.2"},
			"5-255-253-1.spider.yandex.com":             {"5.255.253.1"},
			"spider-2a02-6b8--1.yandex.ru":              {"2a02:6b8::1"},
			"crawl.evilgooglebot.com":                   {"203.0.113.1"},
			"googlebot.com":                             {"203.0.113.2"},
			"vm.bc.googleusercontent.com":               {"203.0.113.3"},
			"crawl-fake.googlebot.com":                  {"66.249.66.99"}, // forward does not confirm
			"crawl-203-0-113-5.googlebot.com":           {"203.0.113.5"},
			"yandex.ru.attacker.net":                    {"203.0.113.6"},
			"crawl-198-51-100-1.googlebot.com":          {"::ffff:198.51.100.1"},
			"crawl.googlebot.com":                       {"2001:db8::1"},
			"crawl-192-0-2-10.yandex.net":               {"192.0.2.10"},
		},
	}
	v, _ := newTestVerifier(r)
	for ip, want := range map[string]bool{
		"66.249.66.1":        true,
		"66.249.66.2":        true,
		"5.255.253.1":        true,
		"2a02:6b8::1":        true,
		"203.0.113.1":        false, // not a label boundary
		"203.0.113.2":        false, // bare apex
		"203.0.113.3":        false, // Google Cloud customers
		"203.0.113.4":        false, // PTR alone proves nothing
		"203.0.113.5":        true,  // any matching PTR, case-insensitive
		"203.0.113.6":        false,
		"198.51.100.1":       true, // IPv4-mapped forward answer
		"2001:db8::1":        true,
		"203.0.113.7":        false, // forward lookup fails
		"203.0.113.8":        false, // no PTR
		"::ffff:192.0.2.10":  true,  // IPv4-mapped client address
		"":                   false,
		"not-an-ip":          false,
		"fe80::1%eth0":       false,
		"66.249.66.1, 1.2.3": false,
	} {
		if got := v.IsSearchBot(context.Background(), ip); got != want {
			t.Errorf("IsSearchBot(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestIsSearchBotCachesResults(t *testing.T) {
	t.Parallel()
	r := &fakeResolver{
		ptr:     map[string][]string{"66.249.66.1": {"crawl-66-249-66-1.googlebot.com."}},
		forward: map[string][]string{"crawl-66-249-66-1.googlebot.com": {"66.249.66.1"}},
	}
	v, now := newTestVerifier(r)
	ctx := context.Background()
	for range 3 {
		if !v.IsSearchBot(ctx, "66.249.66.1") {
			t.Fatal("robot not verified")
		}
		if v.IsSearchBot(ctx, "203.0.113.1") {
			t.Fatal("unknown IP verified")
		}
	}
	if n := r.calls.Load(); n != 2 {
		t.Fatalf("lookups = %d, want 2 (one per IP)", n)
	}
	*now = now.Add(rejectedTTL)
	v.IsSearchBot(ctx, "203.0.113.1")
	v.IsSearchBot(ctx, "66.249.66.1")
	if n := r.calls.Load(); n != 3 {
		t.Fatalf("lookups = %d, want 3: only the rejection expired", n)
	}
	*now = now.Add(verifiedTTL)
	v.IsSearchBot(ctx, "66.249.66.1")
	if n := r.calls.Load(); n != 4 {
		t.Fatalf("lookups = %d, want 4 after the verification expired", n)
	}
}

func TestIsSearchBotRetriesSoonAfterDNSFailure(t *testing.T) {
	t.Parallel()
	r := &fakeResolver{ptrErr: &net.DNSError{Err: "i/o timeout", IsTimeout: true}}
	v, now := newTestVerifier(r)
	ctx := context.Background()
	for range 2 {
		if v.IsSearchBot(ctx, "66.249.66.1") {
			t.Fatal("DNS failure must not verify")
		}
	}
	if n := r.calls.Load(); n != 1 {
		t.Fatalf("lookups = %d, want 1", n)
	}
	*now = now.Add(failedTTL)
	r.ptrErr = errors.New("temporary")
	v.IsSearchBot(ctx, "66.249.66.1")
	if n := r.calls.Load(); n != 2 {
		t.Fatalf("lookups = %d, want a retry after %v", n, failedTTL)
	}
}

func TestIsSearchBotSharesConcurrentLookups(t *testing.T) {
	t.Parallel()
	r := &fakeResolver{
		ptr:     map[string][]string{"66.249.66.1": {"crawl-66-249-66-1.googlebot.com."}},
		forward: map[string][]string{"crawl-66-249-66-1.googlebot.com": {"66.249.66.1"}},
	}
	v := NewVerifier(r)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if !v.IsSearchBot(context.Background(), "66.249.66.1") {
				t.Error("robot not verified")
			}
		})
	}
	wg.Wait()
}

func TestStoreIsBounded(t *testing.T) {
	t.Parallel()
	v, now := newTestVerifier(&fakeResolver{})
	base := netip.MustParseAddr("10.0.0.0")
	addr := base
	for range maxEntries {
		v.store(addr, false, time.Minute)
		addr = addr.Next()
	}
	v.store(addr, true, time.Minute)
	if _, found := v.cached(addr); found {
		t.Fatal("cache grew past its bound")
	}
	*now = now.Add(time.Minute)
	v.store(addr, true, time.Minute)
	if ok, found := v.cached(addr); !found || !ok {
		t.Fatal("expired entries were not swept")
	}
}

func TestNilVerifier(t *testing.T) {
	t.Parallel()
	var v *Verifier
	if v.IsSearchBot(context.Background(), "66.249.66.1") {
		t.Fatal("nil verifier recognised a robot")
	}
}
