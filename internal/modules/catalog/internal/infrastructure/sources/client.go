// Package sources reads titles from the sites a person may link to. Every address is built
// from a constant host and a checked number; an answer is untrusted input.
package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"review-api/internal/modules/catalog/contract"
)

const (
	requestTimeout  = 6 * time.Second
	maxResponseSize = 4 << 20

	defaultPause = time.Minute
	maxPause     = 10 * time.Minute
)

var errNotFound = errors.New("not found at the source")

type client struct {
	http      *http.Client
	userAgent string

	mu sync.Mutex
	// pausedUntil holds the hosts that asked to wait.
	pausedUntil map[string]time.Time
}

func newClient(siteURL string) *client {
	agent := "review-hub-bot/1.0"
	if siteURL = strings.TrimSpace(siteURL); siteURL != "" {
		agent += " (+" + siteURL + ")"
	}
	return &client{
		http: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		userAgent:   agent,
		pausedUntil: map[string]time.Time{},
	}
}

func (c *client) get(ctx context.Context, address string, params url.Values, out any) error {
	if len(params) > 0 {
		address += "?" + params.Encode()
	}
	return c.json(ctx, http.MethodGet, address, "", nil, out)
}

func (c *client) postJSON(ctx context.Context, address string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	return c.json(ctx, http.MethodPost, address, "application/json", raw, out)
}

func (c *client) postForm(ctx context.Context, address string, form url.Values, out any) error {
	return c.json(ctx, http.MethodPost, address, "application/x-www-form-urlencoded", []byte(form.Encode()), out)
}

// json fails with errNotFound for 404 and with contract.ErrSourceUnavailable for everything
// that is not a readable answer.
func (c *client) json(ctx context.Context, method, address, contentType string, body []byte, out any) error {
	res, err := c.do(ctx, method, address, contentType, body)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return errNotFound
	default:
		return unavailable("%s: status %d", res.Request.URL.Host, res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseSize+1))
	if err != nil {
		return unavailable("%s: %v", res.Request.URL.Host, err)
	}
	if len(raw) > maxResponseSize {
		return unavailable("%s: answer is too large", res.Request.URL.Host)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return unavailable("%s: unexpected answer", res.Request.URL.Host)
	}
	return nil
}

// isImage tells whether the address answers with a picture. No answer means no picture.
func (c *client) isImage(ctx context.Context, address string) bool {
	res, err := c.do(ctx, http.MethodHead, address, "", nil)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode == http.StatusOK && strings.HasPrefix(res.Header.Get("Content-Type"), "image/")
}

func (c *client) do(ctx context.Context, method, address, contentType string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	host := req.URL.Host
	if c.paused(host) {
		return nil, unavailable("%s: asked to wait", host)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, unavailable("%v", err)
	}
	if res.StatusCode == http.StatusTooManyRequests {
		c.pause(host, res.Header.Get("Retry-After"))
	}
	return res, nil
}

func (c *client) paused(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.pausedUntil[host])
}

func (c *client) pause(host, retryAfter string) {
	wait := defaultPause
	if seconds, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && seconds >= 0 {
		wait = min(time.Duration(min(seconds, 3600))*time.Second, maxPause)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pausedUntil[host] = time.Now().Add(wait)
}

func unavailable(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{contract.ErrSourceUnavailable}, args...)...)
}
