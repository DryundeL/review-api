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

const versionBeforeEnglishText = 47

func TestCatalogEnglishTextMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	h := sqlHelper{t, ctx, catalogPool(t, ctx)}
	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateDownTo(ctx, h.pool, versionBeforeEnglishText); err != nil {
		t.Fatal(err)
	}

	patches, err := migrations.ReadCatalogEnglishText()
	if err != nil {
		t.Fatal(err)
	}
	var plain, described *migrations.EnglishTextPatch
	for i := range patches {
		p := &patches[i]
		var en map[string]any
		if err := json.Unmarshal(p.En, &en); err != nil {
			t.Fatal(err)
		}
		if _, ok := en["description"]; ok && described == nil {
			described = p
		} else if plain == nil {
			plain = p
		}
	}
	if plain == nil || described == nil {
		t.Fatal("snapshot lacks the patches this test needs")
	}

	insert := func(p *migrations.EnglishTextPatch, info string) uuid.UUID {
		id := uuid.New()
		h.exec(`INSERT INTO `+catalogTables[p.Type]+` (id, title, info, external_source, external_id) VALUES ($1, 'T', $2, $3, $4)`,
			id, info, p.Source, p.ExternalID)
		return id
	}
	plainID := insert(plain, `{"releaseStatus":"ongoing"}`)
	// An English description stored before the migration must survive it.
	describedID := insert(described, `{"releaseStatus":"completed","en":{"description":"Mine"}}`)
	untouched := uuid.New()
	h.exec(`INSERT INTO movies (id, title, info, external_source, external_id) VALUES ($1, 'U', '{"releaseStatus":"completed"}', 'nowhere', '1')`, untouched)

	if err := database.MigrateUp(ctx, h.pool); err != nil {
		t.Fatal(err)
	}

	if n := h.count(`SELECT count(*) FROM `+catalogTables[plain.Type]+` WHERE id = $1 AND info->>'releaseStatus' = 'ongoing'
		AND info->'en' = $2::jsonb`, plainID, string(plain.En)); n != 1 {
		t.Fatal("matching row did not get the English text")
	}
	if n := h.count(`SELECT count(*) FROM `+catalogTables[described.Type]+` WHERE id = $1
		AND info->'en'->>'description' = 'Mine' AND info->'en' @> $2::jsonb - 'description'`, describedID, string(described.En)); n != 1 {
		t.Fatal("stored English text was overwritten or the rest was not added")
	}
	if n := h.count(`SELECT count(*) FROM movies WHERE id = $1 AND info = '{"releaseStatus":"completed"}'`, untouched); n != 1 {
		t.Fatal("row without a snapshot entry changed")
	}
}
