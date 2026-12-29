package yookassa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
)

const (
	testShop  = "shop-100500"
	testKey   = "test_key_that_must_not_leak"
	paymentID = "1da5c87d-0984-50e8-a7f3-8de646dd9ec9"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(testShop, testKey, "https://app.example.com/some/path?x=1")
	c.base = srv.URL
	return c
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func checkAuth(t *testing.T, r *http.Request) {
	t.Helper()
	if shop, key, ok := r.BasicAuth(); !ok || shop != testShop || key != testKey {
		t.Errorf("%s %s: wrong basic auth", r.Method, r.URL.Path)
	}
}

func readJSON(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	return body
}

func TestNewClientTalksToYooKassaOnly(t *testing.T) {
	t.Parallel()
	c := NewClient(testShop, testKey, "https://app.example.com")
	if c.base != "https://api.yookassa.ru/v3" || c.http.Timeout != 10*time.Second {
		t.Fatalf("base = %s, timeout = %v", c.base, c.http.Timeout)
	}
}

func TestCreate(t *testing.T) {
	t.Parallel()
	user := uuid.New()
	var keys []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		checkAuth(t, r)
		if r.Method != http.MethodPost || r.URL.Path != "/payments" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s %s", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		keys = append(keys, r.Header.Get("Idempotence-Key"))
		want := map[string]any{
			"amount":      map[string]any{"value": "99.00", "currency": "RUB"},
			"capture":     true,
			"description": "review-hub ultimate, 30 days",
			"confirmation": map[string]any{
				"type": "redirect", "return_url": "https://app.example.com/ultimate",
			},
			"metadata": map[string]any{"user_id": user.String()},
		}
		if got := readJSON(t, r); !reflect.DeepEqual(got, want) {
			t.Errorf("body = %v, want %v", got, want)
		}
		answer(http.StatusOK, `{"id":"`+paymentID+`","status":"pending","amount":{"value":"99.00","currency":"RUB"},
			"confirmation":{"type":"redirect","confirmation_url":"https://yoomoney.ru/checkout?orderId=1"}}`)(w, r)
	})
	for range 2 {
		link, err := c.Create(context.Background(), user)
		if err != nil || link != "https://yoomoney.ru/checkout?orderId=1" {
			t.Fatalf("link = %q, %v", link, err)
		}
	}
	for _, key := range keys {
		if _, err := uuid.Parse(key); err != nil {
			t.Errorf("idempotence key = %q", key)
		}
	}
	if keys[0] == keys[1] {
		t.Error("every payment needs its own idempotence key")
	}
}

func TestCreateRefusesUnsafeLinks(t *testing.T) {
	t.Parallel()
	for _, link := range []string{"", "http://yoomoney.ru/x", "javascript:alert(1)", "https://", "/checkout"} {
		c := testClient(t, answer(http.StatusOK, `{"confirmation":{"type":"redirect","confirmation_url":"`+link+`"}}`))
		if got, err := c.Create(context.Background(), uuid.New()); err == nil || got != "" {
			t.Errorf("%q: link = %q, err = %v", link, got, err)
		}
	}
}

