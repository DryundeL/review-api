package routes

import (
	"time"

	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/http/httperr"
	authmodule "review-api/internal/modules/auth"
	battlesmodule "review-api/internal/modules/battles"
	billingmodule "review-api/internal/modules/billing"
	browsemodule "review-api/internal/modules/browse"
	catalogmodule "review-api/internal/modules/catalog"
	feedmodule "review-api/internal/modules/feed"
	gamificationmodule "review-api/internal/modules/gamification"
	librarymodule "review-api/internal/modules/library"
	listsmodule "review-api/internal/modules/lists"
	mediamodule "review-api/internal/modules/media"
	notificationsmodule "review-api/internal/modules/notifications"
	reviewsmodule "review-api/internal/modules/reviews"
	searchmodule "review-api/internal/modules/search"
	sitemapmodule "review-api/internal/modules/sitemap"
	socialmodule "review-api/internal/modules/social"
	usersmodule "review-api/internal/modules/users"
	"review-api/internal/platform/i18n"
	"review-api/internal/platform/ratelimit"
)

type APIModules struct {
	Auth          *authmodule.Module
	Users         *usersmodule.Module
	Reviews       *reviewsmodule.Module
	Catalog       *catalogmodule.Module
	Social        *socialmodule.Module
	Feed          *feedmodule.Module
	Search        *searchmodule.Module
	Browse        *browsemodule.Module
	Sitemap       *sitemapmodule.Module
	Notifications *notificationsmodule.Module
	Gamification  *gamificationmodule.Module
	Media         *mediamodule.Module
	Lists         *listsmodule.Module
	Library       *librarymodule.Module
	Battles       *battlesmodule.Module
	Billing       *billingmodule.Module
}

type APIOptions struct {
	Redis           *redis.Client
	RateLimitPerMin int
	// RateLimitExempt lets verified search robots past the per-IP limit; nil exempts nobody.
	RateLimitExempt ratelimit.Exempt
}

func SetupAPIRoutes(e *echo.Echo, modules APIModules, opts APIOptions) {
	v1 := e.Group("/v1")
	v1.Use(ratelimit.Middleware(opts.Redis, opts.RateLimitPerMin, time.Minute, opts.RateLimitExempt))
	v1.Use(i18n.Middleware())
	if modules.Users != nil && modules.Auth != nil {
		v1.Use(modules.Users.LocaleMiddleware(modules.Auth.Middlewares.BearerTelegramID))
	}
	profileAccess := echo.MiddlewareFunc(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(echo.Context) error { return httperr.New(404, "NOT_FOUND", "user not found") }
	})
	if modules.Users != nil {
		profileAccess = modules.Users.ProfileAccess()
	}
	if modules.Auth != nil {
		modules.Auth.RegisterHTTP(v1)
	}
	if modules.Users != nil {
		modules.Users.RegisterHTTP(v1)
	}
	if modules.Reviews != nil {
		modules.Reviews.RegisterHTTP(v1, profileAccess)
	}
	if modules.Catalog != nil {
		modules.Catalog.RegisterHTTP(v1)
	}
	if modules.Social != nil {
		modules.Social.RegisterHTTP(v1, profileAccess)
	}
	if modules.Feed != nil {
		modules.Feed.RegisterHTTP(v1)
	}
	if modules.Search != nil {
		modules.Search.RegisterHTTP(v1)
	}
	if modules.Browse != nil {
		modules.Browse.RegisterHTTP(v1)
	}
	if modules.Sitemap != nil {
		modules.Sitemap.RegisterHTTP(v1)
	}
	if modules.Notifications != nil {
		modules.Notifications.RegisterHTTP(v1)
	}
	if modules.Gamification != nil {
		modules.Gamification.RegisterHTTP(v1, profileAccess)
	}
	if modules.Media != nil {
		modules.Media.RegisterHTTP(v1)
	}
	if modules.Lists != nil {
		modules.Lists.RegisterHTTP(v1, profileAccess)
	}
	if modules.Library != nil {
		modules.Library.RegisterHTTP(v1, profileAccess)
	}
	if modules.Battles != nil {
		modules.Battles.RegisterHTTP(v1, profileAccess)
	}
	if modules.Billing != nil {
		modules.Billing.RegisterHTTP(v1)
	}
}
