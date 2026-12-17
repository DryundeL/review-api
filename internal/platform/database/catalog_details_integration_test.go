package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/platform/database"
)

// versionBeforeDetails is the last migration with info as JSON and a single info.genre.
const versionBeforeDetails = 45

func TestCatalogDetailsMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeDetails); err != nil {
		t.Fatal(err)
	}

	withGenre, plain := uuid.New(), uuid.New()
	h.exec(`INSERT INTO movies (id, title, info) VALUES ($1, 'Матрица', '{"releaseStatus":"completed","genre":"sci-fi","releaseYear":1999}')`, withGenre)
	h.exec(`INSERT INTO games (id, title, info) VALUES ($1, 'Game', $2)`, plain, infoCompleted)

	for round := range 2 {
		if err := database.MigrateUp(ctx, h.pool); err != nil {
			t.Fatalf("round %d up: %v", round, err)
		}
		if n := h.count(`SELECT count(*) FROM movies WHERE id = $1 AND genres = ARRAY['sci-fi'] AND NOT (info ? 'genre')
			AND (info->>'releaseYear')::int = 1999 AND countries = '{}'`, withGenre); n != 1 {
			t.Fatalf("round %d: genre not moved into genres", round)
		}
		if n := h.count(`SELECT count(*) FROM catalog_items WHERE type = 'game' AND id = $1 AND genres = '{}' AND countries = '{}'`, plain); n != 1 {
			t.Fatalf("round %d: catalog_items lacks the new columns", round)
		}

		if err := database.MigrateDownTo(ctx, h.pool, versionBeforeDetails); err != nil {
			t.Fatalf("round %d down: %v", round, err)
		}
		if n := h.count(`SELECT count(*) FROM movies WHERE id = $1 AND info->>'genre' = 'sci-fi'`, withGenre); n != 1 {
			t.Fatalf("round %d: genre not restored on down", round)
		}
		if n := h.count(`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND column_name IN ('genres', 'countries')`); n != 0 {
			t.Fatalf("round %d: %d list columns left after down", round, n)
		}
	}

	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO books (id, title, info, genres, countries) VALUES ($1, 'B', $2, $3, $4)`
	h.exec(insert, uuid.New(), `{"releaseStatus":"completed","authors":["A"],"isbn13":"9780306406157"}`, []string{"Drama"}, []string{"RU"})
	h.wantErr(checkViolation, "books_info_chk", insert, uuid.New(), `{"releaseStatus":"completed","genre":"x"}`, []string{}, []string{})
	h.wantErr(checkViolation, "books_info_chk", insert, uuid.New(), `[]`, []string{}, []string{})
	h.wantErr(checkViolation, "books_genres_chk", insert, uuid.New(), infoCompleted, []string{""}, []string{})
	h.wantErr(checkViolation, "books_genres_chk", insert, uuid.New(), infoCompleted, make([]string, 11), []string{})
	h.wantErr(checkViolation, "books_countries_chk", insert, uuid.New(), infoCompleted, []string{}, []string{"rus"})
	h.wantErr("23502", "", insert, uuid.New(), infoCompleted, nil, []string{})
}
