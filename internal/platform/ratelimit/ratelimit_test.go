package ratelimit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/http/httperr"
)

func newClient(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return server, client
}

func TestHitSetsWindowEvenWhenRequestIsCanceled(t *testing.T) {
	t.Parallel()
	server, client := newClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	n, err := hit(ctx, client, "rl:203.0.113.1", time.Minute)
	if err != nil || n != 1 {
		t.Fatalf("hit = %d, %v", n, err)
	}
	if ttl := server.TTL("rl:203.0.113.1"); ttl != time.Minute {
		t.Fatalf("ttl = %v, want %v", ttl, time.Minute)
	}
}

func TestHitKeepsWindowAndRepairsKeyWithoutTTL(t *testing.T) {
	t.Parallel()
	server, client := newClient(t)
	ctx := context.Background()

	if _, err := hit(ctx, client, "rl:a", time.Minute); err != nil {
		t.Fatal(err)
	}
	server.FastForward(30 * time.Second)
	n, err := hit(ctx, client, "rl:a", time.Minute)
	if err != nil || n != 2 {
		t.Fatalf("hit = %d, %v", n, err)
	}
	if ttl := server.TTL("rl:a"); ttl != 30*time.Second {
		t.Fatalf("window was extended: ttl = %v", ttl)
	}

	if err := server.Set("rl:stuck", "467"); err != nil {
		t.Fatal(err)
	}
	if _, err := hit(ctx, client, "rl:stuck", time.Minute); err != nil {
		t.Fatal(err)
	}
	if ttl := server.TTL("rl:stuck"); ttl != time.Minute {
		t.Fatalf("stuck key ttl = %v, want %v", ttl, time.Minute)
	}
}

func TestAllowCountsPerKey(t *testing.T) {
	t.Parallel()
	_, client := newClient(t)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		ok, err := Allow(ctx, client, "rl:u1", 2, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if want := i <= 2; ok != want {
			t.Fatalf("attempt %d: ok = %v, want %v", i, ok, want)
		}
	}
	if ok, _ := Allow(ctx, client, "rl:u2", 2, time.Hour); !ok {
		t.Fatal("other key must have its own window")
	}
}

func TestGuestsLimitsOnlyRequestsWithoutAuthorization(t *testing.T) {
	t.Parallel()
	_, client := newClient(t)
	mw := Guests(client, "views", 2, time.Hour)
	ok := mw(func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	run := func(auth string) error {
		req := httptest.NewRequest(http.MethodPut, "/", nil)
		req.Header.Set(echo.HeaderXRealIP, "203.0.113.7")
		if auth != "" {
			req.Header.Set(echo.HeaderAuthorization, auth)
		}
		return ok(echo.New().NewContext(req, httptest.NewRecorder()))
	}
	for i := range 2 {
		if err := run(""); err != nil {
			t.Fatalf("guest request %d: %v", i, err)
		}
	}
	err := run("")
	var he *httperr.Error
	if !errors.As(err, &he) || he.Status != http.StatusTooManyRequests {
		t.Fatalf("over the limit: %v", err)
	}
	if err := run("Bearer x"); err != nil {
		t.Fatalf("signed-in request was limited: %v", err)
	}
}

func TestGuestsFailsClosedOnRedisError(t *testing.T) {
	t.Parallel()
	server, client := newClient(t)
	server.Close()
	mw := Guests(client, "views", 10, time.Hour)
	req := httptest.NewRequest(http.MethodPut, "/", nil)
	err := mw(func(echo.Context) error { return nil })(echo.New().NewContext(req, httptest.NewRecorder()))
	var he *httperr.Error
	if !errors.As(err, &he) || he.Status != http.StatusServiceUnavailable {
		t.Fatalf("err = %v, want 503", err)
	}
}

func TestMiddlewareAsksExemptOnlyOverTheLimit(t *testing.T) {
	t.Parallel()
	_, client := newClient(t)
	var asked []string
	exempt := func(_ context.Context, ip string) bool {
		asked = append(asked, ip)
		return ip == "66.249.66.1"
	}
	h := Middleware(client, 1, time.Minute, exempt)(func(c echo.Context) error { return c.NoContent(http.StatusNoContent) })
	run := func(ip string) error {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(echo.HeaderXRealIP, ip)
		return h(echo.New().NewContext(req, httptest.NewRecorder()))
	}
	for _, ip := range []string{"66.249.66.1", "203.0.113.9"} {
		if err := run(ip); err != nil {
			t.Fatalf("%s first request: %v", ip, err)
		}
	}
	if len(asked) != 0 {
		t.Fatalf("exempt asked under the limit: %v", asked)
	}
	if err := run("66.249.66.1"); err != nil {
		t.Fatalf("exempt IP was limited: %v", err)
	}
	err := run("203.0.113.9")
	var he *httperr.Error
	if !errors.As(err, &he) || he.Status != http.StatusTooManyRequests {
		t.Fatalf("over the limit: %v", err)
	}
	if len(asked) != 2 {
		t.Fatalf("asked = %v", asked)
	}

	nilExempt := Middleware(client, 1, time.Minute, nil)(func(echo.Context) error { return nil })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(echo.HeaderXRealIP, "66.249.66.1")
	if err := nilExempt(echo.New().NewContext(req, httptest.NewRecorder())); !errors.As(err, &he) {
		t.Fatalf("nil exempt must not let anyone pass: %v", err)
	}
}
