package read_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	searchread "review-api/internal/modules/search/internal/infrastructure/read"
	"review-api/internal/platform/database"
)

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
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
	t.Cleanup(admin.Close)
	schema := "test_search_" + strings.ReplaceAll(uuid.New().String()[:8], "-", "")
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
	return pool
}

func TestSearchRepositoryWithNullOriginalTitle(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	user, plain, withOrig := uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, 424242, 'U')`, user)
	exec(`INSERT INTO manga (id, title, info) VALUES ($1, 'Berserk', '{"releaseStatus":"completed"}')`, plain)
	exec(`INSERT INTO movies (id, title, original_title, info) VALUES ($1, 'Berserk Film', 'Berserk Movie', '{"releaseStatus":"completed"}')`, withOrig)
	exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status, comments_count)
		VALUES ($1, $3, 'manga', $4, 'Berserk review', 8, 'published', 4), ($2, $3, 'movie', $5, 'Other', 7, 'published', 0)`,
		uuid.New(), uuid.New(), user, plain, withOrig)

	repo := searchread.NewRepository(pool)

	top, err := repo.TopMedia(ctx, 10)
	if err != nil || len(top) != 2 {
		t.Fatalf("TopMedia: %v %+v", err, top)
	}
	for _, m := range top {
		if m.ID == plain && (m.OriginalTitle != "" || m.Type != "manga") {
			t.Fatalf("plain trend = %+v", m)
		}
		if m.ID == withOrig && m.OriginalTitle != "Berserk Movie" {
			t.Fatalf("orig trend = %+v", m)
		}
	}

	reviews, err := repo.SearchReviews(ctx, "Berserk", 10)
	if err != nil || len(reviews) != 1 || reviews[0].MediaObject.ID != plain || reviews[0].MediaObject.OriginalTitle != "" || reviews[0].MediaObject.Type != "manga" || reviews[0].CommentsCount != 4 {
		t.Fatalf("SearchReviews: %v %+v", err, reviews)
	}

	media, err := repo.SearchMedia(ctx, "Berserk", 10)
	if err != nil || len(media) != 2 {
		t.Fatalf("SearchMedia: %v %+v", err, media)
	}
	for _, m := range media {
		if m.Type == "" {
			t.Fatalf("hit without type: %+v", m)
		}
	}

	types, err := repo.TopTypes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, tt := range types {
		counts[tt.Code] = tt.ReviewsCount
	}
	if counts["manga"] != 1 || counts["movie"] != 1 {
		t.Fatalf("TopTypes counts = %v", counts)
	}
}
