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

// CatalogEnrichment is a gzipped JSONL snapshot of public metadata (Shikimori, AniList,
// Wikidata, ru.wikipedia, SteamSpy, OpenLibrary) for the catalog, keyed by external source
// and id. It is applied offline, so a deploy never waits on third-party APIs.
// Exported read-only for validation tests; never modify it.
//
//go:embed catalog_enrichment.jsonl.gz
var CatalogEnrichment []byte

// enrichmentTables mirrors the catalog table map; a type outside it aborts the migration.
var enrichmentTables = map[string]string{
	"manga": "manga", "manhwa": "manhwa", "manhua": "manhua", "light_novel": "light_novels",
	"comic": "comics", "book": "books", "series": "series", "movie": "movies",
	"dorama": "doramas", "anime_series": "anime_series", "anime_movie": "anime_movies",
	"cartoon_series": "cartoon_series", "cartoon_movie": "cartoon_movies", "game": "games",
}

const enrichmentBatch = 500

// EnrichmentPatch is one row of the snapshot.
type EnrichmentPatch struct {
	Type       string          `json:"type"`
	Source     string          `json:"source"`
	ExternalID string          `json:"externalId"`
	Genres     []string        `json:"genres"`
	Countries  []string        `json:"countries"`
	Info       json.RawMessage `json:"info"`
}

func init() {
	goose.AddMigrationContext(upCatalogEnrichment, downCatalogEnrichment)
}

// ReadCatalogEnrichment decodes the snapshot.
func ReadCatalogEnrichment() ([]EnrichmentPatch, error) {
	zr, err := gzip.NewReader(bytes.NewReader(CatalogEnrichment))
	if err != nil {
		return nil, fmt.Errorf("catalog enrichment: %w", err)
	}
	defer func() { _ = zr.Close() }()
	scanner := bufio.NewScanner(zr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []EnrichmentPatch
	for scanner.Scan() {
		var p EnrichmentPatch
		if err := json.Unmarshal(scanner.Bytes(), &p); err != nil {
			return nil, fmt.Errorf("catalog enrichment line %d: %w", len(out)+1, err)
		}
		if _, ok := enrichmentTables[p.Type]; !ok {
			return nil, fmt.Errorf("catalog enrichment line %d: unknown type %q", len(out)+1, p.Type)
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
		return nil, fmt.Errorf("catalog enrichment: %w", err)
	}
	return out, nil
}

// upCatalogEnrichment fills only what is empty: genres and countries when the row has none,
// info keys the row does not have yet. A snapshot date that disagrees with the stored
// release year is dropped, so the year stays authoritative. Rows are matched by
// (external_source, external_id); titles added after the snapshot are left as they are.
func upCatalogEnrichment(ctx context.Context, tx *sql.Tx) error {
	// A catalog without external ids (a fresh database) has nothing to match: skip decoding.
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM catalog_items WHERE external_source IS NOT NULL)`).Scan(&linked); err != nil {
		return fmt.Errorf("catalog enrichment: %w", err)
	}
	if !linked {
		return nil
	}
	patches, err := ReadCatalogEnrichment()
	if err != nil {
		return err
	}
	byType := make(map[string][]EnrichmentPatch)
	for _, p := range patches {
		byType[p.Type] = append(byType[p.Type], p)
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, typ := range types {
		// table comes from the constant map above, never from input.
		query := fmt.Sprintf(`
			UPDATE %s AS t SET
				genres = CASE WHEN cardinality(t.genres) = 0 THEN s.genres ELSE t.genres END,
				countries = CASE WHEN cardinality(t.countries) = 0 THEN s.countries ELSE t.countries END,
				info = (CASE
						WHEN jsonb_typeof(t.info->'releaseYear') = 'number'
							AND s.info ? 'releaseDate'
							AND left(s.info->>'releaseDate', 4) <> t.info->>'releaseYear'
						THEN s.info - 'releaseDate' - 'endDate' - 'releaseYear'
						ELSE s.info
					END) || jsonb_strip_nulls(t.info),
				updated_at = NOW()
			FROM jsonb_to_recordset($1::jsonb)
				AS s(source TEXT, "externalId" TEXT, genres TEXT[], countries TEXT[], info JSONB)
			WHERE t.external_source = s.source AND t.external_id = s."externalId"
		`, enrichmentTables[typ])
		rows := byType[typ]
		for start := 0; start < len(rows); start += enrichmentBatch {
			end := min(start+enrichmentBatch, len(rows))
			batch, err := json.Marshal(rows[start:end])
			if err != nil {
				return fmt.Errorf("catalog enrichment %s: %w", typ, err)
			}
			if _, err := tx.ExecContext(ctx, query, batch); err != nil {
				return fmt.Errorf("catalog enrichment %s: %w", typ, err)
			}
		}
	}
	return nil
}

// downCatalogEnrichment keeps the data: after the update it cannot be told apart from
// values set by later imports, and the schema is unchanged.
func downCatalogEnrichment(context.Context, *sql.Tx) error {
	return nil
}