func TestPayment(t *testing.T) {
	t.Parallel()
	user := uuid.New()
	paidAt := time.Date(2026, 12, 29, 11, 52, 31, 827_000_000, time.UTC)
	for name, tc := range map[string]struct {
		body string
		want ports.CardPayment
	}{
		"succeeded": {
			`{"id":"` + paymentID + `","status":"succeeded","amount":{"value":"99.00","currency":"RUB"},"paid":true,
				"captured_at":"2026-12-29T11:52:31.827Z","metadata":{"user_id":"` + user.String() + `","other":null}}`,
			ports.CardPayment{ID: paymentID, Status: "succeeded", Currency: "RUB", Amount: 9900, UserID: user, PaidAt: paidAt},
		},
		"refunded": {
			`{"id":"` + paymentID + `","status":"succeeded","amount":{"value":"99.00","currency":"RUB"},
				"refunded_amount":{"value":"10.50","currency":"RUB"},
				"captured_at":"2026-12-29T11:52:31.827Z","metadata":{"user_id":"` + user.String() + `"}}`,
			ports.CardPayment{ID: paymentID, Status: "succeeded", Currency: "RUB", Amount: 9900, Refunded: 1050, UserID: user, PaidAt: paidAt},
		},
		"not ours": {
			`{"id":"` + paymentID + `","status":"pending","amount":{"value":"0.01","currency":"USD"}}`,
			ports.CardPayment{ID: paymentID, Status: "pending", Currency: "USD", Amount: 1},
		},
		"bad user id": {
			`{"id":"` + paymentID + `","status":"pending","amount":{"value":"1.00","currency":"RUB"},"metadata":{"user_id":"42"}}`,
			ports.CardPayment{ID: paymentID, Status: "pending", Currency: "RUB", Amount: 100},
		},
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			checkAuth(t, r)
			if r.Method != http.MethodGet || r.URL.Path != "/payments/"+paymentID {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			answer(http.StatusOK, tc.body)(w, r)
		})
		if got, err := c.Payment(context.Background(), paymentID); err != nil || got != tc.want {
			t.Errorf("%s: payment = %+v, %v, want %+v", name, got, err, tc.want)
		}
	}
}

func TestPaymentRefusesUnexpectedAnswers(t *testing.T) {
	t.Parallel()
	body := func(id, amount string) string {
		return `{"id":"` + id + `","status":"succeeded","amount":{"value":"` + amount + `","currency":"RUB"}}`
	}
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"another payment": {http.StatusOK, body(uuid.NewString(), "99.00")},
		"bad amount":      {http.StatusOK, body(paymentID, "99")},
		"not json":        {http.StatusOK, "<html>"},
		"too large":       {http.StatusOK, body(paymentID, "99.00") + strings.Repeat(" ", 1<<20)},
		"server error":    {http.StatusInternalServerError, body(paymentID, "99.00")},
	} {
		c := testClient(t, answer(tc.status, tc.body))
		if got, err := c.Payment(context.Background(), paymentID); err == nil || errors.Is(err, contract.ErrNotFound) {
			t.Errorf("%s: payment = %+v, err = %v", name, got, err)
		}
	}
	c := testClient(t, answer(http.StatusNotFound, `{"type":"error","code":"not_found"}`))
	if _, err := c.Payment(context.Background(), paymentID); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("404: err = %v", err)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	t.Cleanup(target.Close)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	})
	if _, err := c.Payment(context.Background(), paymentID); err == nil || followed {
		t.Fatalf("err = %v, followed = %v", err, followed)
	}
}

func TestErrorsHideSecretsAndProviderText(t *testing.T) {
	t.Parallel()
	c := testClient(t, answer(http.StatusUnauthorized,
		`{"type":"error","code":"invalid_credentials","description":"Invalid API key `+testKey+` of `+testShop+`"}`))
	closed := NewClient(testShop, testKey, "https://app.example.com")
	closed.base = "http://127.0.0.1:1"
	for name, client := range map[string]*Client{"refused": c, "no connection": closed} {
		_, createErr := client.Create(context.Background(), uuid.New())
		_, readErr := client.Payment(context.Background(), paymentID)
		_, refundErr := client.Refund(context.Background(), ports.CardPayment{ID: paymentID, Amount: 9900, Currency: "RUB"})
		_, listErr := client.Succeeded(context.Background(), time.Now())
		for _, err := range []error{createErr, readErr, refundErr, listErr} {
			if err == nil {
				t.Errorf("%s: no error", name)
				continue
			}
			for _, secret := range []string{testKey, testShop, "Invalid API key"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("%s: error reveals %q: %v", name, secret, err)
				}
			}
		}
	}
}

