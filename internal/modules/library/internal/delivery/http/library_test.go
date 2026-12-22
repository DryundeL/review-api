package libraryhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	authcontract "review-api/internal/modules/auth/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
	reviewscontract "review-api/internal/modules/reviews/contract"
	"review-api/internal/platform/httpserver"
)

const (
	entryPath   = "/v1/media-objects/anime_series/22222222-2222-2222-2222-222222222222/library-entry"
	profilePath = "/v1/profiles/33333333-3333-3333-3333-333333333333/library"
)

type fakeLibrary struct {
	user    uuid.UUID
	media   catalogcontract.Key
	change  domain.Change
	source  domain.Source
	filter  ports.Filter
	entry   *ports.Entry
	page    ports.Page
	err     error
	changes int
	lists   int
	removes int
}

type changeFake struct{ *fakeLibrary }

func (f changeFake) Handle(_ context.Context, u uuid.UUID, m catalogcontract.Key, c domain.Change, s domain.Source) (domain.State, error) {
	f.changes++
	f.user, f.media, f.change, f.source = u, m, c, s
	return domain.State{}, f.err
}

type removeFake struct{ *fakeLibrary }

func (f removeFake) Handle(_ context.Context, u uuid.UUID, m catalogcontract.Key) error {
	f.removes++
	f.user, f.media = u, m
	return f.err
}

type entryFake struct{ *fakeLibrary }

func (f entryFake) Handle(context.Context, uuid.UUID, catalogcontract.Key) (*ports.Entry, error) {
	return f.entry, f.err
}

type pageFake struct{ *fakeLibrary }

func (f pageFake) Handle(_ context.Context, u uuid.UUID, filter ports.Filter) (ports.Page, error) {
	f.lists++
	f.user, f.filter = u, filter
	return f.page, f.err
}

