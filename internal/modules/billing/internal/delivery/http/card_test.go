package billinghttp

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
)

const (
	checkoutPath = "/v1/billing/ultimate/checkout"
	webhookPath  = "/v1/billing/webhooks/yookassa"
	paymentID    = "1da5c87d-0984-50e8-a7f3-8de646dd9ec9"
	refundID     = "cae993f2-eb15-45f5-91c5-efb87107ae10"
)

func (s *server) webhook(body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, webhookPath, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	s.echo.ServeHTTP(rec, req)
	return rec
}

func succeededEvent(id string) string {
	return `{"type":"notification","event":"payment.succeeded","object":{"id":"` + id + `","status":"succeeded"}}`
}

func TestCardPrice(t *testing.T) {
	t.Parallel()
	rec := newServer(t, nil).do(http.MethodGet, statusPath, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cardPrice":{"amount":9900,"currency":"RUB"}`) {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestCheckout(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	wantError(t, s.do(http.MethodPost, checkoutPath, false), http.StatusUnauthorized, "UNAUTHORIZED")
	// Stars and card links share one limit.
	for range 5 {
		if rec := s.do(http.MethodPost, invoicePath, true); rec.Code != http.StatusOK {
			t.Fatalf("invoice: status %d", rec.Code)
		}
		rec := s.do(http.MethodPost, checkoutPath, true)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"url":"https://yoomoney.ru/checkout"}` ||
			rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
	}
	wantError(t, s.do(http.MethodPost, checkoutPath, true), http.StatusTooManyRequests, "RATE_LIMITED")
	wantError(t, s.do(http.MethodPost, invoicePath, true), http.StatusTooManyRequests, "RATE_LIMITED")

	s.payments.access = ports.Access{Active: true, PaidUntil: new(time.Now().Add(100 * time.Hour))}
	wantError(t, s.do(http.MethodPost, checkoutPath, true), http.StatusConflict, "ALREADY_ACTIVE")
}

func TestCheckoutUnavailable(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	s.cards.err = errors.New("provider detail")
	rec := s.do(http.MethodPost, checkoutPath, true)
	wantError(t, rec, http.StatusServiceUnavailable, "UNAVAILABLE")
	if strings.Contains(rec.Body.String(), "provider detail") {
		t.Fatalf("body = %s", rec.Body.String())
	}
	s.cards.err = nil
	s.redis.Close()
	wantError(t, s.do(http.MethodPost, checkoutPath, true), http.StatusServiceUnavailable, "UNAVAILABLE")
}

func TestWithoutCardKeys(t *testing.T) {
	t.Parallel()
	s := newServerWithCards(t, nil, nil)
	wantError(t, s.do(http.MethodPost, checkoutPath, true), http.StatusNotFound, "NOT_FOUND")
	wantError(t, s.webhook(succeededEvent(paymentID)), http.StatusNotFound, "NOT_FOUND")
}

// Not parallel: it replaces the default logger.
func TestWebhookOfAnUnfinishedPaymentIsNoError(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	s := newServer(t, nil)
	s.cards.payment = ports.CardPayment{ID: paymentID, Status: "pending"}
	wantError(t, s.webhook(succeededEvent(paymentID)), http.StatusServiceUnavailable, "UNAVAILABLE")
	if !strings.Contains(logs.String(), "level=WARN") || strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("log = %s, want a warning only", logs.String())
	}
}

func TestWebhook(t *testing.T) {
	t.Parallel()
	paid := ports.CardPayment{
		ID: paymentID, Status: "succeeded", Currency: "RUB", Amount: 9900, UserID: uuid.New(), PaidAt: time.Now(),
	}
	pending, canceled := paid, paid
	pending.Status, canceled.Status = "pending", "canceled"
	for name, tc := range map[string]struct {
		body     string
		payment  ports.CardPayment
		apiErr   error
		storeErr error
		status   int
		asked    []string
		stored   int
	}{
		"payment": {body: succeededEvent(paymentID), payment: paid, status: 200, asked: []string{paymentID}, stored: 1},
		"refund names its payment": {
			body:    `{"event":"refund.succeeded","object":{"id":"` + refundID + `","payment_id":"` + paymentID + `"}}`,
			payment: paid, status: 200, asked: []string{paymentID}, stored: 1,
		},
		"the body is not believed": {body: succeededEvent(paymentID), payment: pending, status: 503, asked: []string{paymentID}},
		"canceled":                 {body: succeededEvent(paymentID), payment: canceled, status: 200, asked: []string{paymentID}},
		"forged id":                {body: succeededEvent(paymentID), apiErr: contract.ErrNotFound, status: 200, asked: []string{paymentID}},
		"other event":              {body: `{"event":"payment.canceled","object":{"id":"` + paymentID + `"}}`, status: 200},
		"other event, odd id":      {body: `{"event":"payment_method.active","object":{"id":"x"}}`, status: 200},
		"malformed id":             {body: succeededEvent("../payments"), status: 400},
		"no id":                    {body: `{"event":"payment.succeeded"}`, status: 400},
		"refund without payment":   {body: `{"event":"refund.succeeded","object":{"id":"` + refundID + `"}}`, status: 400},
		"not json":                 {body: `event=payment.succeeded`, status: 400},
		"too large":                {body: succeededEvent(strings.Repeat("a", 64<<10)), status: 413},
		"api error":                {body: succeededEvent(paymentID), apiErr: errors.New("detail"), status: 503, asked: []string{paymentID}},
		"database error": {body: succeededEvent(paymentID), payment: paid, storeErr: errors.New("detail"), status: 503,
			asked: []string{paymentID}},
	} {
		s := newServer(t, nil)
		s.cards.payment, s.cards.err, s.payments.storeErr = tc.payment, tc.apiErr, tc.storeErr
		rec := s.webhook(tc.body)
		if rec.Code != tc.status || !slices.Equal(s.cards.asked, tc.asked) || len(s.payments.inserted) != tc.stored {
			t.Errorf("%s: status %d, asked %v, stored %d", name, rec.Code, s.cards.asked, len(s.payments.inserted))
		}
		if strings.Contains(rec.Body.String(), "detail") {
			t.Errorf("%s: body = %s", name, rec.Body.String())
		}
	}
}
