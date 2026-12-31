package reviewshttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/command"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/application/query"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/httpserver"
	"review-api/internal/platform/i18n"
)

func TestMapReviewErrorReason(t *testing.T) {
	var httpErr *httperr.Error
	err := mapReviewError(contract.FieldError{Field: "body", Reason: "too_long"})
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("want 422: %v", err)
	}
	details, _ := httpErr.Details.(map[string]string)
	if details["field"] != "body" || details["reason"] != "too_long" {
		t.Fatalf("details=%v", httpErr.Details)
	}
	if _, ok := details["word"]; ok {
		t.Fatalf("empty word is in details: %v", details)
	}
	if !errors.As(mapReviewError(contract.FieldError{Field: "body", Reason: domain.ReasonProfanity, Word: "слово"}), &httpErr) ||
		httpErr.Details.(map[string]string)["word"] != "слово" || strings.Contains(httpErr.Message, "слово") {
		t.Fatalf("want the word in details only: %+v", httpErr)
	}
	for _, reason := range []string{domain.ReasonTooManyPhotos, domain.ReasonPhotoNotFound, domain.ReasonUltimateRequired} {
		wrapped := fmt.Errorf("save review draft: %w", contract.FieldError{Field: "body", Reason: reason})
		if !errors.As(mapReviewError(wrapped), &httpErr) || httpErr.Status != http.StatusUnprocessableEntity || httpErr.Details.(map[string]string)["reason"] != reason {
			t.Fatalf("%s: %+v", reason, httpErr)
		}
	}
	// Old apps show the message as is only when no field is named.
	for locale, text := range map[i18n.Locale]string{i18n.RU: "Обновите страницу", i18n.EN: "Reload the page"} {
		if !errors.As(outdatedClientError(locale), &httpErr) || httpErr.Status != http.StatusUnprocessableEntity || httpErr.Code != "CLIENT_OUTDATED" ||
			httpErr.Details != nil || !strings.HasPrefix(httpErr.Message, text) {
			t.Fatalf("%s: want 422 CLIENT_OUTDATED: %+v", locale, httpErr)
		}
	}
	if !errors.As(mapReviewError(contract.ErrRevisionConflict), &httpErr) || httpErr.Status != http.StatusConflict || httpErr.Code != "REVISION_CONFLICT" {
		t.Fatalf("want 409 REVISION_CONFLICT: %+v", httpErr)
	}
}

func TestEditorBodyLimit(t *testing.T) {
	e := echo.New()
	handler := middleware.BodyLimit(maxWriteBodyBytes)(func(c echo.Context) error {
		var body saveDraftBody
		if err := c.Bind(&body); err != nil {
			return bindError(err)
		}
		return c.NoContent(http.StatusOK)
	})
	// The app checks the same number: src/features/create-review/model/validate.ts.
	const limit = 640 * 1024
	const head, tail = `{"body":"`, `","revision":1}`
	for _, tc := range []struct{ size, status int }{{limit, http.StatusOK}, {limit + 1, http.StatusRequestEntityTooLarge}} {
		payload := head + strings.Repeat("a", tc.size-len(head)-len(tail)) + tail
		req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(payload))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		status := http.StatusOK
		err := handler(e.NewContext(req, rec))
		var he *echo.HTTPError
		if errors.As(err, &he) {
			status = he.Code
		} else if err != nil {
			t.Fatal(err)
		}
		if status != tc.status {
			t.Fatalf("%d bytes: status=%d want %d", tc.size, status, tc.status)
		}
	}
}

// unusedWriter panics on any call: nothing may be written.
type unusedWriter struct{ ports.ReviewWriter }

type inlineTx struct{}

func (inlineTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type failingUltimate struct{}

func (failingUltimate) IsUltimate(context.Context, uuid.UUID) (bool, error) {
	return false, errors.New("billing is down")
}

func TestCreateReviewUltimateLookupFailure(t *testing.T) {
	h := &Handler{
		createReview: command.NewCreateReviewHandler(unusedWriter{}, &topReader{}, inlineTx{}, failingUltimate{}, nil),
		users:        fixedUsers{id: uuid.New()},
	}
	body := `{"mediaObjectType":"movie","mediaObjectId":"` + uuid.New().String() + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/reviews", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.Header.Set(echo.HeaderAuthorization, "Bearer x")
	rec := httptest.NewRecorder()
	newTestServer(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "billing") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type fixedUsers struct{ id uuid.UUID }

func (u fixedUsers) UserID(context.Context, int64) (uuid.UUID, error) { return u.id, nil }

func withIdentity(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		ctx := authcontract.WithIdentity(c.Request().Context(), authcontract.TelegramIdentity{TelegramID: 1})
		c.SetRequest(c.Request().WithContext(ctx))
		return next(c)
	}
}

func allowAll(next echo.HandlerFunc) echo.HandlerFunc { return next }

func newTestServer(h *Handler) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	e.Use(i18n.Middleware())
	Register(e.Group("/v1"), h, allowAll, withIdentity, nil)
	return e
}

