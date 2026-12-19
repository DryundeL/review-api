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

// CatalogMoreTitles is a gzipped JSONL snapshot of popular titles the catalog lacked
// (about 200 per type), with the same sources and fields as migrations 00047 and 00048:
// Shikimori, AniList, Wikidata, Wikipedia, SteamSpy and OpenLibrary. Exported read-only for
// validation tests; never modify it.
//
//go:embed catalog_more_titles.jsonl.gz
var CatalogMoreTitles []byte

// NewTitle is one row of the snapshot, in the normalized form an import produces.
type NewTitle struct {
	Type          string          `json:"type"`
	Source        string          `json:"source"`
	ExternalID    string          `json:"externalId"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"originalTitle,omitempty"`
	PosterURL     string          `json:"posterUrl,omitempty"`
	Genres        []string        `json:"genres"`
	Countries     []string        `json:"countries"`
	Info          json.RawMessage `json:"info"`
}

func init() {
	goose.AddMigrationContext(upCatalogMoreTitles, downCatalogMoreTitles)
}

// ReadCatalogMoreTitles decodes the snapshot.
func ReadCatalogMoreTitles() ([]NewTitle, error) {
	zr, err := gzip.NewReader(bytes.NewReader(CatalogMoreTitles))
	if err != nil {
		return nil, fmt.Errorf("catalog more titles: %w", err)
	}
	defer func() { _ = zr.Close() }()
	scanner := bufio.NewScanner(zr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []NewTitle
	for scanner.Scan() {
		var p NewTitle
		if err := json.Unmarshal(scanner.Bytes(), &p); err != nil {
			return nil, fmt.Errorf("catalog more titles line %d: %w", len(out)+1, err)
		}
		if _, ok := enrichmentTables[p.Type]; !ok {
			return nil, fmt.Errorf("catalog more titles line %d: unknown type %q", len(out)+1, p.Type)
		}
		if p.Genres == nil {
			p.Genres = []string{}
		}
		if p.Countries == nil {
			p.Countries = []string{}
		}
		out = append(out, p)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("catalog more titles: %w", err)
	}
	return out, nil
}

// upCatalogMoreTitles adds the snapshot titles to a populated catalog. A title is skipped
// when its table already has the same external id or the same title, so titles added since
// the snapshot was taken are never duplicated.
func upCatalogMoreTitles(ctx context.Context, tx *sql.Tx) error {
	// Seeding is for the live catalog only, recognized by the titles migration 00047 enriched;
	// any other database (development, tests) is left as it is.
	live, err := isLiveCatalog(ctx, tx)
	if err != nil || !live {
		return err
	}
	titles, err := ReadCatalogMoreTitles()
	if err != nil {
		return err
	}
	byType := make(map[string][]NewTitle)
	for _, p := range titles {
		byType[p.Type] = append(byType[p.Type], p)
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, typ := range types {
		// table comes from the constant map in 00047, never from input.
		table := enrichmentTables[typ]
		query := fmt.Sprintf(`
			INSERT INTO %[1]s (id, title, original_title, info, genres, countries, poster_url, external_source, external_id)
			SELECT gen_random_uuid(), s.title, NULLIF(s."originalTitle", ''), s.info,
				ARRAY(SELECT jsonb_array_elements_text(s.genres)), ARRAY(SELECT jsonb_array_elements_text(s.countries)),
				NULLIF(s."posterUrl", ''), s.source, s."externalId"
			FROM jsonb_to_recordset($1::jsonb) AS s(source TEXT, "externalId" TEXT, title TEXT, "originalTitle" TEXT,
				"posterUrl" TEXT, genres JSONB, countries JSONB, info JSONB)
			WHERE NOT EXISTS (SELECT 1 FROM %[1]s AS t WHERE lower(t.title) = lower(s.title))
			ON CONFLICT (external_source, external_id) WHERE external_source IS NOT NULL DO NOTHING
		`, table)
		rows := byType[typ]
		for start := 0; start < len(rows); start += enrichmentBatch {
			end := min(start+enrichmentBatch, len(rows))
			batch, err := json.Marshal(rows[start:end])
			if err != nil {
				return fmt.Errorf("catalog more titles %s: %w", typ, err)
			}
			if _, err := tx.ExecContext(ctx, query, batch); err != nil {
				return fmt.Errorf("catalog more titles %s: %w", typ, err)
			}
		}
	}
	return nil
}

// isLiveCatalog reports whether the catalog holds any title from the 00047 snapshot.
func isLiveCatalog(ctx context.Context, tx *sql.Tx) (bool, error) {
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM catalog_items WHERE external_source IS NOT NULL)`).Scan(&linked); err != nil {
		return false, fmt.Errorf("catalog more titles: %w", err)
	}
	if !linked {
		return false, nil
	}
	known, err := ReadCatalogEnrichment()
	if err != nil {
		return false, err
	}
	type key struct {
		Source     string `json:"source"`
		ExternalID string `json:"externalId"`
	}
	keys := make([]key, len(known))
	for i, p := range known {
		keys[i] = key{p.Source, p.ExternalID}
	}
	batch, err := json.Marshal(keys)
	if err != nil {
		return false, fmt.Errorf("catalog more titles: %w", err)
	}
	var live bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM catalog_items AS c
			JOIN jsonb_to_recordset($1::jsonb) AS k(source TEXT, "externalId" TEXT)
				ON c.external_source = k.source AND c.external_id = k."externalId"
		)`, batch).Scan(&live); err != nil {
		return false, fmt.Errorf("catalog more titles: %w", err)
	}
	return live, nil
}

// downCatalogMoreTitles keeps the titles: by then they may have reviews and list entries,
// which the catalog triggers protect from deletion.
func downCatalogMoreTitles(context.Context, *sql.Tx) error {
	return nil
}
