package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestParseAcceptLanguage(t *testing.T) {
	cases := []struct {
		header string
		want   Locale
	}{
		{"", RU},
		{"en", EN},
		{"en-US,en;q=0.9", EN},
		{"EN-gb", EN},
		{"ru-RU,ru;q=0.9,en;q=0.8", RU},
		{"de-DE,en;q=0.5,ru;q=0.7", RU},
		{"de-DE,en;q=0.5", EN},
		{"fr", RU},
		{"en;q=0", RU},
		{"en;q=abc", RU},
		{"en;q=2", RU},
		{"*", RU},
		{strings.Repeat("en,", 300), RU},
	}
	for _, tc := range cases {
		if got := ParseAcceptLanguage(tc.header); got != tc.want {
			t.Errorf("ParseAcceptLanguage(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestPick(t *testing.T) {
	if got := Pick(EN, "Манга", "Manga"); got != "Manga" {
		t.Fatalf("got %q", got)
	}
	if got := Pick(EN, "Манга", ""); got != "Манга" {
		t.Fatalf("empty en must fall back, got %q", got)
	}
	if got := Pick(RU, "Манга", "Manga"); got != "Манга" {
		t.Fatalf("got %q", got)
	}
}

func TestFromContextDefault(t *testing.T) {
	if got := FromContext(context.Background()); got != Default {
		t.Fatalf("got %q", got)
	}
}

func TestMiddleware(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "en-US")
	rec := httptest.NewRecorder()
	var got Locale
	h := Middleware()(func(c echo.Context) error {
		got = FromContext(c.Request().Context())
		return c.NoContent(http.StatusNoContent)
	})
	if err := h(e.NewContext(req, rec)); err != nil {
		t.Fatal(err)
	}
	if got != EN {
		t.Fatalf("locale = %q", got)
	}
	if v := rec.Header().Get("Vary"); v != "Accept-Language" {
		t.Fatalf("Vary = %q", v)
	}
}

func TestFromLanguage(t *testing.T) {
	cases := map[string]Locale{"": RU, "ru": RU, "RU-ru": RU, "en": EN, "en-US": EN, "de": EN}
	for in, want := range cases {
		if got := FromLanguage(in); got != want {
			t.Errorf("FromLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}
