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

const versionBeforeEnrichment = 46

func TestCatalogEnrichmentMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeEnrichment); err != nil {
		t.Fatal(err)
	}

	patches, err := migrations.ReadCatalogEnrichment()
	if err != nil {
		t.Fatal(err)
	}
	var filled, dated *migrations.EnrichmentPatch
	for i := range patches {
		p := &patches[i]
		var info map[string]any
		if err := json.Unmarshal(p.Info, &info); err != nil {
			t.Fatal(err)
		}
		if filled == nil && len(p.Genres) > 0 {
			filled = p
			continue
		}
		if _, ok := info["releaseDate"]; ok && dated == nil && p.Type != filled.Type {
			dated = p
		}
	}
	if filled == nil || dated == nil {
		t.Fatal("snapshot lacks the patches this test needs")
	}

	insert := func(p *migrations.EnrichmentPatch, info string, genres []string) uuid.UUID {
		id := uuid.New()
		h.exec(`INSERT INTO `+catalogTables[p.Type]+` (id, title, info, genres, external_source, external_id) VALUES ($1, 'T', $2, $3, $4, $5)`,
			id, info, genres, p.Source, p.ExternalID)
		return id
	}
	filledID := insert(filled, `{"releaseStatus":"ongoing"}`, []string{})
	// The stored year disagrees with the snapshot date, and genres are already set.
	datedID := insert(dated, `{"releaseStatus":"completed","releaseYear":1801}`, []string{"keep"})
	untouched := uuid.New()
	h.exec(`INSERT INTO movies (id, title, info, external_source, external_id) VALUES ($1, 'U', '{"releaseStatus":"completed"}', 'nowhere', '1')`, untouched)

	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	table := catalogTables[filled.Type]
	if n := h.count(`SELECT count(*) FROM `+table+` WHERE id = $1 AND genres = $2 AND info->>'releaseStatus' = 'ongoing'
		AND info @> $3::jsonb - 'releaseYear' - 'releaseDate' - 'endDate'`, filledID, filled.Genres, string(filled.Info)); n != 1 {
		t.Fatal("matching row was not filled from the snapshot")
	}
	table = catalogTables[dated.Type]
	if n := h.count(`SELECT count(*) FROM `+table+` WHERE id = $1 AND genres = ARRAY['keep']
		AND (info->>'releaseYear')::int = 1801 AND NOT (info ? 'releaseDate') AND NOT (info ? 'endDate')`, datedID); n != 1 {
		t.Fatal("existing values were overwritten or a conflicting date was kept")
	}
	if n := h.count(`SELECT count(*) FROM movies WHERE id = $1 AND info = '{"releaseStatus":"completed"}' AND genres = '{}'`, untouched); n != 1 {
		t.Fatal("row without a snapshot entry changed")
	}
}
