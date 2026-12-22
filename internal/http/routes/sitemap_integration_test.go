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
	// Author 3 has only a draft; authors 4 and 5 have published reviews.
	exec(`INSERT INTO reviews (id,author_id,reviewable_type,reviewable_id,title,rating,status,published_at) VALUES
		($1,$4,'movie',$7,'Draft',8,'draft',NULL),
		($2,$5,'movie',$8,'Published',8,'published','2026-09-01T00:00:00Z'),
		($3,$6,'movie',$9,'Published',8,'published','2026-09-02T00:00:00Z')`,
		id(26), id(24), id(25), id(3), id(4), id(5), id(12), id(14), id(15))
	// Tops: only published, public, alive and not moderated ones (directly or via the template).
	exec(`INSERT INTO list_templates (id,author_id,type_code,title) VALUES ($1,$3,'movie','T'),($2,$3,'movie','Hidden')`, id(51), id(52), id(1))
	exec(`UPDATE list_templates SET moderation_hidden_at = NOW() WHERE id = $1`, id(52))
	exec(`INSERT INTO list_template_versions (id,template_id,revision,author_id,type_code,format,title) VALUES
		($1,$3,1,$5,'movie','tiers','T'),($2,$4,1,$5,'movie','tiers','Hidden')`, id(53), id(54), id(51), id(52), id(1))
	exec(`INSERT INTO list_results (id,author_id,template_id,version_id,title,status,visibility,first_published_at,deleted_at,moderation_hidden_at,updated_at) VALUES
		($1,$8,$9,$10,'Public','published','public',NOW(),NULL,NULL,'2026-12-01T10:00:00.5+03:00'),
		($2,$8,$9,$10,'Draft','draft','public',NULL,NULL,NULL,NOW()),
		($3,$8,$9,$10,'Unlisted','published','unlisted',NOW(),NULL,NULL,NOW()),
		($4,$8,$9,$10,'Deleted','published','public',NOW(),NOW(),NULL,NOW()),
		($5,$8,$9,$10,'Moderated','published','public',NOW(),NULL,NOW(),NOW()),
		($6,$8,$11,$12,'Hidden template','published','public',NOW(),NULL,NULL,NOW()),
		($7,$8,$9,$10,'Public too','published','public',NOW(),NULL,NULL,'2026-12-02T00:00:00Z')`,
		id(61), id(62), id(63), id(64), id(65), id(66), id(67), id(1), id(51), id(53), id(52), id(54))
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
		"reviews":      {id(21), id(23), id(24), id(25)},
		"authors":      {id(1), id(4), id(5)},
		"list-results": {id(61), id(67)},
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
	if len(p.Items) != 3 || p.Items[0].ID != id(23) {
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
	for _, item := range getDated("/v1/sitemap/list-results").Items {
		dates["top:"+item.ID] = item.UpdatedAt
	}
	for key, want := range map[string]string{
		"review:" + id(21): "2026-11-01T00:00:00Z",
		"review:" + id(23): "2026-11-02T03:04:05Z",
		"author:" + id(1):  "2026-11-01T00:00:00Z", // latest published review
		"author:" + id(5):  "2026-09-02T00:00:00Z",
		"top:" + id(61):    "2026-12-01T07:00:00Z",
		"top:" + id(67):    "2026-12-02T00:00:00Z",
	} {
		if dates[key] != want {
			t.Fatalf("%s updatedAt=%q want %q", key, dates[key], want)
		}
	}

	t.Run("media", func(t *testing.T) {
		// Described works are listed without reviews; a blank description does not count.
		exec(`INSERT INTO books (id,title,info) VALUES
			($1,'Described','{"releaseStatus":"completed","description":"Plot"}'),
			($2,'Blank','{"releaseStatus":"completed","description":" "}')`, id(33), id(34))
		exec(`INSERT INTO anime_movies (id,title,info) VALUES ($1,'Described','{"releaseStatus":"completed","description":"Plot"}')`, id(35))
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
		// Works with neither a published review nor a description (movie 12, books 32 and 34)
		// are excluded. Without reviews the date is unknown and omitted.
		want := []string{
			"anime_movie:" + id(35) + "@",
			"book:" + id(31) + "@2026-10-01T00:00:00Z",
			"book:" + id(33) + "@",
			"game:" + id(11) + "@2026-10-03T00:00:00Z",
			"movie:" + id(11) + "@2026-11-02T03:04:05Z", // latest of two published reviews
			"movie:" + id(13) + "@2026-10-02T00:00:00Z",
			"movie:" + id(14) + "@2026-09-01T00:00:00Z",
			"movie:" + id(15) + "@2026-09-02T00:00:00Z",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("media=%v want=%v", got, want)
		}
		// Unpublishing the only review removes an undescribed work, also behind a cursor.
		exec(`UPDATE reviews SET status = 'draft' WHERE id = $1`, id(43))
		p := getDated("/v1/sitemap/media?cursor=movie:" + id(11))
		if len(p.Items) != 2 || p.Items[0].ID != id(14) || p.NextCursor != "" {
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
