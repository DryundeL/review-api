package read

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/platform/database"
)

func TestUserMediaRatings(t *testing.T) {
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
	t.Cleanup(admin.Close)
	schema := "test_user_ratings_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, 1, 'A'), ($2, 2, 'B')`, user, other)
	movie := func() catalogcontract.Key {
		id := uuid.New()
		exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'M', '{"releaseStatus":"completed"}')`, id)
		return catalogcontract.Key{Type: "movie", ID: id}
	}
	review := func(author uuid.UUID, media catalogcontract.Key, rating int, status string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, draft_rating, status)
			VALUES ($1, $2, $3, $4, 'R', $5, 1, $6)`, id, author, media.Type, media.ID, rating, status)
		return id
	}
	published, draft, foreign := movie(), movie(), movie()
	reviewID := review(user, published, 9, "published")
	review(user, draft, 8, "draft")
	review(other, foreign, 7, "published")

	repo := NewReviewRepository(pool)
	got, err := repo.UserMediaRatings(ctx, user, []catalogcontract.Key{
		published, draft, foreign, {Type: "game", ID: published.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[published] != (contract.UserRating{ReviewID: reviewID, Rating: 9}) {
		t.Fatalf("got %+v", got)
	}
	// Nothing to look up must not need a database at all.
	if got, err := NewReviewRepository(nil).UserMediaRatings(ctx, user, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty input: %v %v", got, err)
	}
}
