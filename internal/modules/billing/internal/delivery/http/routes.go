package billinghttp

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
)

const maxBodyBytes = "64K"

func Register(g *echo.Group, h *Handler, admin, auth echo.MiddlewareFunc) {
	if admin == nil {
		admin = denyUnauthorized
	}
	if auth == nil {
		auth = denyUnauthorized
	}
	g.GET("/billing/ultimate", h.Status, noStore, optionalAuth(auth))
	g.POST("/billing/ultimate/invoice", h.CreateInvoice, noStore, auth)
	g.POST("/admin/billing/refunds", h.CreateRefund, noStore, admin, middleware.BodyLimit(maxBodyBytes))
	if h.d.Checkout != nil {
		g.POST("/billing/ultimate/checkout", h.CreateCheckout, noStore, auth)
		g.POST("/billing/webhooks/yookassa", h.YooKassaWebhook, middleware.BodyLimit(maxBodyBytes))
	}
}

func noStore(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		return next(c)
	}
}

// optionalAuth lets a guest in, but not a broken token.
func optionalAuth(auth echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if c.Request().Header.Get(echo.HeaderAuthorization) == "" {
				return next(c)
			}
			return auth(next)(c)
		}
	}
}

func denyUnauthorized(echo.HandlerFunc) echo.HandlerFunc {
	return func(echo.Context) error {
		return httperr.Unauthorized("unauthorized")
	}
}
