package cataloghttp

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
)

// maxImportBodyBytes bounds an import batch: 500 rows with full details fit comfortably.
const maxImportBodyBytes = "8M"

// maxLinkBodyBytes fits a link of any allowed length.
const maxLinkBodyBytes = "8K"

func Register(g *echo.Group, h *Handler, admin echo.MiddlewareFunc) {
	g.GET("/media-objects", h.Search)
	g.GET("/media-objects/:type/:id", h.Get)
	if admin == nil {
		admin = denyUnauthorized
	}
	g.POST("/admin/media-objects/import", h.Import, admin, middleware.BodyLimit(maxImportBodyBytes))
}

// RegisterLinks adds the routes subscribers add titles with.
func RegisterLinks(g *echo.Group, h *LinkHandler, auth echo.MiddlewareFunc) {
	if auth == nil {
		auth = denyUnauthorized
	}
	limit := middleware.BodyLimit(maxLinkBodyBytes)
	g.POST("/media-objects/lookup", h.Lookup, auth, limit)
	g.POST("/media-objects", h.Add, auth, limit)
}

// RegisterAdded adds the owner's routes over the titles people added.
func RegisterAdded(g *echo.Group, h *AddedHandler, admin echo.MiddlewareFunc) {
	if admin == nil {
		admin = denyUnauthorized
	}
	g.GET("/admin/media-objects/added", h.List, admin)
	g.DELETE("/admin/media-objects/:type/:id", h.Delete, admin)
}

func denyUnauthorized(echo.HandlerFunc) echo.HandlerFunc {
	return func(echo.Context) error {
		return httperr.Unauthorized("unauthorized")
	}
}
