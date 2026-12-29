package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	billingmodule "review-api/internal/modules/billing"
	"review-api/internal/platform/httpserver"
)

// The webhook is public, so it relies on the limit per IP that every /v1 route has.
func TestYooKassaWebhookIsRateLimited(t *testing.T) {
	t.Parallel()
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Billing: billingmodule.New(billingmodule.Dependencies{
		Redis: rdb, YooKassaShopID: "shop", YooKassaSecretKey: "key", MiniAppURL: "https://app.example.com",
	})}, APIOptions{Redis: rdb, RateLimitPerMin: 2})

	for _, want := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/yookassa",
			strings.NewReader(`{"event":"payment.canceled","object":{}}`))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set(echo.HeaderAuthorization, "Bearer forged")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("status %d body %s, want %d", rec.Code, rec.Body.String(), want)
		}
	}
}
