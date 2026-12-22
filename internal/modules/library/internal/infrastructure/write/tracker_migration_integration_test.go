package write_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/library/internal/infrastructure/testdb"
	"review-api/internal/platform/database"
)

const versionBeforeTracker = 49

func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTrackerMigrationKeepsMarks(t *testing.T) {
	pool := testdb.Pool(t, versionBeforeTracker)
	ctx := context.Background()
	user, movie := testdb.User(t, pool, 1), testdb.Movie(t, pool, "M")
	marked := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, created_at) VALUES ($1, 'movie', $2, $3)`, user, movie, marked)
	testdb.Migrate(t, pool, 0)

	var status string
	var progress, rating *int
	var started, completed, updated *time.Time
	if err := pool.QueryRow(ctx, `SELECT status, progress, rating, started_at, completed_at, updated_at FROM user_completions`).
		Scan(&status, &progress, &rating, &started, &completed, &updated); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || progress != nil || rating != nil || started != nil {
		t.Fatalf("entry %s %v %v %v", status, progress, rating, started)
	}
	if completed == nil || !completed.Equal(marked) || !updated.Equal(marked) {
		t.Fatalf("dates %v %v, want %v", completed, updated, marked)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events`); n != 1 {
		t.Fatalf("events %d", n)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE user_id = $1 AND reviewable_type = 'movie' AND reviewable_id = $2
		AND from_status IS NULL AND to_status = 'completed' AND source = 'backfill' AND occurred_at = $3`, user, movie, marked); n != 1 {
		t.Fatal("backfill event does not match the mark")
	}
}

// The previous binary keeps inserting three columns while a deploy is running.
func TestOldInsertFormStillWorks(t *testing.T) {
	pool := testdb.Pool(t, 0)
	user, movie := testdb.User(t, pool, 1), testdb.Movie(t, pool, "M")
	testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'movie', $2)`, user, movie)
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions WHERE status = 'completed' AND completed_at IS NOT NULL`); n != 1 {
		t.Fatal("old insert form does not produce a completed entry")
	}
}

func TestTrackerConstraints(t *testing.T) {
	pool := testdb.Pool(t, 0)
	user, movie := testdb.User(t, pool, 1), testdb.Movie(t, pool, "M")
	for name, values := range map[string]string{
		"status":            `'paused', NULL, NULL, NULL`,
		"rating":            `'planned', NULL, 11, NULL`,
		"progress":          `'planned', -1, NULL, NULL`,
		"completed no date": `'completed', NULL, NULL, NULL`,
		"planned with date": `'planned', NULL, NULL, NOW()`,
	} {
		_, err := pool.Exec(context.Background(), `INSERT INTO user_completions
			(user_id, reviewable_type, reviewable_id, status, progress, rating, completed_at) VALUES ($1, 'movie', $2, `+values+`)`, user, movie)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("%s: want 23514, got %v", name, err)
		}
	}
}

func TestHistoryGoesWithEntry(t *testing.T) {
	pool := testdb.Pool(t, 0)
	for name, remove := range map[string]string{
		"entry": `DELETE FROM user_completions WHERE user_id = $1 AND reviewable_id = $2`,
		"user":  `DELETE FROM users WHERE id = $1 AND $2::uuid IS NOT NULL`,
		"work":  `DELETE FROM movies WHERE id = $2 AND $1::uuid IS NOT NULL`,
	} {
		user, movie := testdb.User(t, pool, int64(uuid.New().ID())), testdb.Movie(t, pool, "M")
		testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'movie', $2)`, user, movie)
		testdb.Exec(t, pool, `INSERT INTO library_events (user_id, reviewable_type, reviewable_id, to_status, source, occurred_at)
			VALUES ($1, 'movie', $2, 'completed', 'user', NOW())`, user, movie)
		testdb.Exec(t, pool, remove, user, movie)
		if n := countRows(t, pool, `SELECT COUNT(*) FROM library_events WHERE user_id = $1`, user); n != 0 {
			t.Errorf("%s: %d events left", name, n)
		}
	}
}

func TestTrackerMigrationDown(t *testing.T) {
	pool := testdb.Pool(t, 0)
	user := testdb.User(t, pool, 1)
	planned, completed := testdb.Movie(t, pool, "P"), testdb.Movie(t, pool, "C")
	testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, status, completed_at)
		VALUES ($1, 'movie', $2, 'planned', NULL), ($1, 'movie', $3, 'completed', NOW())`, user, planned, completed)
	if err := database.MigrateDownTo(context.Background(), pool, versionBeforeTracker); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions`); n != 1 {
		t.Fatalf("rows %d", n)
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM user_completions WHERE reviewable_id = $1`, completed); n != 1 {
		t.Fatal("completed mark was lost")
	}
	if n := countRows(t, pool, `SELECT COUNT(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'library_events'`); n != 0 {
		t.Fatal("library_events survived rollback")
	}
}
