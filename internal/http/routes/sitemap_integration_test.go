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

	"review-api/internal/modules/sitemap"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

func TestSitemapIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "test_sitemap_" + uuid.New().String()[:8]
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
	// Deterministic IDs also exercise pagination across hidden rows.
	id := func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
	for i := 1; i <= 5; i++ {
		exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'Author')`, id(i), i)
	}
	exec(`INSERT INTO user_settings (user_id, language, is_profile_private) VALUES ($1,'en',false),($2,'en',true),($3,'en',false)`, id(1), id(2), id(4))
	for i := 11; i <= 15; i++ {
		exec(`INSERT INTO movies (id,title,info) VALUES ($1,'Work','{"releaseStatus":"completed"}')`, id(i))
	}
	exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status) VALUES
		($1,$4,'movie',$6,'Published',8,'published'),
		($2,$4,'movie',$7,'Draft',8,'draft'),
		($3,$5,'movie',$6,'Published by private author',8,'published')`, id(21), id(22), id(23), id(1), id(2), id(11), id(12))
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	SetupAPIRoutes(e, APIModules{Sitemap: sitemap.New(sitemap.Dependencies{Pool: pool})}, APIOptions{})
	type page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	get := func(path string, status int) page {
		t.Helper()
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != status {
			t.Fatalf("%s: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var p page
		if status == 200 {
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store")
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if p.Items == nil {
				t.Fatal("items must be an array")
			}
		}
		return p
	}
	for entity, expected := range map[string][]string{
		"reviews": {id(21), id(23)},
		"authors": {id(1), id(3), id(4), id(5)},
	} {
		t.Run(entity, func(t *testing.T) {
			got := []string{}
			cursor := ""
			for n := 0; ; n++ {
				if n > 5 {
					t.Fatal("pagination did not terminate")
				}
				p := get("/v1/sitemap/"+entity+"?limit=2&cursor="+cursor, 200)
				for _, item := range p.Items {
					got = append(got, item.ID)
				}
				if p.NextCursor == "" {
					break
				}
				cursor = p.NextCursor
			}
			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("IDs=%v want=%v", got, expected)
			}
		})
	}
	for _, path := range []string{
		"unknown", "media-objects", "reviews?limit=0", "reviews?limit=1001", "reviews?limit=abc", "reviews?cursor=invalid",
	} {
		get("/v1/sitemap/"+path, 422)
	}
	p := get("/v1/sitemap/reviews?cursor="+id(99), 200)
	if len(p.Items) != 0 || p.NextCursor != "" {
		t.Fatalf("last page: %+v", p)
	}
	// Deleted boundary rows do not invalidate a cursor.
	exec(`DELETE FROM reviews WHERE id=$1`, id(22))
	p = get("/v1/sitemap/reviews?cursor="+id(22), 200)
	if len(p.Items) != 1 || p.Items[0].ID != id(23) {
		t.Fatalf("deleted cursor: %+v", p)
	}
	// Visibility is evaluated on every request, including subsequent pages.
	exec(`UPDATE user_settings SET is_profile_private=true WHERE user_id=$1`, id(4))
	p = get("/v1/sitemap/authors?cursor="+id(3), 200)
	if len(p.Items) != 1 || p.Items[0].ID != id(5) {
		t.Fatalf("private profile leaked: %+v", p)
	}

	// updatedAt: the latest published version, normalized to UTC seconds.
	exec(`UPDATE reviews SET published_at = '2026-11-01T00:00:00Z' WHERE id = $1`, id(21))
	exec(`UPDATE reviews SET published_at = '2026-11-02T06:04:05.678+03:00' WHERE id = $1`, id(23))
	exec(`UPDATE users SET created_at = '2026-01-01T00:00:00Z' WHERE id = $1`, id(3))
	type datedPage struct {
		Items []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			UpdatedAt string `json:"updatedAt"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	getDated := func(path string) datedPage {
		t.Helper()
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var p datedPage
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.Items == nil {
			t.Fatal("items must be an array")
		}
		return p
	}
	dates := map[string]string{}
	for _, item := range getDated("/v1/sitemap/reviews").Items {
		dates["review:"+item.ID] = item.UpdatedAt
	}
	for _, item := range getDated("/v1/sitemap/authors").Items {
		dates["author:"+item.ID] = item.UpdatedAt
	}
	for key, want := range map[string]string{
		"review:" + id(21): "2026-11-01T00:00:00Z",
		"review:" + id(23): "2026-11-02T03:04:05Z",
		"author:" + id(1):  "2026-11-01T00:00:00Z", // latest published review
		"author:" + id(3):  "2026-01-01T00:00:00Z", // no reviews: account creation
	} {
		if dates[key] != want {
			t.Fatalf("%s updatedAt=%q want %q", key, dates[key], want)
		}
	}

	t.Run("media", func(t *testing.T) {
		exec(`INSERT INTO books (id,title,info) VALUES ($1,'Book','{"releaseStatus":"completed"}'),($2,'Book','{"releaseStatus":"completed"}')`, id(31), id(32))
		// Same UUID in two types: only the (type, id) pair is unique.
		exec(`INSERT INTO games (id,title,info) VALUES ($1,'Game','{"releaseStatus":"completed"}')`, id(11))
		exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status,published_at) VALUES
			($1,$5,'book',$7,'Published',8,'published','2026-10-01T00:00:00Z'),
			($2,$5,'book',$8,'Draft',8,'draft',NULL),
			($3,$5,'movie',$9,'Published',8,'published','2026-10-02T00:00:00Z'),
			($4,$6,'game',$10,'Published',8,'published','2026-10-03T00:00:00Z')`,
			id(41), id(42), id(43), id(44), id(3), id(4), id(31), id(32), id(13), id(11))
		got := []string{}
		cursor := ""
		for n := 0; ; n++ {
			if n > 5 {
				t.Fatal("pagination did not terminate")
			}
			p := getDated("/v1/sitemap/media?limit=2&cursor=" + cursor)
			if len(p.Items) > 2 {
				t.Fatalf("page over limit: %+v", p)
			}
			for _, item := range p.Items {
				got = append(got, item.Type+":"+item.ID+"@"+item.UpdatedAt)
			}
			if p.NextCursor == "" {
				break
			}
			if last := p.Items[len(p.Items)-1]; p.NextCursor != last.Type+":"+last.ID {
				t.Fatalf("cursor %q does not point at the last item", p.NextCursor)
			}
			cursor = p.NextCursor
		}
		// Drafts and works without reviews (movie 12, 14, 15, book 32) are excluded.
		want := []string{
			"book:" + id(31) + "@2026-10-01T00:00:00Z",
			"game:" + id(11) + "@2026-10-03T00:00:00Z",
			"movie:" + id(11) + "@2026-11-02T03:04:05Z", // latest of two published reviews
			"movie:" + id(13) + "@2026-10-02T00:00:00Z",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("media=%v want=%v", got, want)
		}
		// Unpublishing the only review removes the work, also behind a cursor.
		exec(`UPDATE reviews SET status = 'draft' WHERE id = $1`, id(43))
		p := getDated("/v1/sitemap/media?cursor=movie:" + id(11))
		if len(p.Items) != 0 || p.NextCursor != "" {
			t.Fatalf("unpublished work leaked: %+v", p)
		}
		for _, path := range []string{
			"media?limit=0", "media?limit=1001", "media?cursor=" + id(11), "media?cursor=unknown:" + id(11),
			"media?cursor=movie:bad", "media?cursor=movie:" + uuid.Nil.String(),
		} {
			get("/v1/sitemap/"+path, 422)
		}
	})
}
