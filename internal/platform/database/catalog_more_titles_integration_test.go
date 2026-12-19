package database_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/platform/database"
	"review-api/migrations"
)

const versionBeforeMoreTitles = 48

func TestCatalogMoreTitlesMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	// A fresh catalog stays empty.
	if n := h.count(`SELECT count(*) FROM catalog_items`); n != 0 {
		t.Fatalf("fresh database got %d titles", n)
	}
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeMoreTitles); err != nil {
		t.Fatal(err)
	}

	titles, err := migrations.ReadCatalogMoreTitles()
	if err != nil {
		t.Fatal(err)
	}
	if len(titles) < 3 {
		t.Fatal("snapshot lacks the titles this test needs")
	}
	added, sameKey, sameTitle := titles[0], titles[1], titles[2]

	// A database with titles of its own but none from the live catalog is left alone.
	h.exec(`INSERT INTO movies (id, title, info, external_source, external_id) VALUES ($1, 'Own', '{"releaseStatus":"completed"}', 'tmdb', '1')`, uuid.New())
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM catalog_items`); n != 1 {
		t.Fatalf("a catalog that is not the live one got %d titles", n)
	}
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeMoreTitles); err != nil {
		t.Fatal(err)
	}

	// The live catalog is recognized by a title from the 00047 snapshot.
	base, err := migrations.ReadCatalogEnrichment()
	if err != nil {
		t.Fatal(err)
	}
	marker := base[0]
	h.exec(`INSERT INTO `+catalogTables[marker.Type]+` (id, title, info, external_source, external_id) VALUES ($1, 'Live', '{"releaseStatus":"completed"}', $2, $3)`,
		uuid.New(), marker.Source, marker.ExternalID)

	// Titles added on the live catalog after the snapshot: same external id, same title.
	keyID, titleID := uuid.New(), uuid.New()
	h.exec(`INSERT INTO `+catalogTables[sameKey.Type]+` (id, title, info, external_source, external_id) VALUES ($1, 'Mine', '{"releaseStatus":"ongoing"}', $2, $3)`,
		keyID, sameKey.Source, sameKey.ExternalID)
	h.exec(`INSERT INTO `+catalogTables[sameTitle.Type]+` (id, title, info) VALUES ($1, upper($2), '{"releaseStatus":"ongoing"}')`,
		titleID, sameTitle.Title)

	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	if n := h.count(`SELECT count(*) FROM `+catalogTables[added.Type]+` WHERE external_source = $1 AND external_id = $2
		AND title = $3 AND COALESCE(original_title, '') = $4 AND COALESCE(poster_url, '') = $5 AND info = $6::jsonb
		AND genres = ARRAY(SELECT jsonb_array_elements_text($7::jsonb)) AND created_by IS NULL`,
		added.Source, added.ExternalID, added.Title, added.OriginalTitle, added.PosterURL, string(added.Info), mustJSON(t, added.Genres)); n != 1 {
		t.Fatal("snapshot title was not inserted as stored")
	}
	if n := h.count(`SELECT count(*) FROM `+catalogTables[sameKey.Type]+` WHERE external_source = $1 AND external_id = $2`,
		sameKey.Source, sameKey.ExternalID); n != 1 {
		t.Fatal("title with a known external id was duplicated")
	}
	if n := h.count(`SELECT count(*) FROM `+catalogTables[sameKey.Type]+` WHERE id = $1 AND title = 'Mine'`, keyID); n != 1 {
		t.Fatal("existing title was changed")
	}
	if n := h.count(`SELECT count(*) FROM `+catalogTables[sameTitle.Type]+` WHERE lower(title) = lower($1)`, sameTitle.Title); n != 1 {
		t.Fatal("title with a known name was duplicated")
	}
	if n := h.count(`SELECT count(*) FROM catalog_items WHERE external_source IS NOT NULL`); n != len(titles)+1 {
		t.Fatalf("got %d linked titles, want %d", n, len(titles)+1)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
