package mediahttp

import (
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
)

func Register(g *echo.Group, h *Handler, auth, admin echo.MiddlewareFunc) {
	deny := func(echo.HandlerFunc) echo.HandlerFunc {
		return func(echo.Context) error { return httperr.Unauthorized("unauthorized") }
	}
	if auth == nil {
		auth = deny
	}
	if admin == nil {
		admin = deny
	}
	g.POST("/media/images", h.UploadImage, auth)
	g.DELETE("/admin/media/images/:id", h.RemoveImage, admin)
}
