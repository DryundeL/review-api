package usershttp

import (
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
)

func Register(g *echo.Group, h *Handler, auth echo.MiddlewareFunc) {
	if auth == nil {
		auth = func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(echo.Context) error {
				return httperr.Unauthorized("unauthorized")
			}
		}
	}
	g.GET("/profile", h.Profile, auth)
	g.PUT("/profile/avatar", h.PutAvatar, auth)
	g.DELETE("/profile/avatar", h.DeleteAvatar, auth)
	g.GET("/profiles/:id", h.PublicProfile, optionalAuth(auth))
	g.GET("/content-preferences", h.GetContentPreferences, auth)
	g.PUT("/content-preferences", h.PutContentPreferences, auth)
	g.GET("/settings", h.GetSettings, auth)
	g.PATCH("/settings", h.PatchSettings, auth)
	g.POST("/email", h.StartEmail, auth)
	g.POST("/email/confirm", h.ConfirmEmail, auth)
}

// optionalAuth runs Bearer only when Authorization is present.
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
