package read_test

import (
	"context"
	"testing"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/internal/infrastructure/read"
	"review-api/internal/modules/library/internal/infrastructure/testdb"
)

func TestListNewestFirstWithTypeFilterAndTotal(t *testing.T) {
	pool := testdb.Pool(t, 0)
	ctx := context.Background()
	user, other := testdb.User(t, pool, 1), testdb.User(t, pool, 2)
	older, newer := testdb.Movie(t, pool, "Older"), testdb.Movie(t, pool, "Newer")
	testdb.Exec(t, pool, `INSERT INTO games (id, title, info, poster_url) VALUES ('00000000-0000-0000-0000-0000000000aa', 'Game', '{"releaseStatus":"completed"}', 'https://img.test/p.png')`)
	testdb.Exec(t, pool, `INSERT INTO user_completions (user_id, reviewable_type, reviewable_id, completed_at) VALUES
		($1, 'movie', $2, '2026-01-01Z'), ($1, 'movie', $3, '2026-01-03Z'),
		($1, 'game', '00000000-0000-0000-0000-0000000000aa', '2026-01-02Z'), ($4, 'movie', $2, '2026-01-05Z')`,
		user, older, newer, other)
	repo := read.NewRepository(pool)

	items, total, err := repo.List(ctx, user, "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(items) != 3 || items[0].Media.Title != "Newer" || items[1].Media.Type != "game" || items[2].Media.ID != older {
		t.Fatalf("total %d items %+v", total, items)
	}
	if items[1].Media.PosterURL != "https://img.test/p.png" || items[1].CompletedAt.IsZero() {
		t.Fatalf("game row %+v", items[1])
	}

	items, total, err = repo.List(ctx, user, "movie", 1, 1)
	if err != nil || total != 2 || len(items) != 1 || items[0].Media.ID != older {
		t.Fatalf("page: total %d items %+v err %v", total, items, err)
	}

	at, err := repo.Status(ctx, user, catalogcontract.Key{Type: "movie", ID: newer})
	if err != nil || at == nil || at.UTC().Format("2006-01-02") != "2026-01-03" {
		t.Fatalf("status %v %v", at, err)
	}
	at, err = repo.Status(ctx, other, catalogcontract.Key{Type: "movie", ID: newer})
	if err != nil || at != nil {
		t.Fatalf("absent status %v %v", at, err)
	}
}
