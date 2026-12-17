package libraryhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/platform/httpserver"
)

var (
	viewer    = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	completed = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
)

type fakeUsers struct{}

func (fakeUsers) UserID(context.Context, int64) (uuid.UUID, error) { return viewer, nil }

type fakeApp struct {
	media    catalogcontract.Key
	user     uuid.UUID
	typeCode string
	err      error
	status   *time.Time
}

func (f *fakeApp) Mark(_ context.Context, user uuid.UUID, media catalogcontract.Key) (time.Time, error) {
	f.user, f.media = user, media
	return completed, f.err
}

func (f *fakeApp) Unmark(_ context.Context, user uuid.UUID, media catalogcontract.Key) error {
	f.user, f.media = user, media
	return f.err
}

func (f *fakeApp) Status(_ context.Context, user uuid.UUID, media catalogcontract.Key) (*time.Time, error) {
	f.user, f.media = user, media
	return f.status, f.err
}

func (f *fakeApp) List(_ context.Context, user uuid.UUID, typeCode string, _, _ int) ([]ports.Item, int64, error) {
	f.user, f.typeCode = user, typeCode
	return []ports.Item{{
		Media:       catalogcontract.MediaObjectRef{ID: viewer, Type: "game", Title: "Game", PosterURL: "https://img.test/p.png"},
		CompletedAt: completed,
	}}, 7, f.err
}

type markFake struct{ *fakeApp }

func (f markFake) Handle(ctx context.Context, u uuid.UUID, m catalogcontract.Key) (time.Time, error) {
	return f.Mark(ctx, u, m)
}

type unmarkFake struct{ *fakeApp }

func (f unmarkFake) Handle(ctx context.Context, u uuid.UUID, m catalogcontract.Key) error {
	return f.Unmark(ctx, u, m)
}

type statusFake struct{ *fakeApp }

func (f statusFake) Handle(ctx context.Context, u uuid.UUID, m catalogcontract.Key) (*time.Time, error) {
	return f.Status(ctx, u, m)
}

type listFake struct{ *fakeApp }

func (f listFake) Handle(ctx context.Context, u uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error) {
	return f.List(ctx, u, typeCode, limit, offset)
}

func newServer(app *fakeApp, authed bool) *echo.Echo {
	return newServerWithAccess(app, authed, func(next echo.HandlerFunc) echo.HandlerFunc { return next })
}

func newServerWithAccess(app *fakeApp, authed bool, access echo.MiddlewareFunc) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !authed {
				return echo.NewHTTPError(http.StatusUnauthorized)
			}
			ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 42})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
	h := NewHandler(HandlerDeps{Mark: markFake{app}, Unmark: unmarkFake{app}, Status: statusFake{app}, List: listFake{app}, Users: fakeUsers{}})
	Register(e.Group("/v1"), h, auth, access)
	return e
}

func do(e *echo.Echo, method, path string, withAuth bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if withAuth {
		req.Header.Set(echo.HeaderAuthorization, "Bearer x")
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

const workPath = "/v1/media-objects/game/22222222-2222-2222-2222-222222222222/completion"

func TestMarkCompletion(t *testing.T) {
	app := &fakeApp{}
	rec := do(newServer(app, true), http.MethodPut, workPath, true)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var body struct {
		Completed   bool      `json:"completed"`
		CompletedAt time.Time `json:"completedAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.Completed || !body.CompletedAt.Equal(completed) {
		t.Fatalf("body %s", rec.Body)
	}
	if app.user != viewer || app.media.Type != "game" {
		t.Fatalf("app got %+v", app)
	}
}

func TestUnmarkCompletion(t *testing.T) {
	rec := do(newServer(&fakeApp{}, true), http.MethodDelete, workPath, true)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestCompletionStatusAbsent(t *testing.T) {
	rec := do(newServer(&fakeApp{}, true), http.MethodGet, workPath, true)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"completed\":false}\n" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
}

func TestCompletionRequiresAuth(t *testing.T) {
	for _, m := range []string{http.MethodPut, http.MethodDelete, http.MethodGet} {
		if rec := do(newServer(&fakeApp{}, false), m, workPath, false); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d", m, rec.Code)
		}
	}
	if rec := do(newServer(&fakeApp{}, false), http.MethodGet, "/v1/profile/completions", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("own tab: status %d", rec.Code)
	}
}

func TestCompletionErrors(t *testing.T) {
	cases := []struct {
		path string
		err  error
		want int
	}{
		{"/v1/media-objects/podcast/22222222-2222-2222-2222-222222222222/completion", nil, http.StatusUnprocessableEntity},
		{"/v1/media-objects/game/nope/completion", nil, http.StatusUnprocessableEntity},
		{workPath, contract.ErrNotFound, http.StatusNotFound},
		{workPath, errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		if rec := do(newServer(&fakeApp{err: tc.err}, true), http.MethodPut, tc.path, true); rec.Code != tc.want {
			t.Fatalf("%s %v: status %d want %d", tc.path, tc.err, rec.Code, tc.want)
		}
	}
}

func TestProfileCompletions(t *testing.T) {
	app := &fakeApp{}
	subject := "33333333-3333-3333-3333-333333333333"
	rec := do(newServer(app, false), http.MethodGet, "/v1/profiles/"+subject+"/completions?type=game&limit=5", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			MediaObject struct {
				ID, Type, Title, PosterURL string
			} `json:"mediaObject"`
			CompletedAt time.Time `json:"completedAt"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 7 || len(body.Items) != 1 || body.Items[0].MediaObject.Title != "Game" || body.Items[0].MediaObject.PosterURL != "https://img.test/p.png" {
		t.Fatalf("body %s", rec.Body)
	}
	if app.user.String() != subject || app.typeCode != "game" {
		t.Fatalf("app got %+v", app)
	}
	if rec := do(newServer(app, false), http.MethodGet, "/v1/profiles/"+subject+"/completions?limit=x", false); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad limit: status %d", rec.Code)
	}
}

func TestOwnCompletionsUsesCaller(t *testing.T) {
	app := &fakeApp{}
	if rec := do(newServer(app, true), http.MethodGet, "/v1/profile/completions", true); rec.Code != http.StatusOK || app.user != viewer {
		t.Fatalf("status %d user %s", rec.Code, app.user)
	}
}

func TestHiddenProfileCompletionsAreNotListed(t *testing.T) {
	app := &fakeApp{}
	deny := func(echo.HandlerFunc) echo.HandlerFunc {
		return func(echo.Context) error { return echo.NewHTTPError(http.StatusNotFound) }
	}
	rec := do(newServerWithAccess(app, false, deny), http.MethodGet, "/v1/profiles/33333333-3333-3333-3333-333333333333/completions", false)
	if rec.Code != http.StatusNotFound || app.user != uuid.Nil {
		t.Fatalf("status %d, list called for %s", rec.Code, app.user)
	}
}
