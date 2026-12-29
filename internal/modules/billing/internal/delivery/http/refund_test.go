package billinghttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/httpserver"
)

func (s *server) refund(token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/billing/refunds", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.Header.Set(echo.HeaderAuthorization, "Bearer x")
	req.Header.Set(httpserver.AdminTokenHeader, token)
	rec := httptest.NewRecorder()
	s.echo.ServeHTTP(rec, req)
	return rec
}

func TestRefund(t *testing.T) {
	t.Parallel()
	const starsBody = `{"provider":"stars","paymentId":"c1"}`
	const cardBody = `{"provider":"yookassa","paymentId":"` + paymentID + `"}`
	s := newServer(t, nil)
	s.payments.stored = []domain.Payment{
		{Provider: contract.ProviderStars, ID: "c1", UserID: s.user, SubscriptionID: new(uuid.New()), TelegramID: new(int64(42))},
		{Provider: contract.ProviderYooKassa, ID: paymentID, UserID: s.user},
	}
	want := func(body, answer string) {
		t.Helper()
		rec := s.refund(adminToken, body)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != answer ||
			rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d body %s, want %s", rec.Code, rec.Body.String(), answer)
		}
	}

	for _, token := range []string{"", adminToken + "x"} {
		wantError(t, s.refund(token, starsBody), http.StatusUnauthorized, "UNAUTHORIZED")
	}
	if s.stars.calls != 0 {
		t.Fatal("no request to Telegram without the admin token")
	}
	want(starsBody, `{"refunded":true,"renewalStopped":true}`)
	s.cards.payment.Amount, s.cards.status = 9900, "pending"
	want(cardBody, `{"refunded":false,"renewalStopped":false}`)
	s.cards.status = "canceled"
	for range 2 {
		wantError(t, s.refund(adminToken, cardBody), http.StatusConflict, "REFUND_CANCELED")
	}
	s.cards.status = "succeeded"
	want(cardBody, `{"refunded":true,"renewalStopped":false}`)

	wantError(t, s.refund(adminToken, `{"provider":"stars","paymentId":"c9"}`), http.StatusNotFound, "NOT_FOUND")
	wantError(t, s.refund(adminToken, `{"provider":"paypal","paymentId":"c1"}`), http.StatusNotFound, "NOT_FOUND")
	wantError(t, s.refund(adminToken, `{}`), http.StatusNotFound, "NOT_FOUND")
	wantError(t, s.refund(adminToken, `provider=stars`), http.StatusBadRequest, "BAD_REQUEST")
	if rec := s.refund(adminToken, `{"provider":"`+strings.Repeat("a", 64<<10)+`"}`); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("large body: status %d", rec.Code)
	}

	s.stars.err = errors.New("provider detail")
	rec := s.refund(adminToken, starsBody)
	wantError(t, rec, http.StatusServiceUnavailable, "UNAVAILABLE")
	if strings.Contains(rec.Body.String(), "provider detail") {
		t.Fatalf("body = %s", rec.Body.String())
	}

	off := newServerWithCards(t, nil, nil)
	off.payments.stored = s.payments.stored
	wantError(t, off.refund(adminToken, cardBody), http.StatusNotFound, "NOT_FOUND")
}
