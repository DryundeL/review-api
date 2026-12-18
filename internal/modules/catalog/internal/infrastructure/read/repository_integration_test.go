package read_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/modules/catalog/internal/infrastructure"
	catalogread "review-api/internal/modules/catalog/internal/infrastructure/read"
	catalogwrite "review-api/internal/modules/catalog/internal/infrastructure/write"
)

// newPool creates an isolated schema with the 14 per-type tables and the catalog_items view.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "test_catalog_" + strings.ReplaceAll(uuid.New().String()[:8], "-", "")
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
	var selects []string
	for _, code := range contract.Types() {
		table, _ := infrastructure.Table(code)
		_, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE %[1]s (
 id UUID PRIMARY KEY,title TEXT NOT NULL,original_title TEXT,info JSONB NOT NULL,
 genres TEXT[] NOT NULL DEFAULT '{}',countries TEXT[] NOT NULL DEFAULT '{}',
 poster_url TEXT,external_source TEXT,external_id TEXT,created_by UUID,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE UNIQUE INDEX %[1]s_external_uidx ON %[1]s (external_source, external_id) WHERE external_source IS NOT NULL`, table))
		if err != nil {
			t.Fatal(err)
		}
		selects = append(selects, fmt.Sprintf(`SELECT '%s'::TEXT AS type, id, title, original_title, info, poster_url, external_source, external_id, created_by, created_at, genres, countries FROM %s`, code, table))
	}
	if _, err := pool.Exec(ctx, "CREATE VIEW catalog_items AS "+strings.Join(selects, " UNION ALL ")); err != nil {
		t.Fatal(err)
	}
	return pool
}

func newItem(t *testing.T, typ, title string) domain.MediaObject {
	t.Helper()
	item, err := domain.NewImported(domain.Draft{Title: title, Type: typ, ReleaseStatus: "completed"})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestGetByKey(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	item := newItem(t, "movie", "Matrix")
	if err := catalogwrite.NewRepository(pool).Save(ctx, item); err != nil {
		t.Fatal(err)
	}
	repo := catalogread.NewRepository(pool)
	got, err := repo.Get(ctx, contract.Key{Type: "movie", ID: item.ID})
	if err != nil || got.ID != item.ID || got.Type != "movie" || got.Title != "Matrix" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if _, err := repo.Get(ctx, contract.Key{Type: "manga", ID: item.ID}); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("other type err=%v", err)
	}
	if _, err := repo.Get(ctx, contract.Key{Type: "nope", ID: item.ID}); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("unknown type err=%v", err)
	}
}

func TestSearchAllTypesOrderAndLimit(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	repo := catalogread.NewRepository(pool)
	base := time.Now().Add(-time.Hour)
	for i, typ := range []string{"movie", "manga", "game"} {
		item := newItem(t, typ, "Title "+typ)
		if err := catalogwrite.NewRepository(pool).Save(ctx, item); err != nil {
			t.Fatal(err)
		}
		table, _ := infrastructure.Table(typ)
		if _, err := pool.Exec(ctx, fmt.Sprintf("UPDATE %s SET created_at = $1", table), base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	items, err := repo.Search(ctx, "", "", 2)
	if err != nil || len(items) != 2 || items[0].Type != "game" || items[1].Type != "manga" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	items, err = repo.Search(ctx, "title", "movie", 10)
	if err != nil || len(items) != 1 || items[0].Type != "movie" {
		t.Fatalf("typed items=%+v err=%v", items, err)
	}
	if _, err := repo.Search(ctx, "", "nope", 10); err == nil {
		t.Fatal("unknown type must fail")
	}
}

func TestSaveExternalPerType(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	writer := catalogwrite.NewRepository(pool)
	save := func(typ string) error {
		item, err := domain.NewImported(domain.Draft{Title: "X", Type: typ, ReleaseStatus: "completed", ExternalSource: "tmdb", ExternalID: "42"})
		if err != nil {
			t.Fatal(err)
		}
		return writer.Save(ctx, item)
	}
	if err := save("movie"); err != nil {
		t.Fatal(err)
	}
	if err := save("series"); err != nil {
		t.Fatalf("same external pair in another table: %v", err)
	}
	var field contract.FieldError
	if err := save("movie"); !errors.As(err, &field) || field.Field != "external" {
		t.Fatalf("duplicate in same table err=%v", err)
	}
}

func TestInfoRoundTripIntegration(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	year := 1999
	item, err := domain.NewImported(domain.Draft{Title: "Matrix", Type: "movie", Info: &domain.Info{Genre: "sci-fi", ReleaseYear: &year, ReleaseStatus: "completed"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := catalogwrite.NewRepository(pool).Save(ctx, item); err != nil {
		t.Fatal(err)
	}
	repo := catalogread.NewRepository(pool)
	got, err := repo.Get(ctx, contract.Key{Type: "movie", ID: item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Genres) != 1 || got.Genres[0] != "sci-fi" || got.Info.Genre != "" || got.Info.ReleaseYear == nil || *got.Info.ReleaseYear != 1999 || got.Info.ReleaseStatus != "completed" {
		t.Fatalf("info=%+v", got.Info)
	}
	items, err := repo.Search(ctx, "Matrix", "movie", 20)
	if err != nil || len(items) != 1 || items[0].Info.ReleaseStatus != "completed" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestDetailsRoundTripIntegration(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	item, err := domain.NewImported(domain.Draft{
		Title: "Elden Ring", Type: "game", Genres: []string{"Action RPG"}, Countries: []string{"JP"},
		Info: &domain.Info{
			ReleaseStatus: "completed", ReleaseDate: "2022-02-25", Description: "Line one\nline two",
			Platforms: []string{"pc", "ps5"}, Developers: []string{"FromSoftware"}, EarlyAccess: true,
			Links: []domain.Link{{Kind: "steam", URL: "https://store.steampowered.com/app/1245620/"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := catalogwrite.NewRepository(pool).Save(ctx, item); err != nil {
		t.Fatal(err)
	}
	got, err := catalogread.NewRepository(pool).Get(ctx, contract.Key{Type: "game", ID: item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Genres, ",") != "Action RPG" || strings.Join(got.Countries, ",") != "JP" {
		t.Fatalf("genres=%v countries=%v", got.Genres, got.Countries)
	}
	info := got.Info
	if info.ReleaseDate != "2022-02-25" || *info.ReleaseYear != 2022 || info.Description != "Line one\nline two" ||
		strings.Join(info.Platforms, ",") != "pc,ps5" || !info.EarlyAccess || len(info.Links) != 1 || info.Links[0].Kind != "steam" {
		t.Fatalf("info=%+v", info)
	}

	// A title imported without lists reads back empty lists, not NULL.
	bare := newItem(t, "movie", "Bare")
	if err := catalogwrite.NewRepository(pool).Save(ctx, bare); err != nil {
		t.Fatal(err)
	}
	got, err = catalogread.NewRepository(pool).Get(ctx, contract.Key{Type: "movie", ID: bare.ID})
	if err != nil || got.Genres == nil || len(got.Genres) != 0 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