func serveLibrary(app *fakeLibrary, method, path, body string, authed bool, access echo.MiddlewareFunc) *httptest.ResponseRecorder {
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	auth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 42})
			if c.Request().Header.Get(echo.HeaderAuthorization) == "" {
				return echo.NewHTTPError(http.StatusUnauthorized)
			}
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
	if access == nil {
		access = func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	}
	Register(e.Group("/v1"), NewHandler(HandlerDeps{
		Change: changeFake{app}, Remove: removeFake{app}, Entry: entryFake{app}, Library: pageFake{app}, Users: fakeUsers{},
	}), auth, access)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if authed {
		req.Header.Set(echo.HeaderAuthorization, "Bearer x")
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func intPtr(v int) *int { return &v }

func watching() *ports.Entry {
	return &ports.Entry{
		Media:         catalogcontract.MediaObjectRef{ID: viewer, Type: "anime_series", Title: "Show"},
		State:         domain.State{Status: domain.StatusInProgress, Progress: intPtr(7), StartedAt: &completed, UpdatedAt: completed},
		ProgressTotal: intPtr(12),
	}
}

const watchingJSON = `{"status":"in_progress","progress":7,"progressTotal":12,"progressUnit":"episodes","rating":null,` +
	`"reviewRating":null,"reviewId":null,"startedAt":"2026-01-02T03:04:05Z","completedAt":null,"updatedAt":"2026-01-02T03:04:05Z"}`

func TestPatchEntry(t *testing.T) {
	app := &fakeLibrary{entry: watching()}
	rec := serveLibrary(app, http.MethodPatch, entryPath, `{"status":"in_progress","progress":7}`, true, nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"entry":`+watchingJSON+`}` {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	inProgress := domain.StatusInProgress
	want := domain.Change{Status: &inProgress, Progress: domain.OptionalInt{Set: true, Value: intPtr(7)}}
	if !reflect.DeepEqual(app.change, want) || app.source != domain.SourceUser || app.user != viewer || app.media.Type != "anime_series" {
		t.Fatalf("handler got %+v", app)
	}

	serveLibrary(app, http.MethodPatch, entryPath, `{"rating":null}`, true, nil)
	if !reflect.DeepEqual(app.change, domain.Change{Rating: domain.OptionalInt{Set: true}}) {
		t.Fatalf("null rating arrived as %+v", app.change)
	}
}

func TestPatchEntryRemovedMeanwhile(t *testing.T) {
	if rec := serveLibrary(&fakeLibrary{}, http.MethodPatch, entryPath, `{"rating":5}`, true, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestPatchEntryBadBody(t *testing.T) {
	for _, body := range []string{``, `[]`, `{"status"`, `{"rating":5}{}`, `{"mood":"good"}`, `{"status":"` + strings.Repeat("x", 1024) + `"}`} {
		app := &fakeLibrary{entry: watching()}
		rec := serveLibrary(app, http.MethodPatch, entryPath, body, true, nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") || app.changes != 0 {
			t.Errorf("%.40q: status %d body %s", body, rec.Code, rec.Body)
		}
	}
}

func TestPatchEntryRejects(t *testing.T) {
	for body, field := range map[string]string{
		`{"status":null}`:                     "status",
		`{"status":"paused"}`:                 "status",
		`{"status":1}`:                        "status",
		`{"progress":7.5}`:                    "progress",
		`{"progress":"7"}`:                    "progress",
		`{"progress":99999999999999999999}`:   "progress",
		`{"status":"completed","rating":"8"}`: "rating",
	} {
		app := &fakeLibrary{entry: watching()}
		rec := serveLibrary(app, http.MethodPatch, entryPath, body, true, nil)
		if rec.Code != http.StatusUnprocessableEntity || errorField(t, rec) != field || app.changes != 0 {
			t.Errorf("%s: status %d body %s", body, rec.Code, rec.Body)
		}
	}
	// Rules that need the stored entry come from the domain and keep their field.
	app := &fakeLibrary{err: contract.FieldError{Field: "body"}}
	if rec := serveLibrary(app, http.MethodPatch, entryPath, `{}`, true, nil); rec.Code != http.StatusUnprocessableEntity || errorField(t, rec) != "body" {
		t.Errorf("empty change: status %d body %s", rec.Code, rec.Body)
	}
}

func errorField(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	_, after, _ := strings.Cut(rec.Body.String(), `"field":"`)
	field, _, _ := strings.Cut(after, `"`)
	return field
}

func TestGetEntry(t *testing.T) {
	rec := serveLibrary(&fakeLibrary{}, http.MethodGet, entryPath, "", true, nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"entry":null}` {
		t.Fatalf("absent: %d %s", rec.Code, rec.Body)
	}
	entry := watching()
	entry.Review = &reviewscontract.UserRating{ReviewID: viewer, Rating: 9}
	rec = serveLibrary(&fakeLibrary{entry: entry}, http.MethodGet, entryPath, "", true, nil)
	if !strings.Contains(rec.Body.String(), `"reviewRating":9,"reviewId":"`+viewer.String()+`"`) {
		t.Fatalf("review: %s", rec.Body)
	}
	entry = &ports.Entry{Media: catalogcontract.MediaObjectRef{Type: "movie"}, State: domain.State{Status: domain.StatusPlanned}}
	rec = serveLibrary(&fakeLibrary{entry: entry}, http.MethodGet, entryPath, "", true, nil)
	if !strings.Contains(rec.Body.String(), `"progressUnit":null`) {
		t.Fatalf("movie: %s", rec.Body)
	}
}

func TestDeleteEntry(t *testing.T) {
	app := &fakeLibrary{}
	rec := serveLibrary(app, http.MethodDelete, entryPath, "", true, nil)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 || app.removes != 1 || app.user != viewer {
		t.Fatalf("status %d body %q app %+v", rec.Code, rec.Body, app)
	}
}

func TestLibraryList(t *testing.T) {
	app := &fakeLibrary{page: ports.Page{
		Items: []ports.Entry{*watching()}, Total: 1, Counts: ports.StatusCounts{Planned: 4, InProgress: 1, Completed: 3, Dropped: 2},
	}}
	rec := serveLibrary(app, http.MethodGet, profilePath+"?status=in_progress&type=anime_series&limit=5&offset=10", "", false, nil)
	want := `{"items":[{"mediaObject":{"id":"` + viewer.String() + `","type":"anime_series","title":"Show"},"entry":` + watchingJSON +
		`}],"total":1,"statusCounts":{"planned":4,"inProgress":1,"completed":3,"dropped":2}}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	if app.filter != (ports.Filter{Status: domain.StatusInProgress, Type: "anime_series", Limit: 5, Offset: 10}) ||
		app.user.String() != "33333333-3333-3333-3333-333333333333" {
		t.Fatalf("handler got %+v", app)
	}

	app = &fakeLibrary{}
	rec = serveLibrary(app, http.MethodGet, "/v1/profile/library", "", true, nil)
	var body struct{ Items []json.RawMessage }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Items == nil || app.user != viewer {
		t.Fatalf("own empty library: %s", rec.Body)
	}
	for _, query := range []string{"?limit=x", "?offset=-1"} {
		if rec := serveLibrary(&fakeLibrary{}, http.MethodGet, profilePath+query, "", false, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d", query, rec.Code)
		}
	}
}

func TestLibraryAuth(t *testing.T) {
	for _, target := range []struct{ method, path string }{
		{http.MethodGet, entryPath}, {http.MethodPatch, entryPath}, {http.MethodDelete, entryPath}, {http.MethodGet, "/v1/profile/library"},
	} {
		app := &fakeLibrary{entry: watching()}
		if rec := serveLibrary(app, target.method, target.path, `{"rating":5}`, false, nil); rec.Code != http.StatusUnauthorized || app.changes+app.removes+app.lists != 0 {
			t.Errorf("%s %s without token: status %d", target.method, target.path, rec.Code)
		}
		if rec := serveLibrary(app, target.method, target.path, `{"rating":5}`, true, nil); rec.Code >= 300 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: status %d, Cache-Control %q", target.method, target.path, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	app := &fakeLibrary{}
	deny := func(echo.HandlerFunc) echo.HandlerFunc {
		return func(echo.Context) error { return echo.NewHTTPError(http.StatusNotFound) }
	}
	if rec := serveLibrary(app, http.MethodGet, profilePath, "", false, deny); rec.Code != http.StatusNotFound || app.lists != 0 {
		t.Fatalf("hidden profile: status %d, lists %d", rec.Code, app.lists)
	}
}
