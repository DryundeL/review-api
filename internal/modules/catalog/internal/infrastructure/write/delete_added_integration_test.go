package write_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/query"
	"review-api/internal/modules/catalog/internal/infrastructure"
	catalogread "review-api/internal/modules/catalog/internal/infrastructure/read"
	catalogwrite "review-api/internal/modules/catalog/internal/infrastructure/write"
	"review-api/internal/platform/database"
	"review-api/internal/platform/transaction"
)

type world struct {
	t    *testing.T
	pool *pgxpool.Pool
	user uuid.UUID
}

// newWorld applies the real migrations: removal depends on their triggers.
func newWorld(t *testing.T) *world {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "test_added_" + uuid.New().String()[:8]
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
	w := &world{t: t, pool: pool, user: uuid.New()}
	w.exec(`INSERT INTO users (id, telegram_id, first_name, username) VALUES ($1, 1, 'U', 'adder')`, w.user)
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) title(typ string, by *uuid.UUID, at time.Time) contract.Key {
	w.t.Helper()
	table, _ := infrastructure.Table(typ)
	id := uuid.New()
	w.exec(fmt.Sprintf(`INSERT INTO %s (id, title, info, created_by, created_at, external_source, external_id)
		VALUES ($1, 'Title', '{"releaseStatus":"completed"}', $2, $3, 'test', $4)`, table), id, by, at, id.String())
	return contract.Key{Type: typ, ID: id}
}

func TestDeleteAddedIntegration(t *testing.T) {
	w := newWorld(t)
	ctx, now := context.Background(), time.Now()
	h := command.NewDeleteAddedHandler(catalogwrite.NewRepository(w.pool), transaction.NewPgxManager(w.pool))
	inUse := func(err error, kind string, count int) bool {
		var used contract.InUseError
		return errors.As(err, &used) && used.By == kind && used.Count == count
	}

	t.Run("only added ones", func(t *testing.T) {
		imported := w.title("movie", nil, now)
		for _, key := range []contract.Key{imported, {Type: "movie", ID: uuid.New()}} {
			if err := h.Handle(ctx, key, true); !errors.Is(err, contract.ErrNotFound) {
				t.Error(err)
			}
		}
		if w.count(`SELECT count(*) FROM movies WHERE id = $1`, imported.ID) != 1 {
			t.Error("an imported title is removed")
		}
	})

	t.Run("reviews and drafts stay", func(t *testing.T) {
		for _, status := range []string{"published", "draft"} {
			key := w.title("movie", &w.user, now)
			w.exec(`INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, rating, status) VALUES ($1, $2, 'movie', $3, 'A', 8, $4)`,
				uuid.New(), w.user, key.ID, status)
			if err := h.Handle(ctx, key, true); !inUse(err, contract.UsedByReviews, 1) {
				t.Errorf("%s: %v", status, err)
			}
		}
	})

	t.Run("libraries need force", func(t *testing.T) {
		key, other := w.title("game", &w.user, now), uuid.New()
		w.exec(`INSERT INTO users (id, telegram_id, first_name) VALUES ($1, 2, 'V')`, other)
		w.exec(`INSERT INTO user_completions (user_id, reviewable_type, reviewable_id) VALUES ($1, 'game', $3), ($2, 'game', $3)`, w.user, other, key.ID)
		if err := h.Handle(ctx, key, false); !inUse(err, contract.UsedByLibraries, 2) {
			t.Error(err)
		}
		if err := h.Handle(ctx, key, true); err != nil {
			t.Error(err)
		}
		if n := w.count(`SELECT count(*) FROM user_completions WHERE reviewable_id = $1`, key.ID); n != 0 {
			t.Errorf("%d library records are left", n)
		}
	})

	t.Run("battles keep their options in every type", func(t *testing.T) {
		for _, typ := range contract.Types() {
			key, battle := w.title(typ, &w.user, now), uuid.New()
			w.exec(`INSERT INTO battles (id, author_id, question) VALUES ($1, $2, 'Which one?')`, battle, w.user)
			w.exec(`INSERT INTO battle_options (battle_id, id, position, title, image_url, media_object_type, media_object_id)
				VALUES ($1, $2, 0, 'Title', 'https://example.org/a.jpg', $3, $4)`, battle, uuid.New(), typ, key.ID)
			if err := h.Handle(ctx, key, false); err != nil {
				t.Errorf("%s: %v", typ, err)
			}
			if w.count(`SELECT count(*) FROM battle_options WHERE battle_id = $1 AND title = 'Title' AND media_object_type IS NULL AND media_object_id IS NULL`, battle) != 1 {
				t.Errorf("%s: the option keeps a dead link", typ)
			}
			w.exec(`DELETE FROM battles WHERE id = $1`, battle)
		}
	})
}

func TestAddedListIntegration(t *testing.T) {
	w := newWorld(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	w.title("movie", nil, at)
	want := map[uuid.UUID]bool{}
	for _, typ := range []string{"movie", "game", "book", "comic", "manga"} {
		want[w.title(typ, &w.user, at).ID] = true
	}
	h := query.NewAddedTitlesHandler(catalogread.NewRepository(w.pool))
	cursor, pages := "", 0
	for {
		page, err := h.Handle(context.Background(), cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if !want[item.ID] || item.AddedBy != w.user || item.Username != "adder" || !item.AddedAt.Equal(at) {
				t.Errorf("item %+v", item)
			}
			delete(want, item.ID)
		}
		pages++
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if len(want) != 0 || pages != 3 {
		t.Errorf("left %d, pages %d", len(want), pages)
	}
	for _, bad := range []string{"x", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z_x", "x_" + uuid.NewString()} {
		if _, err := h.Handle(context.Background(), bad, 2); err == nil {
			t.Errorf("cursor %q is accepted", bad)
		}
	}
}