func validationField(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string            `json:"code"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("body=%s", rec.Body.String())
	}
	return body.Error.Details["field"]
}

func TestCreateReviewValidatesMediaKey(t *testing.T) {
	id := uuid.New().String()
	reader := &topReader{}
	h := &Handler{
		createReview: command.NewCreateReviewHandler(nil, reader, nil, nil, nil),
		users:        fixedUsers{id: uuid.New()},
	}
	e := newTestServer(h)
	for _, tc := range []struct{ name, body, field string }{
		{"unknown type", `{"mediaObjectType":"Foo","mediaObjectId":"` + id + `"}`, "mediaObjectType"},
		{"missing type", `{"mediaObjectId":"` + id + `"}`, "mediaObjectType"},
		{"bad id", `{"mediaObjectType":"movie","mediaObjectId":"bad"}`, "mediaObjectId"},
		{"missing id", `{"mediaObjectType":"movie"}`, "mediaObjectId"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/reviews", strings.NewReader(tc.body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			req.Header.Set(echo.HeaderAuthorization, "Bearer x")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if got := validationField(t, rec); got != tc.field {
				t.Fatalf("field=%q want %q", got, tc.field)
			}
			if reader.called {
				t.Fatal("reader called for invalid key")
			}
		})
	}
}

func TestMediaKeyQueryParams(t *testing.T) {
	id := uuid.New()
	for _, path := range []string{"/v1/reviews", "/v1/reviews/draft"} {
		t.Run(path, func(t *testing.T) {
			reader := &topReader{}
			h := &Handler{
				listReviews:  query.NewListReviewsHandler(reader),
				editorReview: query.NewEditorReviewHandler(reader),
				users:        fixedUsers{id: uuid.New()},
			}
			e := newTestServer(h)
			serve := func(q string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodGet, path+q, nil)
				req.Header.Set(echo.HeaderAuthorization, "Bearer x")
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				return rec
			}
			if got := validationField(t, serve("?mediaObjectType=Foo&mediaObjectId="+id.String())); got != "mediaObjectType" {
				t.Fatalf("field=%q", got)
			}
			if got := validationField(t, serve("?mediaObjectId="+id.String())); got != "mediaObjectType" {
				t.Fatalf("field=%q", got)
			}
			if reader.called {
				t.Fatal("reader called for invalid key")
			}
			if rec := serve("?mediaObjectType=manga&mediaObjectId=" + id.String()); rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if reader.media != (catalogcontract.Key{Type: "manga", ID: id}) {
				t.Fatalf("media=%+v", reader.media)
			}
		})
	}
}

func TestMediaObjectTitleLocalized(t *testing.T) {
	id := uuid.New()
	reader := &topReader{items: []ports.Review{
		{ID: uuid.New(), AuthorID: uuid.New(), MediaObject: ports.MediaObjectRef{ID: id, Type: "movie", Title: "Матрица", OriginalTitle: "The Matrix"}},
		{ID: uuid.New(), AuthorID: uuid.New(), MediaObject: ports.MediaObjectRef{ID: id, Type: "movie", Title: "Сталкер"}},
	}}
	e := newTestServer(&Handler{listReviews: query.NewListReviewsHandler(reader)})
	for _, tc := range []struct {
		lang  string
		title []string
	}{
		{"en", []string{"The Matrix", "Сталкер"}},
		{"ru", []string{"Матрица", "Сталкер"}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/media-objects/movie/"+id.String()+"/top-reviews", nil)
			req.Header.Set("Accept-Language", tc.lang)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			var body struct {
				Items []struct {
					MediaObject struct {
						Title string `json:"title"`
					} `json:"mediaObject"`
				} `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Items) != 2 {
				t.Fatalf("status=%d body=%s err=%v", rec.Code, rec.Body.String(), err)
			}
			for i, want := range tc.title {
				if body.Items[i].MediaObject.Title != want {
					t.Fatalf("item %d title=%q want %q", i, body.Items[i].MediaObject.Title, want)
				}
			}
		})
	}
}

type typeWriterStub struct{ code string }

func (w *typeWriterStub) Update(_ context.Context, code string, label, labelEn *string, _ *int, _ *bool) (domain.ReviewType, error) {
	w.code = code
	item := domain.ReviewType{Code: code, Label: "Манга"}
	if labelEn != nil {
		item.LabelEn = *labelEn
	}
	return item, nil
}

func TestAdminReviewTypeCreateRemoved(t *testing.T) {
	writer := &typeWriterStub{}
	e := newTestServer(&Handler{update: command.NewUpdateTypeHandler(writer)})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/review-types", strings.NewReader(`{"code":"x","label":"X"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusNotFound {
		t.Fatalf("POST create: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/v1/admin/review-types/manga", strings.NewReader(`{"labelEn":"Manga"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || writer.code != "manga" || !strings.Contains(rec.Body.String(), `"labelEn":"Manga"`) {
		t.Fatalf("PATCH: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
