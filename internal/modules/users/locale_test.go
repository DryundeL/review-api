package users

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/platform/i18n"
)

type fakeLanguages struct {
	language string
	err      error
	calls    int
}

func (f *fakeLanguages) LanguageByTelegramID(context.Context, int64) (string, error) {
	f.calls++
	return f.language, f.err
}

func (f *fakeLanguages) LanguageByUserID(context.Context, uuid.UUID) (string, error) {
	return f.language, f.err
}

func runLocale(t *testing.T, m *Module, header string, authed bool) i18n.Locale {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", header)
	resolve := func(*http.Request) (int64, bool) { return 42, authed }
	var got i18n.Locale
	h := i18n.Middleware()(m.LocaleMiddleware(resolve)(func(c echo.Context) error {
		got = i18n.FromContext(c.Request().Context())
		return nil
	}))
	if err := h(echo.New().NewContext(req, httptest.NewRecorder())); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestLocaleMiddlewareSettingsOverrideHeader(t *testing.T) {
	langs := &fakeLanguages{language: "en"}
	if got := runLocale(t, &Module{languages: langs}, "ru-RU", true); got != i18n.EN {
		t.Fatalf("got %q", got)
	}
}

func TestLocaleMiddlewareGuestUsesHeader(t *testing.T) {
	langs := &fakeLanguages{language: "ru"}
	if got := runLocale(t, &Module{languages: langs}, "en", false); got != i18n.EN || langs.calls != 0 {
		t.Fatalf("got %q calls=%d", got, langs.calls)
	}
}

func TestLocaleMiddlewareLookupErrorKeepsHeader(t *testing.T) {
	langs := &fakeLanguages{err: errors.New("db down")}
	if got := runLocale(t, &Module{languages: langs}, "en", true); got != i18n.EN {
		t.Fatalf("got %q", got)
	}
}
