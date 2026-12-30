package reviews_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/reviews"
	"review-api/internal/platform/database"
	"review-api/internal/platform/httpserver"
)

func TestReviewReportsForAdmin(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := "test_reports_" + uuid.New().String()[:8]
	if _, err := root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := root.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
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
			t.Fatalf("%s: %v", sql, err)
		}
	}
	people := make([]uuid.UUID, 4)
	for i := range people {
		people[i] = uuid.New()
		exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'User')`, people[i], i+1)
	}
	review := func(title, status string) uuid.UUID {
		work, id := uuid.New(), uuid.New()
		exec(`INSERT INTO manga (id, title, info) VALUES ($1, 'Berserk', '{"releaseStatus":"completed"}')`, work)
		exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status) VALUES ($1, $2, 'manga', $3, $4, 8, $5)`,
			id, people[0], work, title, status)
		return id
	}
	report := func(review, reporter uuid.UUID, reason, at string) {
		exec(`INSERT INTO review_reports (id, review_id, reporter_id, reason_code, created_at) VALUES (gen_random_uuid(), $1, $2, $3, $4)`, review, reporter, reason, at)
	}
	hidden, recent := review("Hidden", "draft"), review("Recent", "published")
	review("Nobody complains", "published")
	report(hidden, people[1], "spam", "2026-12-01T10:00:00Z")
	report(hidden, people[2], "other", "2026-12-02T10:00:00Z")
	report(hidden, people[3], "spam", "2026-12-03T10:00:00Z")
	report(recent, people[1], "spam", "2026-12-04T10:00:00Z")

	const token = "test-admin-token-of-at-least-32-characters"
	e := echo.New()
	e.HTTPErrorHandler = httpserver.ErrorHandler
	reviews.New(reviews.Dependencies{Pool: pool, Admin: httpserver.AdminToken(token)}).RegisterHTTP(e.Group("/v1"), nil)
	get := func(query, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/admin/review-reports"+query, nil)
		req.Header.Set(httpserver.AdminTokenHeader, token)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%q: %d %s, want %d", query, rec.Code, rec.Body.String(), status)
		}
		return rec
	}
	type item struct {
		ReviewID       string    `json:"reviewId"`
		AuthorID       string    `json:"authorId"`
		Title          string    `json:"title"`
		Status         string    `json:"status"`
		ReportsCount   int       `json:"reportsCount"`
		Reasons        []string  `json:"reasons"`
		LastReportedAt time.Time `json:"lastReportedAt"`
	}
	list := func(query string) []item {
		t.Helper()
		rec := get(query, token, 200)
		var body struct {
			Items []item `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Error("the list may be cached")
		}
		return body.Items
	}

	get("", "", 401)
	got := list("")
	if len(got) != 2 || got[0].ReviewID != recent.String() || got[1].ReviewID != hidden.String() {
		t.Fatalf("items = %+v", got)
	}
	old := got[1]
	if old.AuthorID != people[0].String() || old.Title != "Hidden" || old.Status != "draft" || old.ReportsCount != 3 ||
		!slices.Equal(old.Reasons, []string{"other", "spam"}) || !old.LastReportedAt.Equal(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("item = %+v", old)
	}
	if got := list("?limit=1"); len(got) != 1 || got[0].ReviewID != recent.String() {
		t.Fatalf("limit=1: %+v", got)
	}
}
