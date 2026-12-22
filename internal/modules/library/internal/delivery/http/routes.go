package libraryhttp

import (
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
)

func Register(g *echo.Group, h *Handler, auth echo.MiddlewareFunc, profileAccess ...echo.MiddlewareFunc) {
	if auth == nil {
		auth = func(echo.HandlerFunc) echo.HandlerFunc {
			return func(echo.Context) error { return httperr.Unauthorized("unauthorized") }
		}
	}
	profile := append([]echo.MiddlewareFunc{optionalAuth(auth)}, profileAccess...)

	g.GET("/media-objects/:type/:id/library-entry", h.GetEntry, auth)
	g.PATCH("/media-objects/:type/:id/library-entry", h.PatchEntry, auth)
	g.DELETE("/media-objects/:type/:id/library-entry", h.DeleteEntry, auth)
	g.GET("/profile/library", h.MyLibrary, auth)
	g.GET("/profiles/:id/library", h.ProfileLibrary, profile...)

	// Completed entries only, for clients released before the library.
	g.PUT("/media-objects/:type/:id/completion", h.Mark, auth)
	g.DELETE("/media-objects/:type/:id/completion", h.Unmark, auth)
	g.GET("/media-objects/:type/:id/completion", h.Status, auth)
	g.GET("/profile/completions", h.MyCompletions, auth)
	g.GET("/profiles/:id/completions", h.ProfileCompletions, profile...)
}

// optionalAuth runs auth only when Authorization is present.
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
