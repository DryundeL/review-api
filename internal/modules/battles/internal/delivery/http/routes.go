package battleshttp

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
)

// maxWriteBodyBytes caps JSON writes: a question and eight options fit well below it.
const maxWriteBodyBytes = "32K"

func Register(g *echo.Group, h *Handler, admin, auth, profileAccess echo.MiddlewareFunc) {
	if auth == nil {
		auth = denyUnauthorized
	}
	if admin == nil {
		admin = denyUnauthorized
	}
	opt := optionalAuth(auth)
	limit := middleware.BodyLimit(maxWriteBodyBytes)

	g.GET("/battles", h.List, opt)
	g.POST("/battles", h.Create, auth, limit)
	g.GET("/battles/:id", h.Get, opt)
	g.DELETE("/battles/:id", h.Delete, auth)
	g.PUT("/battles/:id/vote", h.Vote, auth, limit)
	g.POST("/battles/:id/reports", h.Report, auth, limit)
	g.GET("/profiles/:id/battles", h.ListProfile, opt, profileAccess)

	// Admin middleware per route: a "/admin" group would add a catch-all shared with other modules.
	g.GET("/admin/battle-reports", h.ReportQueue, admin)
	g.POST("/admin/battle-reports/:id/resolve", h.ResolveReport, admin)
	g.POST("/admin/battles/:id/hide", h.Hide, admin)
	g.POST("/admin/battles/:id/unhide", h.Unhide, admin)
}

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
