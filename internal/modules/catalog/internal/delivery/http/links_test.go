package cataloghttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/platform/httpserver"
	"review-api/internal/platform/i18n"
)

// linkWorld is everything around the handler; one title is known, the rest comes from read.
type linkWorld struct {
	memWriter
	known    ports.MediaObject
	fetchErr error
	allowed  bool
	added    int
	ultimate bool
	saved    []domain.MediaObject
}

func (w *linkWorld) ByExternal(_ context.Context, source, id string) (ports.MediaObject, error) {
	if source == w.known.ExternalSource && id == w.known.ExternalID {
		return w.known, nil
	}
	return ports.MediaObject{}, contract.ErrNotFound
}

func (w *linkWorld) SameName(context.Context, string, string, string, int) ([]ports.MediaObject, error) {
	return []ports.MediaObject{w.known}, nil
}
func (w *linkWorld) LockAdder(context.Context, uuid.UUID) error         { return nil }
func (w *linkWorld) AddedToday(context.Context, uuid.UUID) (int, error) { return w.added, nil }
func (w *linkWorld) Save(_ context.Context, item domain.MediaObject) error {
	w.saved = append(w.saved, item)
	return nil
}
func (w *linkWorld) IsUltimate(context.Context, uuid.UUID) (bool, error) { return w.ultimate, nil }
func (w *linkWorld) Allow(context.Context, uuid.UUID) (bool, error)      { return w.allowed, nil }
func (w *linkWorld) UserID(context.Context, int64) (uuid.UUID, error)    { return uuid.New(), nil }
func (w *linkWorld) Get(context.Context, domain.SourceLink) (domain.Draft, bool) {
	return domain.Draft{}, false
}
func (w *linkWorld) Put(context.Context, domain.SourceLink, domain.Draft) {}
func (w *linkWorld) Fetch(_ context.Context, link domain.SourceLink) (domain.Draft, error) {
	year := 1997
	return domain.Draft{
		Title: "Брат", OriginalTitle: "Brother", Type: "movie", Countries: []string{"RU"}, ExternalSource: "wikidata", ExternalID: "Q1",
		Info: &domain.Info{ReleaseStatus: "completed", ReleaseYear: &year, Links: []domain.Link{{Kind: "wikipedia", URL: "https://ru.wikipedia.org/wiki/Брат"}}},
	}, w.fetchErr
}

func (w *linkWorld) post(t *testing.T, path, body string, signedIn bool, locale i18n.Locale) *httptest.ResponseRecorder {
	t.Helper()
	add := command.NewAddByLinkHandler(command.AddByLinkDependencies{
		Reader: w, Writer: w, Tx: memTx{}, Types: memTypes{}, Publisher: memPublisher{}, Ultimate: w, Source: w, Drafts: w, Limiter: w,
	})
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if signedIn {
				c.SetRequest(c.Request().WithContext(authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 1})))
			}
			return next(c)
		}
	}
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	RegisterLinks(e.Group("/v1"), NewLinkHandler(add, w), auth)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(i18n.WithLocale(req.Context(), locale))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

const (
	lookupPath = "/v1/media-objects/lookup"
	addPath    = "/v1/media-objects"
	filmLink   = `{"url":"https://www.kinopoisk.ru/film/41519/","title":"x","type":"game"}`
	steamKnown = `{"url":"https://store.steampowered.com/app/620/"}`
)

func newLinkWorld() *linkWorld {
	return &linkWorld{
		known:   ports.MediaObject{ID: uuid.New(), Title: "Portal 2", Type: "game", ExternalSource: "steam", ExternalID: "620"},
		allowed: true, ultimate: true,
	}
}

func TestLookupAnswers(t *testing.T) {
	w := newLinkWorld()
	rec := w.post(t, lookupPath, filmLink, true, i18n.RU)
	var body lookupResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.Existing != nil || body.Candidate == nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := body.Candidate
	if got.Title != "Брат" || got.Type != "movie" || *got.ReleaseYear != 1997 || got.Countries[0] != "RU" || got.Source.Kind != "wikipedia" || len(body.Similar) != 1 {
		t.Errorf("%s", rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || len(w.saved) != 0 {
		t.Error("a look-up is kept or saved")
	}
	if rec = w.post(t, lookupPath, filmLink, true, i18n.EN); !strings.Contains(rec.Body.String(), `"title":"Brother"`) {
		t.Errorf("en: %s", rec.Body)
	}
	rec = w.post(t, lookupPath, steamKnown, true, i18n.RU)
	if !strings.Contains(rec.Body.String(), `"candidate":null,"similar":[]`) || !strings.Contains(rec.Body.String(), w.known.ID.String()) {
		t.Errorf("existing: %s", rec.Body)
	}
}

func TestAddAnswers(t *testing.T) {
	w := newLinkWorld()
	rec := w.post(t, addPath, filmLink, true, i18n.RU)
	if rec.Code != http.StatusCreated || len(w.saved) != 1 || w.saved[0].Title != "Брат" || w.saved[0].Type != "movie" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec = w.post(t, addPath, steamKnown, true, i18n.RU); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.known.ID.String()) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestLinkRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*linkWorld)
		body   string
		guest  bool
		status int
		want   string
	}{
		"guest":        {body: filmLink, guest: true, status: 401, want: "UNAUTHORIZED"},
		"free":         {change: func(w *linkWorld) { w.ultimate = false }, body: filmLink, status: 422, want: `"reason":"ultimate_required"`},
		"another site": {body: `{"url":"https://example.org/"}`, status: 422, want: `"reason":"unsupported_site"`},
		"no link":      {body: `{}`, status: 422, want: `"reason":"unsupported_site"`},
		"not a title":  {body: `{"url":"https://www.imdb.com/"}`, status: 422, want: `"reason":"not_a_title"`},
		"not found":    {change: func(w *linkWorld) { w.fetchErr = contract.RefuseLink(contract.ReasonNotFound) }, body: filmLink, status: 422, want: `"reason":"not_found"`},
		"adult":        {change: func(w *linkWorld) { w.fetchErr = contract.RefuseLink(contract.ReasonAdult) }, body: filmLink, status: 422, want: `"reason":"adult"`},
		"silent": {change: func(w *linkWorld) {
			w.fetchErr = errors.Join(contract.ErrSourceUnavailable, errors.New("secret detail"))
		}, body: filmLink, status: 503, want: "SOURCE_UNAVAILABLE"},
		"look-ups":  {change: func(w *linkWorld) { w.allowed = false }, body: filmLink, status: 429, want: "RATE_LIMITED"},
		"broken":    {body: `{"url":`, status: 400, want: "VALIDATION_ERROR"},
		"too large": {body: `{"url":"` + strings.Repeat("a", 9000) + `"}`, status: 413, want: "Too Large"},
	} {
		for _, path := range []string{lookupPath, addPath} {
			w := newLinkWorld()
			if tc.change != nil {
				tc.change(w)
			}
			rec := w.post(t, path, tc.body, !tc.guest, i18n.RU)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) || strings.Contains(rec.Body.String(), "secret") || len(w.saved) != 0 {
				t.Errorf("%s %s: %d %s", name, path, rec.Code, rec.Body)
			}
		}
	}
	w := newLinkWorld()
	w.added = 10
	if rec := w.post(t, addPath, filmLink, true, i18n.RU); rec.Code != 429 || !strings.Contains(rec.Body.String(), "TITLES_LIMIT") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
