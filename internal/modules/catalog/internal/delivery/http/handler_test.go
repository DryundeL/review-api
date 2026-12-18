package cataloghttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/application/query"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/platform/httpserver"
	"review-api/internal/platform/i18n"
)

type memTx struct{}

func (memTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type memWriter struct{}

func (memWriter) Save(context.Context, domain.MediaObject) error { return nil }

type memTypes struct{}

func (memTypes) RequireActive(context.Context, []string) error { return nil }

type memRatings contract.Rating

func (r memRatings) MediaRating(context.Context, contract.Key) (contract.Rating, error) {
	return contract.Rating(r), nil
}

func detail(repo ports.Reader, rating contract.Rating) *query.GetMediaObjectDetailHandler {
	return query.NewGetMediaObjectDetailHandler(query.NewGetMediaObjectHandler(repo), memRatings(rating))
}

type memPublisher struct{}

func (memPublisher) Publish(context.Context, string, string, any) error { return nil }

func TestImportRequiresAdminAndRejectsBadPoster(t *testing.T) {
	t.Parallel()
	h := NewHandler(
		command.NewImportMediaObjectsHandler(memWriter{}, memTx{}, memTypes{}, memPublisher{}),
		detail(missingItems{}, contract.Rating{}),
		query.NewSearchMediaObjectsHandler(missingItems{}),
	)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	token := strings.Repeat("a", 32)
	Register(e.Group("/v1"), h, httpserver.AdminToken(token))

	req := httptest.NewRequest(http.MethodPost, "/v1/admin/media-objects/import", strings.NewReader(`{"items":[{"title":"Фильм","type":"movie","releaseStatus":"completed"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/admin/media-objects/import", strings.NewReader(`{"items":[{"title":"Фильм","type":"movie","releaseStatus":"completed","posterUrl":"https://10.0.0.1/a.jpg"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpserver.AdminTokenHeader, token)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/admin/media-objects/import", strings.NewReader(`{"items":[{"title":"Фильм","originalTitle":"Movie","type":"movie","genre":"drama","releaseStatus":"completed"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpserver.AdminTokenHeader, token)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Count != 1 || len(body.Items) != 1 || body.Items[0].Type != "movie" || body.Items[0].OriginalTitle != "Movie" || body.Items[0].Info.Genre != "drama" {
		t.Fatalf("body = %+v", body)
	}
}

func TestImportCSV(t *testing.T) {
	t.Parallel()
	h := NewHandler(
		command.NewImportMediaObjectsHandler(memWriter{}, memTx{}, memTypes{}, memPublisher{}),
		detail(missingItems{}, contract.Rating{}),
		query.NewSearchMediaObjectsHandler(missingItems{}),
	)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	token := strings.Repeat("b", 32)
	Register(e.Group("/v1"), h, httpserver.AdminToken(token))

	csvBody := "title,original_title,type,genre,release_status,release_year,poster_url\nМатрица,The Matrix,movie,sci-fi,completed,1999,https://cdn.example/p.jpg\n"
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/media-objects/import", strings.NewReader(csvBody))
	req.Header.Set("Content-Type", "text/csv")
	req.Header.Set(httpserver.AdminTokenHeader, token)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Count != 1 || body.Items[0].OriginalTitle != "The Matrix" || body.Items[0].Info.Genre != "sci-fi" {
		t.Fatalf("body = %+v", body)
	}
}

type missingItems struct{}

func (missingItems) Get(context.Context, contract.Key) (ports.MediaObject, error) {
	return ports.MediaObject{}, contract.ErrNotFound
}

func (missingItems) Search(context.Context, string, string, int) ([]ports.MediaObject, error) {
	return nil, nil
}

func TestImportNestedInfo(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"json", "application/json", `{"items":[{"title":"Matrix","type":"movie","info":{"genre":"sci-fi","releaseYear":1999,"releaseStatus":"completed"}}]}`, 201},
		{"csv", "text/csv", "title,type,info\nMatrix,movie,\"{\"\"genre\"\":\"\"sci-fi\"\",\"\"releaseYear\"\":1999,\"\"releaseStatus\"\":\"\"completed\"\"}\"\n", 201},
		{"invalid year", "application/json", `{"items":[{"title":"Matrix","type":"movie","info":{"releaseYear":1700,"releaseStatus":"completed"}}]}`, 422},
		{"invalid status", "application/json", `{"items":[{"title":"Matrix","type":"movie","info":{"releaseStatus":"unknown"}}]}`, 422},
		{"mixed", "application/json", `{"items":[{"title":"Matrix","type":"movie","genre":"drama","info":{"releaseStatus":"completed"}}]}`, 422},
		{"null csv info", "text/csv", "title,type,info\nMatrix,movie,null\n", 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(command.NewImportMediaObjectsHandler(memWriter{}, memTx{}, memTypes{}, memPublisher{}), nil, nil)
			e := echo.New()
			e.HTTPErrorHandler = httpserver.ErrorHandler
			e.POST("/import", h.Import)
			req := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.status == 201 {
				var body struct {
					Items []struct {
						Info domain.Info `json:"info"`
					} `json:"items"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if len(body.Items) != 1 || body.Items[0].Info.Genre != "sci-fi" || body.Items[0].Info.ReleaseYear == nil || *body.Items[0].Info.ReleaseYear != 1999 {
					t.Fatalf("body=%s", rec.Body.String())
				}
				var raw map[string]any
				json.Unmarshal(rec.Body.Bytes(), &raw)
				item := raw["items"].([]any)[0].(map[string]any)
				if _, exists := item["releaseStatus"]; exists {
					t.Fatal("legacy field in response")
				}
			}
		})
	}
}

type multiItems map[uuid.UUID]ports.MediaObject

func (m multiItems) Get(_ context.Context, key contract.Key) (ports.MediaObject, error) {
	if item, ok := m[key.ID]; ok && item.Type == key.Type {
		return item, nil
	}
	return ports.MediaObject{}, contract.ErrNotFound
}

func (multiItems) Search(context.Context, string, string, int) ([]ports.MediaObject, error) {
	return nil, nil
}

func TestGetByTypeAndID(t *testing.T) {
	t.Parallel()
	item := ports.MediaObject{ID: uuid.New(), Type: "movie", Title: "Матрица", OriginalTitle: "The Matrix"}
	noOriginal := ports.MediaObject{ID: uuid.New(), Type: "manga", Title: "Берсерк"}
	repo := multiItems{item.ID: item, noOriginal.ID: noOriginal}
	h := NewHandler(nil, detail(repo, contract.Rating{}), nil)
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	Register(e.Group("/v1"), h, nil)

	do := func(path string, locale i18n.Locale) (*httptest.ResponseRecorder, itemJSON) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(i18n.WithLocale(req.Context(), locale))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var body itemJSON
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec, body
	}
	if rec, body := do("/v1/media-objects/movie/"+item.ID.String(), i18n.RU); rec.Code != http.StatusOK || body.Title != "Матрица" || body.OriginalTitle != "The Matrix" {
		t.Fatalf("ru: %d %s", rec.Code, rec.Body.String())
	}
	if rec, body := do("/v1/media-objects/movie/"+item.ID.String(), i18n.EN); rec.Code != http.StatusOK || body.Title != "The Matrix" || body.OriginalTitle != "The Matrix" {
		t.Fatalf("en: %d %s", rec.Code, rec.Body.String())
	}
	if rec, body := do("/v1/media-objects/manga/"+noOriginal.ID.String(), i18n.EN); rec.Code != http.StatusOK || body.Title != "Берсерк" {
		t.Fatalf("en fallback: %d %s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{
		"/v1/media-objects/Foo/" + item.ID.String(),
		"/v1/media-objects/movie/bad",
		"/v1/media-objects/manga/" + item.ID.String(),
	} {
		if rec, _ := do(path, i18n.RU); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
	}
}

func TestGetIncludesRating(t *testing.T) {
	t.Parallel()
	item := ports.MediaObject{ID: uuid.New(), Type: "movie", Title: "Матрица"}
	avg := 7.7
	for _, tc := range []struct {
		rating contract.Rating
		want   []string
	}{
		{contract.Rating{}, []string{`"averageRating":null`, `"ratingsCount":0`}},
		{contract.Rating{Average: &avg, Count: 3}, []string{`"averageRating":7.7`, `"ratingsCount":3`}},
	} {
		e := echo.New()
		e.HTTPErrorHandler = httpserver.ErrorHandler
		Register(e.Group("/v1"), NewHandler(nil, detail(multiItems{item.ID: item}, tc.rating), nil), nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/media-objects/movie/"+item.ID.String(), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
		for _, w := range tc.want {
			if !strings.Contains(rec.Body.String(), w) {
				t.Fatalf("want %s in %s", w, rec.Body.String())
			}
		}
	}
}

func TestImportDetails(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
		field                   string
	}{
		{"json game", "application/json", `{"items":[{"title":"Elden Ring","type":"game","genres":["Action RPG","Souls-like"],"countries":["jp"],
			"info":{"releaseStatus":"completed","releaseDate":"2022-02-25","platforms":["pc","ps5"],"developers":["FromSoftware"],
			"links":[{"kind":"steam","url":"https://store.steampowered.com/app/1245620/"}]}}]}`, 201, ""},
		{"csv lists", "text/csv", "title,type,release_status,genres,countries\nElden Ring,game,completed,Action RPG|Souls-like,jp\n", 201, ""},
		{"detail of another type", "application/json", `{"items":[{"title":"Matrix","type":"movie","info":{"releaseStatus":"completed","platforms":["pc"]}}]}`, 422, "platforms"},
		{"store on foreign host", "application/json", `{"items":[{"title":"Elden Ring","type":"game","info":{"releaseStatus":"completed",
			"links":[{"kind":"steam","url":"https://steam.example.com/app/1"}]}}]}`, 422, "links"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(command.NewImportMediaObjectsHandler(memWriter{}, memTx{}, memTypes{}, memPublisher{}), nil, nil)
			e := echo.New()
			e.HTTPErrorHandler = httpserver.ErrorHandler
			e.POST("/import", h.Import)
			req := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.status != http.StatusCreated {
				var body struct {
					Error struct {
						Details map[string]any `json:"details"`
					} `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Details["field"] != tc.field {
					t.Fatalf("body=%s", rec.Body.String())
				}
				return
			}
			var body importResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			item := body.Items[0]
			if strings.Join(item.Genres, ",") != "Action RPG,Souls-like" || strings.Join(item.Countries, ",") != "JP" || item.Info.Genre != "Action RPG" {
				t.Fatalf("item=%+v", item)
			}
		})
	}
}

func TestResponseListsAreArrays(t *testing.T) {
	out := itemResponse(ports.MediaObject{ID: uuid.New(), Title: "T", Type: "movie"}, i18n.RU)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"genres":[]`) || !strings.Contains(string(raw), `"countries":[]`) {
		t.Fatalf("json=%s", raw)
	}
}

func TestInfoFollowsLocale(t *testing.T) {
	item := ports.MediaObject{ID: uuid.New(), Title: "T", Type: "movie", Info: domain.Info{
		ReleaseStatus: "completed",
		Description:   "Описание",
		Cast:          []string{"Актёр"},
		En:            &domain.InfoText{Description: "Description"},
	}}
	ru, en := itemResponse(item, i18n.RU), itemResponse(item, i18n.EN)
	if ru.Info.Description != "Описание" || ru.Info.En != nil {
		t.Fatalf("ru info = %+v", ru.Info)
	}
	if en.Info.Description != "Description" || en.Info.Cast[0] != "Актёр" || en.Info.En != nil {
		t.Fatalf("en info = %+v", en.Info)
	}
}
