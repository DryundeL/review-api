package migrations

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/pressly/goose/v3"
)

// CatalogEnglishText is a gzipped JSONL snapshot of English descriptions (en.wikipedia,
// AniList, OpenLibrary) and Latin names of people and companies (Shikimori, Wikidata) for
// titles enriched by migration 00047. It holds only values that differ from the Russian
// ones. Exported read-only for validation tests; never modify it.
//
//go:embed catalog_english_text.jsonl.gz
var CatalogEnglishText []byte

// EnglishTextPatch is one row of the snapshot: En is the info.en object.
type EnglishTextPatch struct {
	Type       string          `json:"type"`
	Source     string          `json:"source"`
	ExternalID string          `json:"externalId"`
	En         json.RawMessage `json:"en"`
}

func init() {
	goose.AddMigrationContext(upCatalogEnglishText, downCatalogEnglishText)
}

// ReadCatalogEnglishText decodes the snapshot.
func ReadCatalogEnglishText() ([]EnglishTextPatch, error) {
	zr, err := gzip.NewReader(bytes.NewReader(CatalogEnglishText))
	if err != nil {
		return nil, fmt.Errorf("catalog english text: %w", err)
	}
	defer func() { _ = zr.Close() }()
	scanner := bufio.NewScanner(zr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []EnglishTextPatch
	for scanner.Scan() {
		var p EnglishTextPatch
		if err := json.Unmarshal(scanner.Bytes(), &p); err != nil {
			return nil, fmt.Errorf("catalog english text line %d: %w", len(out)+1, err)
		}
		if _, ok := enrichmentTables[p.Type]; !ok {
			return nil, fmt.Errorf("catalog english text line %d: unknown type %q", len(out)+1, p.Type)
		}
		out = append(out, p)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("catalog english text: %w", err)
	}
	return out, nil
}

// upCatalogEnglishText adds info.en to rows matched by (external_source, external_id).
// English values already stored win over the snapshot, so nothing is overwritten.
func upCatalogEnglishText(ctx context.Context, tx *sql.Tx) error {
	// A catalog without external ids (a fresh database) has nothing to match: skip decoding.
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM catalog_items WHERE external_source IS NOT NULL)`).Scan(&linked); err != nil {
		return fmt.Errorf("catalog english text: %w", err)
	}
	if !linked {
		return nil
	}
	patches, err := ReadCatalogEnglishText()
	if err != nil {
		return err
	}
	byType := make(map[string][]EnglishTextPatch)
	for _, p := range patches {
		byType[p.Type] = append(byType[p.Type], p)
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, typ := range types {
		// table comes from the constant map in 00047, never from input.
		query := fmt.Sprintf(`
			UPDATE %s AS t SET
				info = jsonb_set(t.info, '{en}', s.en || COALESCE(jsonb_strip_nulls(t.info->'en'), '{}')),
				updated_at = NOW()
			FROM jsonb_to_recordset($1::jsonb) AS s(source TEXT, "externalId" TEXT, en JSONB)
			WHERE t.external_source = s.source AND t.external_id = s."externalId"
				AND jsonb_typeof(s.en) = 'object'
				AND (t.info->'en' IS NULL OR jsonb_typeof(t.info->'en') = 'object')
		`, enrichmentTables[typ])
		rows := byType[typ]
		for start := 0; start < len(rows); start += enrichmentBatch {
			end := min(start+enrichmentBatch, len(rows))
			batch, err := json.Marshal(rows[start:end])
			if err != nil {
				return fmt.Errorf("catalog english text %s: %w", typ, err)
			}
			if _, err := tx.ExecContext(ctx, query, batch); err != nil {
				return fmt.Errorf("catalog english text %s: %w", typ, err)
			}
		}
	}
	return nil
}

// downCatalogEnglishText keeps the data: info.en may also come from imports after the
// migration, and code without English support ignores it.
func downCatalogEnglishText(context.Context, *sql.Tx) error {
	return nil
}
