// Package crawler recognises search engine robots by forward-confirmed reverse DNS, the
// method Google and Yandex document: the PTR record of the IP must lie in the engine's
// domain and that host name must resolve back to the same IP. The User-Agent is not
// used: anyone can send it, and the SSR server does not forward it to the API anyway.
package crawler

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// domains are the PTR domains of Googlebot and YandexBot. googleusercontent.com is left
// out on purpose: Google Cloud VMs get PTR records there, so any customer could pass.
var domains = []string{"googlebot.com", "google.com", "yandex.ru", "yandex.net", "yandex.com"}

const (
	lookupTimeout = 2 * time.Second
	verifiedTTL   = 6 * time.Hour
	rejectedTTL   = time.Hour
	// failedTTL is short: a DNS outage must not lock a real robot out for an hour.
	failedTTL = time.Minute
	// maxEntries bounds memory when many distinct IPs reach the check.
	maxEntries = 10_000
)

// Resolver is the part of *net.Resolver the verifier needs.
type Resolver interface {
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type entry struct {
	ok      bool
	expires time.Time
}

// Verifier caches results per IP in memory and runs one lookup per IP at a time.
type Verifier struct {
	resolver Resolver
	now      func() time.Time
	group    singleflight.Group

	mu    sync.Mutex
	cache map[netip.Addr]entry
}

func NewVerifier(resolver Resolver) *Verifier {
	return &Verifier{resolver: resolver, now: time.Now, cache: make(map[netip.Addr]entry)}
}

// IsSearchBot reports whether ip belongs to Googlebot or YandexBot. Any lookup error
// counts as "no". A nil Verifier recognises nobody.
func (v *Verifier) IsSearchBot(ctx context.Context, ip string) bool {
	if v == nil {
		return false
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if ok, cached := v.cached(addr); cached {
		return ok
	}
	// The lookup outlives a canceled request so that concurrent callers share its result.
	res, _, _ := v.group.Do(addr.String(), func() (any, error) {
		if ok, cached := v.cached(addr); cached {
			return ok, nil
		}
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTimeout)
		defer cancel()
		ok, ttl := v.verify(lookupCtx, addr)
		v.store(addr, ok, ttl)
		return ok, nil
	})
	return res.(bool)
}

func (v *Verifier) verify(ctx context.Context, addr netip.Addr) (bool, time.Duration) {
	names, err := v.resolver.LookupAddr(ctx, addr.String())
	if err != nil {
		if isNotFound(err) {
			return false, rejectedTTL
		}
		return false, failedTTL
	}
	failed := false
	for _, name := range names {
		host := strings.ToLower(strings.TrimSuffix(name, "."))
		if !inDomains(host) {
			continue
		}
		ips, err := v.resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			failed = failed || !isNotFound(err)
			continue
		}
		for _, ip := range ips {
			if ip.Unmap() == addr {
				slog.Default().Info("search engine crawler verified", "ip", addr.String(), "host", host)
				return true, verifiedTTL
			}
		}
	}
	if failed {
		return false, failedTTL
	}
	return false, rejectedTTL
}

// inDomains matches whole labels: "crawl-1.googlebot.com" passes, "evilgooglebot.com"
// and the bare apex do not.
func inDomains(host string) bool {
	for _, d := range domains {
		if strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func isNotFound(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}

func (v *Verifier) cached(addr netip.Addr) (ok, found bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	e, found := v.cache[addr]
	if !found {
		return false, false
	}
	if !v.now().Before(e.expires) {
		delete(v.cache, addr)
		return false, false
	}
	return e.ok, true
}

func (v *Verifier) store(addr netip.Addr, ok bool, ttl time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	if len(v.cache) >= maxEntries {
		for k, e := range v.cache {
			if !now.Before(e.expires) {
				delete(v.cache, k)
			}
		}
		// Still full: skip caching rather than evict verified robots.
		if len(v.cache) >= maxEntries {
			return
		}
	}
	v.cache[addr] = entry{ok: ok, expires: now.Add(ttl)}
}
