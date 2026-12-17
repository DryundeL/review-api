package write_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"review-api/internal/modules/library/internal/infrastructure/testdb"
	"review-api/internal/platform/database"
)

func TestUserCompletionsRejectUnknownWork(t *testing.T) {
	pool := testdb.Pool(t, 0)
	user := testdb.User(t, pool, 1)
	_, err := pool.Exec(context.Background(),
		`INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'movie', $2)`, user, uuid.New())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("want 23503, got %v", err)
	}
}

func TestUserCompletionsGoneWithWorkAndUser(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	user, other := testdb.User(t, pool, 1), testdb.User(t, pool, 2)
	movie, kept := testdb.Movie(t, pool, "Gone"), testdb.Movie(t, pool, "Kept")
	for _, u := range []uuid.UUID{user, other} {
		testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'movie', $2), ($1, 'movie', $3)`, u, movie, kept)
	}
	testdb.Exec(t, pool, `DELETE FROM movies WHERE id = $1`, movie)
	testdb.Exec(t, pool, `DELETE FROM users WHERE id = $1`, other)
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM user_completions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("want only (user, kept) left, got %d rows", n)
	}
}

func TestUserCompletionsBackfillPublishedReviews(t *testing.T) {
	pool := testdb.Pool(t, 40)
	ctx := context.Background()
	author := testdb.User(t, pool, 1)
	published, draft := testdb.Movie(t, pool, "Published"), testdb.Movie(t, pool, "Draft")
	testdb.Exec(t, pool, `INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status, created_at, published_at)
		VALUES ($1, $2, 'movie', $3, 'R', 8, 'published', '2025-12-30T00:00:00Z', '2026-01-02T00:00:00Z'), ($4, $2, 'movie', $5, 'R', 8, 'draft', NOW(), NULL)`,
		uuid.New(), author, published, uuid.New(), draft)
	testdb.Migrate(t, pool, 0)
	rows, err := pool.Query(ctx, `SELECT reviewable_id, created_at::date::text FROM user_completions WHERE user_id = $1`, author)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id uuid.UUID
		var day string
		if err := rows.Scan(&id, &day); err != nil {
			t.Fatal(err)
		}
		if id != published || day != "2026-01-02" {
			t.Fatalf("unexpected row %s %s", id, day)
		}
		got = append(got, day)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 backfilled row, got %d", len(got))
	}
}

func TestUserCompletionsMigrationRollsBack(t *testing.T) {
	pool := testdb.Pool(t, 0)
	if err := database.MigrateDownTo(context.Background(), pool, 40); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass('user_completions') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("user_completions survived rollback")
	}
	testdb.Exec(t, pool, `DELETE FROM movies WHERE id = $1`, testdb.Movie(t, pool, "After rollback"))
}
