package domain

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"review-api/migrations"
)

// Filter vocabularies documented in docs/frontend-catalog-details.md. Games keep their own
// list; it includes the codes games already had before migration 00046.
var (
	storyGenres = []string{
		"action", "adventure", "comedy", "drama", "romance", "fantasy", "sci-fi", "horror",
		"thriller", "mystery", "crime", "historical", "war", "western", "family", "music",
		"sports", "biography", "non-fiction", "slice of life", "psychological", "supernatural",
		"superhero", "martial arts", "school", "isekai", "mecha", "erotic", "lgbtq",
	}
	gameGenres = []string{
		"action", "adventure", "rpg", "strategy", "simulation", "shooter", "platformer", "puzzle",
		"racing", "sports", "fighting", "horror", "survival", "roguelike", "visual novel",
		"casual", "mmo", "indie",
	}
)

// TestCatalogEnrichmentSnapshotIsValid guards migration 00047: every patch must pass the
// same validation as an import and already be in normalized form, so the migration writes
// exactly what the API would have accepted. Genres come from the short filter vocabulary.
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
		vocabulary := storyGenres
		if p.Type == "game" {
			vocabulary = gameGenres
		}
		for _, g := range p.Genres {
			if !slices.Contains(vocabulary, g) {
				t.Fatalf("patch %d %v: genre %q is not in the filter vocabulary", i, key, g)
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

// TestCatalogEnglishTextSnapshotIsValid guards migration 00048: every patch belongs to a
// title from the 00047 snapshot and is info.en in the normalized form an import produces.
func TestCatalogEnglishTextSnapshotIsValid(t *testing.T) {
	t.Parallel()
	base, err := migrations.ReadCatalogEnrichment()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[[3]string]struct{}, len(base))
	for _, p := range base {
		known[[3]string{p.Type, p.Source, p.ExternalID}] = struct{}{}
	}
	patches, err := migrations.ReadCatalogEnglishText()
	if err != nil {
		t.Fatal(err)
	}
	if len(patches) == 0 {
		t.Fatal("snapshot is empty")
	}
	seen := make(map[[3]string]struct{}, len(patches))
	for i, p := range patches {
		key := [3]string{p.Type, p.Source, p.ExternalID}
		if _, ok := known[key]; !ok {
			t.Fatalf("patch %d: %v is not in the enrichment snapshot", i, key)
		}
		if _, dup := seen[key]; dup {
			t.Fatalf("patch %d: duplicate %v", i, key)
		}
		seen[key] = struct{}{}

		var text InfoText
		if err := json.Unmarshal(p.En, &text); err != nil {
			t.Fatalf("patch %d %v: %v", i, key, err)
		}
		item, err := NewImported(Draft{Title: "T", Type: p.Type, Info: &Info{ReleaseStatus: "completed", En: &text}})
		if err != nil {
			t.Fatalf("patch %d %v: %v", i, key, err)
		}
		if item.Info.En == nil {
			t.Fatalf("patch %d %v: empty English text", i, key)
		}
		got, err := json.Marshal(item.Info.En)
		if err != nil {
			t.Fatal(err)
		}
		var want, normalized map[string]any
		if err := json.Unmarshal(p.En, &want); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got, &normalized); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(want, normalized) {
			t.Fatalf("patch %d %v: English text not normalized\n got %s\nwant %s", i, key, got, p.En)
		}
	}
}

// TestCatalogMoreTitlesSnapshotIsValid guards migration 00049: every new title passes the
// same validation as an import, is already normalized, uses the filter vocabulary and is not
// a title the 00047 snapshot already covers.
func TestCatalogMoreTitlesSnapshotIsValid(t *testing.T) {
	t.Parallel()
	base, err := migrations.ReadCatalogEnrichment()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[[2]string]struct{}, len(base))
	for _, p := range base {
		known[[2]string{p.Source, p.ExternalID}] = struct{}{}
	}
	titles, err := migrations.ReadCatalogMoreTitles()
	if err != nil {
		t.Fatal(err)
	}
	if len(titles) == 0 {
		t.Fatal("snapshot is empty")
	}
	seen := make(map[[2]string]struct{}, len(titles))
	names := make(map[[2]string]struct{}, len(titles))
	for i, p := range titles {
		key := [2]string{p.Source, p.ExternalID}
		if _, ok := known[key]; ok {
			t.Fatalf("title %d: %v is already in the catalog snapshot", i, key)
		}
		if _, dup := seen[key]; dup {
			t.Fatalf("title %d: duplicate %v", i, key)
		}
		seen[key] = struct{}{}
		name := [2]string{p.Type, strings.ToLower(p.Title)}
		if _, dup := names[name]; dup {
			t.Fatalf("title %d: duplicate title %v", i, name)
		}
		names[name] = struct{}{}

		var info Info
		if err := json.Unmarshal(p.Info, &info); err != nil {
			t.Fatalf("title %d %v: %v", i, key, err)
		}
		item, err := NewImported(Draft{
			Title: p.Title, OriginalTitle: p.OriginalTitle, Type: p.Type, Genres: p.Genres, Countries: p.Countries,
			PosterURL: p.PosterURL, ExternalSource: p.Source, ExternalID: p.ExternalID, Info: &info,
		})
		if err != nil {
			t.Fatalf("title %d %v: %v", i, key, err)
		}
		if item.Title != p.Title || item.OriginalTitle != p.OriginalTitle || item.PosterURL != p.PosterURL ||
			item.ExternalSource != p.Source || item.ExternalID != p.ExternalID {
			t.Fatalf("title %d %v: fields not normalized: %+v", i, key, item)
		}
		vocabulary := storyGenres
		if p.Type == "game" {
			vocabulary = gameGenres
		}
		for _, g := range p.Genres {
			if !slices.Contains(vocabulary, g) {
				t.Fatalf("title %d %v: genre %q is not in the filter vocabulary", i, key, g)
			}
		}
		if !reflect.DeepEqual(item.Genres, p.Genres) || !reflect.DeepEqual(item.Countries, p.Countries) {
			t.Fatalf("title %d %v: lists not normalized: %v %v", i, key, item.Genres, item.Countries)
		}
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
		if !reflect.DeepEqual(want, normalized) {
			t.Fatalf("title %d %v: info not normalized\n got %s\nwant %s", i, key, got, p.Info)
		}
	}
}
