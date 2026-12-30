package drafts

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"review-api/internal/modules/catalog/internal/domain"
)

func TestDraftSurvivesStorage(t *testing.T) {
	year := 2011
	draft := domain.Draft{
		Title: "1+1", OriginalTitle: "The Intouchables", Type: "movie", Genres: []string{"drama"}, Countries: []string{"FR"},
		PosterURL: "https://example.org/a.jpg", ExternalSource: "wikidata", ExternalID: "Q595",
		Info: &domain.Info{
			ReleaseStatus: "completed", ReleaseYear: &year, Description: "Фильм", Links: []domain.Link{{Kind: "imdb", URL: "https://www.imdb.com/title/tt1675434/"}},
			En: &domain.InfoText{Description: "A film", Directors: []string{"Olivier Nakache"}},
		},
	}
	raw, err := json.Marshal(draft)
	if err != nil {
		t.Fatal(err)
	}
	var back domain.Draft
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back, draft) {
		t.Errorf("%v\n%+v\n%+v", err, back.Info, draft.Info)
	}
}

func TestNoRedis(t *testing.T) {
	r, link := New(nil), domain.SourceLink{Site: domain.SiteSteam, ID: "620"}
	r.Put(context.Background(), link, domain.Draft{})
	if _, ok := r.Get(context.Background(), link); ok {
		t.Error("a draft without a storage")
	}
	if a, b := key(link), key(domain.SourceLink{Site: domain.SiteWikipediaRU, ID: "Брат\r\nDEL x"}); a == b || len(b) != len("catalog:draft:wikipedia_ru:")+64 {
		t.Errorf("keys %q %q", a, b)
	}
}
