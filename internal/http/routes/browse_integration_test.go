package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/browse"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

func TestBrowseIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "test_browse_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
	exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, 1, 'Author'), ($2, 2, 'Author')`, id(1), id(2))
	// 50 described movies, 2001..2050; every fifth one is also a drama.
	exec(`INSERT INTO movies (id,title,original_title,info,genres,poster_url)
		SELECT ('00000000-0000-4000-8000-' || lpad((1000+n)::text, 12, '0'))::uuid, 'Фильм ' || n, 'Movie ' || n,
			jsonb_build_object('releaseStatus','completed','description','Plot','releaseYear',2000+n),
			CASE WHEN n % 5 = 0 THEN ARRAY['slice of life','drama'] ELSE ARRAY['slice of life'] END,
			'https://cdn.example.com/p.jpg'
		FROM generate_series(1,50) n`)
	// Without a year: described, reviewed only, draft only, blank description.
	exec(`INSERT INTO movies (id,title,info,genres) VALUES
		($1,'Без года','{"releaseStatus":"completed","description":"Plot"}','{western}'),
		($2,'Только обзор','{"releaseStatus":"completed"}','{western}'),
		($3,'Черновик','{"releaseStatus":"completed"}','{western}'),
		($4,'Пустое','{"releaseStatus":"completed","description":" "}','{western}')`, id(11), id(12), id(13), id(14))
	exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES
		($1,$5,'movie',$7,'Published',8,'published'),
		($2,$6,'movie',$7,'Published',9,'published'),
		($3,$5,'movie',$8,'Draft',8,'draft'),
		($4,$5,'movie',$9,'Draft',1,'draft')`,
		id(21), id(22), id(23), id(24), id(1), id(2), id(12), id(13), id(1050))

	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Browse: browse.New(browse.Dependencies{Pool: pool})}, APIOptions{})
	type genre struct {
		Genre, Slug string
		Count       int
	}
	type section struct {
		Type   string
		Count  int
		Genres []genre
	}
	type item struct {
		ID, Type, Title, PosterURL string
		ReleaseYear                *int
		AverageRating              *float64
	}
	type page struct {
		Type               string
		Genre              *genre
		Genres             []genre
		Count, Page, Pages int
		Items              []item
		Types              []section
	}
	get := func(path, lang string, status int) page {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept-Language", lang)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var p page
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	genres := []genre{{"slice of life", "slice-of-life", 50}, {"drama", "drama", 10}}
	index := get("/v1/catalog", "ru", 200)
	var movies *section
	for i := range index.Types {
		if index.Types[i].Type == "movie" {
			movies = &index.Types[i]
		}
	}
	if movies == nil {
		t.Fatalf("index=%+v", index)
	}
	if movies.Count != 52 || !reflect.DeepEqual(movies.Genres, genres) {
		t.Fatalf("movies=%+v", movies)
	}

	first := get("/v1/catalog/movie", "ru", 200)
	if first.Count != 52 || first.Page != 1 || first.Pages != 2 || len(first.Items) != 48 || first.Genre != nil || !reflect.DeepEqual(first.Genres, genres) {
		t.Fatalf("first=%+v", first)
	}
	top := first.Items[0]
	if top.Title != "Фильм 50" || top.Type != "movie" || *top.ReleaseYear != 2050 || top.PosterURL == "" || top.AverageRating != nil {
		t.Fatalf("top=%+v", top)
	}
	if en := get("/v1/catalog/movie", "en", 200); en.Items[0].Title != "Movie 50" {
		t.Fatalf("english title=%q", en.Items[0].Title)
	}
	second := get("/v1/catalog/movie?page=2", "ru", 200)
	titles := []string{}
	for _, it := range second.Items {
		titles = append(titles, it.Title)
	}
	if !reflect.DeepEqual(titles, []string{"Фильм 2", "Фильм 1", "Без года", "Только обзор"}) {
		t.Fatalf("second page=%v", titles)
	}
	if avg := second.Items[3].AverageRating; avg == nil || *avg != 8.5 {
		t.Fatalf("average=%v", avg)
	}
	drama := get("/v1/catalog/movie?genre=drama", "ru", 200)
	if drama.Count != 10 || len(drama.Items) != 10 || drama.Genre == nil || drama.Genre.Slug != "drama" || drama.Items[1].Title != "Фильм 45" {
		t.Fatalf("drama=%+v", drama)
	}
	if got := get("/v1/catalog/movie/genres", "ru", 200); !reflect.DeepEqual(got.Genres, genres) {
		t.Fatalf("genres=%+v", got.Genres)
	}
	for _, path := range []string{
		"nope", "movie?genre=western", "movie?genre=slice%20of%20life", "movie?page=3", "nope/genres",
		"movie?page=0", "movie?page=-1", "movie?page=abc", "movie?page=99999999999999999999",
	} {
		get("/v1/catalog/"+path, "ru", 404)
	}
}
