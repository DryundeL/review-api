package cataloghttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/application/query"
	"review-api/internal/platform/httpserver"
	"review-api/internal/platform/i18n"
)

type addedStore struct {
	item  ports.AddedTitle
	err   error
	force bool
}

func (s *addedStore) Added(context.Context, *ports.AddedCursor, int) ([]ports.AddedTitle, error) {
	return []ports.AddedTitle{s.item}, nil
}

func (s *addedStore) DeleteAdded(_ context.Context, _ contract.Key, force bool) error {
	s.force = force
	return s.err
}

func TestAddedRoutes(t *testing.T) {
	by := uuid.New()
	store := &addedStore{item: ports.AddedTitle{
		MediaObject: ports.MediaObject{ID: uuid.New(), Type: "movie", Title: "Брат", CreatedBy: &by},
		AddedBy:     by, Username: "adder", AddedAt: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC),
	}}
	token := strings.Repeat("a", 32)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	RegisterAdded(e.Group("/v1"), NewAddedHandler(query.NewAddedTitlesHandler(store), command.NewDeleteAddedHandler(store, memTx{})), httpserver.AdminToken(token))
	do := func(method, path, header string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/admin/media-objects/"+path, nil)
		req.Header.Set("X-Admin-Token", header)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	title := "movie/" + store.item.ID.String()
	for _, rec := range []*httptest.ResponseRecorder{do(http.MethodGet, "added", ""), do(http.MethodDelete, title, "x")} {
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("without the token: %d", rec.Code)
		}
	}
	rec := do(http.MethodGet, "added", token)
	for _, want := range []string{`"title":"Брат"`, `"addedAt":"2026-12-30T12:00:00Z"`, `"addedBy":{"id":"` + by.String() + `","username":"adder"}`} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
	if rec = do(http.MethodGet, "added?limit=101", token); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("limit: %d", rec.Code)
	}
	if rec = do(http.MethodDelete, title+"?force=true", token); rec.Code != http.StatusNoContent || !store.force {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	for want, err := range map[string]error{
		`409 {"error":{"code":"HAS_REVIEWS"`:  contract.InUseError{By: contract.UsedByReviews, Count: 1},
		`409 {"error":{"code":"IN_LIBRARIES"`: contract.InUseError{By: contract.UsedByLibraries, Count: 2},
		`404 {"error":{"code":"NOT_FOUND"`:    contract.ErrNotFound,
	} {
		store.err = err
		rec := do(http.MethodDelete, title, token)
		if !strings.HasPrefix(strconv.Itoa(rec.Code)+" "+rec.Body.String(), want) || store.force {
			t.Errorf("want %s, got %d %s", want, rec.Code, rec.Body)
		}
	}
	if rec = do(http.MethodDelete, "movie/x", token); rec.Code != http.StatusNotFound {
		t.Errorf("a bad id: %d", rec.Code)
	}
}

func TestPublicAnswersHideTheAdder(t *testing.T) {
	by := uuid.New()
	item := ports.MediaObject{ID: uuid.New(), Type: "movie", Title: "Брат", CreatedBy: &by}
	h := NewHandler(nil, detail(multiItems{item.ID: item}, contract.Rating{}), nil)
	e := echo.New()
	Register(e.Group("/v1"), h, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/media-objects/movie/"+item.ID.String(), nil)
	e.ServeHTTP(rec, req.WithContext(i18n.WithLocale(req.Context(), i18n.RU)))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), by.String()) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
