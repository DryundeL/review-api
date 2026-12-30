package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFitMakesASourceDraftAcceptable(t *testing.T) {
	n := func(v int) *int { return &v }
	long := strings.Repeat("слово ", 2000)
	draft := Draft{
		Title: strings.Repeat("имя ", 100), OriginalTitle: strings.Repeat("x", 201), Type: "series",
		Genres: []string{"drama", "Drama", "", "action", "a", "b", "c", "d", "e", "f", "g", "h", "i"}, Countries: []string{"JP", "Q17", "jp"},
		PosterURL: "http://example.org/a.jpg", ExternalSource: "wikidata", ExternalID: "Q1",
		Info: &Info{
			ReleaseStatus: "completed", ReleaseDate: "2020-05-01", ReleaseYear: n(1999), EndDate: "2019-01-01",
			Description: long, Directors: []string{"A\nB", strings.Repeat("y", 201), "AB"}, Seasons: n(0), Episodes: n(1 << 30),
			En: &InfoText{Description: long},
		},
	}
	item, err := NewImported(draft.Fit())
	if err != nil {
		t.Fatal(err)
	}
	if len(item.Genres) != 10 || len(item.Countries) != 1 || item.PosterURL != "" || item.OriginalTitle != "" {
		t.Errorf("item %+v", item)
	}
	info := item.Info
	if *info.ReleaseYear != 2020 || info.EndDate != "" || info.Seasons != nil || info.Episodes != nil || len(info.Directors) != 1 {
		t.Errorf("info %+v", info)
	}
	if utf8.RuneCountInString(info.Description) > 5000 || !strings.HasSuffix(info.Description, "слово…") || !strings.HasSuffix(info.En.Description, "слово…") {
		t.Errorf("description %d", utf8.RuneCountInString(info.Description))
	}
	if draft.Info.EndDate == "" || *draft.Info.ReleaseYear != 1999 {
		t.Error("the given draft was changed")
	}
}

func TestFitTitles(t *testing.T) {
	for _, tc := range [][4]string{
		{"Брат", "Brother", "Брат", "Brother"},
		{"", "Brother", "Brother", ""},
		{"Portal 2", "portal 2", "Portal 2", ""},
	} {
		got := Draft{Title: tc[0], OriginalTitle: tc[1]}.Fit()
		if got.Title != tc[2] || got.OriginalTitle != tc[3] {
			t.Errorf("%v: %q %q", tc, got.Title, got.OriginalTitle)
		}
	}
}
