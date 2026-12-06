package database_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/platform/database"
)

// versionBeforeReviewCounters precedes 00042 (comments_count) and 00044 (likes recount).
const versionBeforeReviewCounters = 41

// TestReviewCounterMigrations seeds drifted data before 00042 and checks that the migrations
// backfill comments_count and recount likes_count from the source tables.
func TestReviewCounterMigrations(t *testing.T) {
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
	schema := "test_review_counters_" + uuid.New().String()[:8]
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
	if err := database.MigrateDownTo(ctx, pool, versionBeforeReviewCounters); err != nil {
		t.Fatal(err)
	}
	h := sqlHelper{t: t, ctx: ctx, pool: pool}

	users := make([]uuid.UUID, 4)
	for i := range users {
		users[i] = uuid.New()
		h.exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'U')`, users[i], i+1)
	}
	work := uuid.New()
	h.exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'Movie', '{"releaseStatus":"completed"}')`, work)
	inflated, exact, empty := uuid.New(), uuid.New(), uuid.New()
	// inflated: 2 likes and 1 dislike stored as 7; exact: matches; empty: no votes but 3.
	h.exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status, likes_count) VALUES
		($1, $4, 'movie', $7, 'A', 8, 'published', 7),
		($2, $5, 'movie', $7, 'B', 7, 'published', 1),
		($3, $6, 'movie', $7, 'C', 6, 'published', 3)`, inflated, exact, empty, users[0], users[1], users[2], work)
	h.exec(`INSERT INTO review_votes (review_id, user_id, is_like) VALUES ($1, $3, true), ($1, $4, true), ($1, $5, false), ($2, $3, true)`,
		inflated, exact, users[1], users[2], users[3])
	root, reply := uuid.New(), uuid.New()
	h.exec(`INSERT INTO review_comments (id, review_id, author_id, parent_id, body, created_at) VALUES
		($1, $3, $4, NULL, 'root', NOW()), ($2, $3, $5, $1, 'reply', NOW())`, root, reply, inflated, users[1], users[2])

	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id              uuid.UUID
		likes, comments int
	}{{inflated, 2, 2}, {exact, 1, 0}, {empty, 0, 0}} {
		var likes, comments int
		if err := pool.QueryRow(ctx, `SELECT likes_count, comments_count FROM reviews WHERE id = $1`, tc.id).Scan(&likes, &comments); err != nil {
			t.Fatal(err)
		}
		if likes != tc.likes || comments != tc.comments {
			t.Fatalf("review %s: likes=%d comments=%d, want %d %d", tc.id, likes, comments, tc.likes, tc.comments)
		}
	}
	// The recount is a data fix: rolling it back keeps the corrected values and re-applying is a no-op.
	if err := database.MigrateDownTo(ctx, pool, 43); err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var likes int
	if err := pool.QueryRow(ctx, `SELECT likes_count FROM reviews WHERE id = $1`, inflated).Scan(&likes); err != nil || likes != 2 {
		t.Fatalf("after down/up: likes=%d %v", likes, err)
	}
}