func TestRefund(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		refunded int
		want     string
	}{"whole": {0, "99.00"}, "rest": {1050, "88.50"}} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			checkAuth(t, r)
			if r.Method != http.MethodPost || r.URL.Path != "/refunds" || r.Header.Get("Idempotence-Key") != "refund:"+paymentID {
				t.Errorf("%s: request = %s %s %q", name, r.Method, r.URL.Path, r.Header.Get("Idempotence-Key"))
			}
			want := map[string]any{
				"payment_id": paymentID, "amount": map[string]any{"value": tc.want, "currency": "RUB"},
			}
			if got := readJSON(t, r); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: body = %v, want %v", name, got, want)
			}
			answer(http.StatusOK, `{"id":"r1","payment_id":"`+paymentID+`","status":"pending"}`)(w, r)
		})
		status, err := c.Refund(context.Background(), ports.CardPayment{
			ID: paymentID, Amount: 9900, Refunded: tc.refunded, Currency: "RUB",
		})
		if err != nil || status != "pending" {
			t.Errorf("%s: status = %q, %v", name, status, err)
		}
	}
}

func TestSucceeded(t *testing.T) {
	t.Parallel()
	item := func(id, amount string) string {
		return `{"id":"` + id + `","status":"succeeded","amount":{"value":"` + amount + `","currency":"RUB"}}`
	}
	oldest, middle, newest := uuid.NewString(), uuid.NewString(), uuid.NewString()
	var cursors []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		checkAuth(t, r)
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/payments" || q.Get("status") != "succeeded" ||
			q.Get("captured_at.gte") != "2026-12-26T09:00:00Z" || q.Get("limit") != "100" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		cursors = append(cursors, q.Get("cursor"))
		if q.Get("cursor") == "" {
			answer(http.StatusOK, `{"type":"list","items":[`+item(newest, "99.00")+`,`+item(middle, "odd")+`],"next_cursor":"next & more"}`)(w, r)
			return
		}
		answer(http.StatusOK, `{"type":"list","items":[`+item(oldest, "99.00")+`]}`)(w, r)
	})
	since := time.Date(2026, 12, 26, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	got, err := c.Succeeded(context.Background(), since)
	if want := []string{oldest, middle, newest}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("payments = %q, %v, want %q", got, err, want)
	}
	if !reflect.DeepEqual(cursors, []string{"", "next & more"}) {
		t.Fatalf("cursors = %q", cursors)
	}
}

func TestSucceededRefusesItemsWithoutID(t *testing.T) {
	t.Parallel()
	for _, item := range []string{`{}`, `{"id":"../refunds"}`, `{"id":1}`} {
		c := testClient(t, answer(http.StatusOK, `{"type":"list","items":[{"id":"`+paymentID+`"},`+item+`]}`))
		if got, err := c.Succeeded(context.Background(), time.Now()); err == nil {
			t.Errorf("%s: payments = %q", item, got)
		}
	}
}

func TestSucceededStopsOnEndlessPages(t *testing.T) {
	t.Parallel()
	c := testClient(t, answer(http.StatusOK, `{"type":"list","items":[],"next_cursor":"same"}`))
	if _, err := c.Succeeded(context.Background(), time.Now()); err == nil {
		t.Fatal("no error")
	}
}

func TestKopecks(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]int{
		"99.00": 9900, "0.01": 1, "0.00": 0, "0.29": 29, "1000.10": 100010, "9999999.99": 999999999,
	} {
		got, err := parseKopecks(value)
		if err != nil || got != want {
			t.Errorf("%s = %d, %v, want %d", value, got, err, want)
		}
		if back := formatKopecks(got); back != value {
			t.Errorf("%s formatted as %s", value, back)
		}
	}
	for _, value := range []string{
		"", "99", "99.", "99.0", "99.000", ".99", "-99.00", "+99.00", "099.00", " 99.00", "99.00 ", "99,00",
		"1 000.00", "1e2.00", "0x1.00", "NaN", "99.0a", "99.00\n", "10000000.00", "٩٩.٠٠",
	} {
		if got, err := parseKopecks(value); err == nil {
			t.Errorf("accepted %s as %d", fmt.Sprintf("%q", value), got)
		}
	}
}
