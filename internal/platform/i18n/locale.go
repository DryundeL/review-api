// Package i18n resolves the response locale for system texts (reference labels, notifications).
// User content (reviews, catalog titles, lists) is never translated.
package i18n

import (
	"context"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

type Locale string

const (
	RU Locale = "ru"
	EN Locale = "en"

	// Default keeps the pre-localization behaviour for clients that send no preference.
	Default = RU

	maxHeaderLen = 512
	maxEntries   = 16

	headerAcceptLanguage = "Accept-Language"
)

type ctxKey struct{}

// WithLocale stores the locale in ctx.
func WithLocale(ctx context.Context, l Locale) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// FromContext returns the request locale or Default.
func FromContext(ctx context.Context) Locale {
	if l, ok := ctx.Value(ctxKey{}).(Locale); ok && l != "" {
		return l
	}
	return Default
}

// Pick returns en for EN when it is set, otherwise the base (Russian) text.
func Pick(l Locale, ru, en string) string {
	if l == EN && en != "" {
		return en
	}
	return ru
}

// ParseAcceptLanguage picks the supported locale with the highest q-value.
// Unsupported, malformed or oversized input falls back to Default.
func ParseAcceptLanguage(header string) Locale {
	if header == "" || len(header) > maxHeaderLen {
		return Default
	}
	best, bestQ := Default, 0.0
	for i, part := range strings.Split(header, ",") {
		if i >= maxEntries {
			break
		}
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		primary, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
		l := Locale(strings.ToLower(primary))
		if l != RU && l != EN {
			continue
		}
		q := 1.0
		if name, value, ok := strings.Cut(strings.TrimSpace(params), "="); ok && strings.TrimSpace(name) == "q" {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || parsed < 0 || parsed > 1 {
				continue
			}
			q = parsed
		}
		if q > bestQ {
			best, bestQ = l, q
		}
	}
	return best
}

// Middleware resolves the locale from Accept-Language and marks responses as varying by it,
// so shared caches never serve one language to another.
func Middleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			l := ParseAcceptLanguage(req.Header.Get(headerAcceptLanguage))
			c.SetRequest(req.WithContext(WithLocale(req.Context(), l)))
			c.Response().Header().Add(echo.HeaderVary, headerAcceptLanguage)
			return next(c)
		}
	}
}

// FromLanguage maps a stored user language (user_settings.language) to a supported locale:
// any Russian tag is RU, any other non-empty tag is EN, empty is Default.
func FromLanguage(code string) Locale {
	primary, _, _ := strings.Cut(strings.TrimSpace(code), "-")
	switch {
	case primary == "":
		return Default
	case strings.EqualFold(primary, string(RU)):
		return RU
	default:
		return EN
	}
}
