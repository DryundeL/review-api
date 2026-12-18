package domain

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"review-api/migrations"
)

// TestCatalogEnrichmentSnapshotIsValid guards migration 00047: every patch must pass the
// same validation as an import and already be in normalized form, so the migration writes
// exactly what the API would have accepted. Genres are English, like the stored game genres.
func TestCatalogEnrichmentSnapshotIsValid(t *testing.T) {
	t.Parallel()
	patches, err := migrations.ReadCatalogEnrichment()
	if err != nil {
		t.Fatal(err)
	}
	if len(patches) == 0 {
		t.Fatal("snapshot is empty")
	}
	seen := make(map[[3]string]struct{}, len(patches))
	for i, p := range patches {
		key := [3]string{p.Type, p.Source, p.ExternalID}
		if _, dup := seen[key]; dup {
			t.Fatalf("patch %d: duplicate %v", i, key)
		}
		seen[key] = struct{}{}

		var info Info
		if err := json.Unmarshal(p.Info, &info); err != nil {
			t.Fatalf("patch %d %v: %v", i, key, err)
		}
		if info.ReleaseStatus != "" || info.Genre != "" {
			t.Fatalf("patch %d %v: snapshot must not set releaseStatus or genre", i, key)
		}
		info.ReleaseStatus = "completed"
		item, err := NewImported(Draft{Title: "T", Type: p.Type, Genres: p.Genres, Countries: p.Countries, Info: &info})
		if err != nil {
			t.Fatalf("patch %d %v: %v", i, key, err)
		}
		for _, g := range p.Genres {
			if strings.ContainsFunc(g, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) {
				t.Fatalf("patch %d %v: genre %q is not English", i, key, g)
			}
		}
		if !reflect.DeepEqual(item.Genres, p.Genres) || !reflect.DeepEqual(item.Countries, p.Countries) {
			t.Fatalf("patch %d %v: lists not normalized: %v %v", i, key, item.Genres, item.Countries)
		}
		item.Info.ReleaseStatus = ""
		got, err := json.Marshal(item.Info)
		if err != nil {
			t.Fatal(err)
		}
		var want, normalized map[string]any
		if err := json.Unmarshal(p.Info, &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got, &normalized); err != nil {
			t.Fatal(err)
		}
		delete(normalized, "releaseStatus")
		if !reflect.DeepEqual(want, normalized) {
			t.Fatalf("patch %d %v: info not normalized\n got %s\nwant %s", i, key, got, p.Info)
		}
	}
}
