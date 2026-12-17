package cataloghttp

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
)

// maxImportBodyBytes bounds an import batch: 500 rows with full details fit comfortably.
const maxImportBodyBytes = "8M"

func Register(g *echo.Group, h *Handler, admin echo.MiddlewareFunc) {
	g.GET("/media-objects", h.Search)
	g.GET("/media-objects/:type/:id", h.Get)
	if admin == nil {
		admin = func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(echo.Context) error {
				return httperr.Unauthorized("unauthorized")
			}
		}
	}
	g.POST("/admin/media-objects/import", h.Import, admin, middleware.BodyLimit(maxImportBodyBytes))
}
