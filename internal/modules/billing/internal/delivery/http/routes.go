package billinghttp

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
)

const maxWebhookBodyBytes = "64K"

func Register(g *echo.Group, h *Handler, auth echo.MiddlewareFunc) {
	if auth == nil {
		auth = denyUnauthorized
	}
	g.GET("/billing/ultimate", h.Status, noStore, auth)
	g.POST("/billing/ultimate/invoice", h.CreateInvoice, noStore, auth)
	if h.d.Checkout != nil {
		g.POST("/billing/ultimate/checkout", h.CreateCheckout, noStore, auth)
		g.POST("/billing/webhooks/yookassa", h.YooKassaWebhook, middleware.BodyLimit(maxWebhookBodyBytes))
	}
}

func noStore(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		return next(c)
	}
}

func denyUnauthorized(echo.HandlerFunc) echo.HandlerFunc {
	return func(echo.Context) error {
		return httperr.Unauthorized("unauthorized")
	}
}
