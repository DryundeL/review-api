package sources

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

var (
	numberQuery = regexp.MustCompile(`wdt:(P[0-9]+ "[^"]+")`)
	itemQuery   = regexp.MustCompile(`wd:(Q[0-9]+) `)
)

// answerKey names a request to Wikidata, Wikipedia or Open Library among the saved answers.
func answerKey(r *http.Request, body []byte) string {
	switch {
	case r.URL.Path == "/sparql":
		form, _ := url.ParseQuery(string(body))
		if match := numberQuery.FindStringSubmatch(form.Get("query")); match != nil {
			return match[1]
		}
		if match := itemQuery.FindStringSubmatch(form.Get("query")); match != nil {
			return match[1]
		}
	case r.URL.Path == "/w/api.php" || strings.HasSuffix(r.URL.Path, "/w/api.php"):
		return "article " + r.URL.Query().Get("titles")
	case strings.HasPrefix(r.URL.Path, "/works/"), strings.HasPrefix(r.URL.Path, "/authors/"):
		return r.URL.Path
	}
	return ""
}

func savedAnswers(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	var answers map[string]json.RawMessage
	if err := json.Unmarshal(saved(t, "answers.json"), &answers); err != nil {
		t.Fatal(err)
	}
	return answers
}

// wikimediaServer answers from the saved answers; change edits the facts of an item.
func wikimediaServer(t *testing.T, change func(rows []any) []any) *Sources {
	answers := savedAnswers(t)
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/titles/graphql" {
			_, _ = w.Write(saved(t, "anime_199.json"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/poster/") {
			w.Header().Set("Content-Type", "image/jpeg")
			return
		}
		body, _ := io.ReadAll(r.Body)
		key := answerKey(r, body)
		raw, ok := answers[key]
		if !ok {
			if strings.HasPrefix(key, "P") {
				raw = json.RawMessage(`{"results":{"bindings":[]}}`)
			} else {
				t.Errorf("no saved answer for %q", key)
			}
		}
		if change != nil && strings.HasPrefix(key, "Q") {
			var answer map[string]any
			_ = json.Unmarshal(raw, &answer)
			results := answer["results"].(map[string]any)
			results["bindings"] = change(results["bindings"].([]any))
			raw, _ = json.Marshal(answer)
		}
		_, _ = w.Write(raw)
	})
	return s
}

// without drops the facts of the given kinds.
func without(keys ...string) func([]any) []any {
	return func(rows []any) []any {
		return slices.DeleteFunc(rows, func(row any) bool {
			return slices.Contains(keys, row.(map[string]any)["k"].(map[string]any)["value"].(string))
		})
	}
}

func linkKinds(item domain.MediaObject) string {
	kinds := make([]string, 0, len(item.Info.Links))
	for _, link := range item.Info.Links {
		kinds = append(kinds, link.Kind)
	}
	return strings.Join(kinds, " ")
}

func TestWikidataFilm(t *testing.T) {
	item := accepted(t, wikimediaServer(t, nil), domain.SiteKinopoisk, "535341")
	info := item.Info
	if item.Type != "movie" || item.ExternalSource != "wikidata" || item.ExternalID != "Q595" || item.Title != "1+1" ||
		item.OriginalTitle != "The Intouchables" || !slices.Equal(item.Countries, []string{"FR"}) ||
		info.ReleaseDate != "2011-09-23" || *info.Runtime != 112 || info.ReleaseStatus != "completed" {
		t.Errorf("item %+v %+v", item, info)
	}
	genres := slices.Sorted(slices.Values(item.Genres))
	if !slices.Equal(genres, []string{"biography", "comedy", "drama"}) {
		t.Errorf("genres %v", item.Genres)
	}
	if len(info.Directors) != 2 || len(info.En.Directors) != 2 {
		t.Fatalf("directors %v %v", info.Directors, info.En.Directors)
	}
	for i, ru := range info.Directors {
		if want := map[string]string{"Эрик Толедано": "Éric Toledano", "Оливье Накаш": "Olivier Nakache"}[ru]; info.En.Directors[i] != want {
			t.Errorf("director %q is paired with %q", ru, info.En.Directors[i])
		}
	}
	if linkKinds(item) != "wikipedia imdb tmdb kinopoisk" || !strings.HasSuffix(item.PosterURL, "/poster/medium/tt1675434/img") {
		t.Errorf("links %v, poster %q", info.Links, item.PosterURL)
	}
	if !strings.Contains(info.Description, "французская") || !strings.Contains(info.En.Description, "French") {
		t.Errorf("descriptions %q %q", info.Description, info.En.Description)
	}
}

func TestWikidataKinds(t *testing.T) {
	s := wikimediaServer(t, nil)
	cartoon := accepted(t, s, domain.SiteIMDb, "tt2861424")
	if cartoon.Type != "cartoon_series" || cartoon.Info.ReleaseStatus != "ongoing" || cartoon.Info.EndDate != "" {
		t.Errorf("cartoon %+v", cartoon)
	}
	dorama := accepted(t, s, domain.SiteIMDb, "tt10919420")
	if dorama.Type != "dorama" || dorama.Info.ReleaseStatus != "completed" || dorama.Info.EndDate != "2025-06-27" {
		t.Errorf("dorama %+v", dorama)
	}
	series := accepted(t, s, domain.SiteTMDBTV, "1396")
	if series.Type != "series" || *series.Info.Seasons != 5 || *series.Info.Episodes != 62 || len(series.Info.Directors) != 0 ||
		!slices.Equal(series.Info.En.Creators, []string{"Vince Gilligan"}) {
		t.Errorf("series %+v %+v", series, series.Info)
	}
	if comic := accepted(t, s, domain.SiteWikipediaEN, "Watchmen"); comic.Type != "comic" || comic.ExternalID != "Q128444" || linkKinds(comic) != "wikipedia" {
		t.Errorf("comic %+v", comic)
	}
	anime := accepted(t, s, domain.SiteIMDb, "tt0245429")
	if anime.ExternalSource != "mal_anime" || anime.ExternalID != "199" || anime.Type != "anime_movie" {
		t.Errorf("anime %+v", anime)
	}
}

func TestWikidataBooks(t *testing.T) {
	s := wikimediaServer(t, nil)
	book := accepted(t, s, domain.SiteWikipediaRU, "Мастер и Маргарита")
	if book.Type != "book" || book.ExternalSource != "openlibrary" || book.ExternalID != "OL676009W" || book.Title != "Мастер и Маргарита" ||
		book.OriginalTitle != "The Master and Margarita" || *book.Info.ReleaseYear != 1928 || linkKinds(book) != "openlibrary wikipedia" {
		t.Errorf("book %+v %+v", book, book.Info)
	}
	fox := accepted(t, s, domain.SiteOpenLibraryWork, "OL45804W")
	if fox.Title != "Изумительный мистер Лис" || fox.OriginalTitle != "Fantastic Mr Fox" || !slices.Equal(fox.Info.Authors, []string{"Роальд Даль"}) ||
		!slices.Equal(fox.Info.En.Authors, []string{"Roald Dahl"}) {
		t.Errorf("fox %+v %+v", fox, fox.Info)
	}

	// A book added while a source is silent would stay without its Russian name or authors.
	answers := savedAnswers(t)
	for name, broken := range map[string]string{"wikidata": "/sparql", "wikipedia": "/w/api.php", "authors": "/authors/"} {
		silent := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, broken) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write(answers[answerKey(r, body)])
		})
		if _, err := silent.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteOpenLibraryWork, ID: "OL45804W"}); !errors.Is(err, contract.ErrSourceUnavailable) {
			t.Errorf("silent %s: %v", name, err)
		}
	}
}

func TestWikidataTitleInAnotherLanguage(t *testing.T) {
	original := map[string]any{
		"k": map[string]any{"value": "P1476"}, "v": map[string]any{"value": "Regreso al silencio", "xml:lang": "es"},
	}
	s := wikimediaServer(t, func(rows []any) []any { return append(without("title")(rows), original) })
	if item := accepted(t, s, domain.SiteKinopoisk, "535341"); item.Title != "Regreso al silencio" || item.OriginalTitle != "" {
		t.Errorf("item %q %q", item.Title, item.OriginalTitle)
	}
	nameless := wikimediaServer(t, without("title"))
	if _, err := nameless.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteKinopoisk, ID: "535341"}); reasonOf(err) != contract.ReasonNotFound {
		t.Errorf("without a name: %v", err)
	}
	if !strings.Contains(factsQuery("Q1"), "wdt:P1476 ") {
		t.Error("the original title is not asked for")
	}
}

func TestWikidataWithFewFacts(t *testing.T) {
	s := wikimediaServer(t, func(rows []any) []any {
		return slices.DeleteFunc(without("P577", "P345", "P57", "P161", "genre", "country", "ru")(rows), func(row any) bool {
			value := row.(map[string]any)["v"].(map[string]any)
			return value["xml:lang"] == "ru"
		})
	})
	item := accepted(t, s, domain.SiteKinopoisk, "535341")
	if item.Title != "The Intouchables" || item.OriginalTitle != "" || item.PosterURL != "" || item.Info.ReleaseYear != nil ||
		item.Info.ReleaseStatus != "completed" || item.Info.Description != "" {
		t.Errorf("item %+v %+v", item, item.Info)
	}
}

func TestWikidataRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func([]any) []any
		site   domain.Site
		id     string
		want   string
	}{
		"episode":        {nil, domain.SiteIMDb, "tt2301451", contract.ReasonUnsupportedKind},
		"person":         {nil, domain.SiteWikipediaRU, "Булгаков, Михаил Афанасьевич", contract.ReasonUnsupportedKind},
		"disambiguation": {nil, domain.SiteWikipediaEN, "Mercury", contract.ReasonNotFound},
		"no article":     {nil, domain.SiteWikipediaEN, "No such article at all 42", contract.ReasonNotFound},
		"unknown number": {nil, domain.SiteIMDb, "tt9999999", contract.ReasonNotFound},
		"empty item":     {func([]any) []any { return []any{} }, domain.SiteWikidata, "Q595", contract.ReasonNotFound},
		"anime without a number": {
			without("P4086", "P4087"), domain.SiteIMDb, "tt0245429", contract.ReasonUseShikimori,
		},
		"adult": {func(rows []any) []any {
			return append(rows, map[string]any{"k": map[string]any{"value": "genre"}, "v": map[string]any{"value": "Pornographic film"}})
		}, domain.SiteKinopoisk, "535341", contract.ReasonAdult},
	} {
		_, err := wikimediaServer(t, tc.change).Fetch(context.Background(), domain.SourceLink{Site: tc.site, ID: tc.id})
		if reasonOf(err) != tc.want {
			t.Errorf("%s: %v (%s)", name, err, reasonOf(err))
		}
	}
}

func TestPosterThatDoesNotExist(t *testing.T) {
	for name, handler := range map[string]http.Handler{
		"redirect": http.RedirectHandler("https://example.org/none.png", http.StatusTemporaryRedirect),
		"a page":   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "text/html") }),
	} {
		s := wikimediaServer(t, nil)
		empty := httptest.NewServer(handler)
		s.posters = empty.URL
		if item := accepted(t, s, domain.SiteKinopoisk, "535341"); item.PosterURL != "" {
			t.Errorf("%s: %q", name, item.PosterURL)
		}
		empty.Close()
	}
}

// A book is the same row of the catalog only while Open Library is read, so its silence
// must not add the book under another number.
func TestSilenceOfASourceIsNotAnAnswer(t *testing.T) {
	answers := savedAnswers(t)
	for name, broken := range map[string]func(r *http.Request) bool{
		"wikidata":     func(r *http.Request) bool { return r.URL.Path == "/sparql" },
		"open library": func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/works/") },
	} {
		s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if broken(r) {
				if r.URL.Path != "/sparql" {
					w.WriteHeader(http.StatusBadGateway)
				}
				_, _ = io.WriteString(w, "{}")
				return
			}
			_, _ = w.Write(answers[answerKey(r, body)])
		})
		_, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteWikipediaRU, ID: "Мастер и Маргарита"})
		if !errors.Is(err, contract.ErrSourceUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Two items may carry one number; everybody must get the same one of them.
func TestNumberOfTwoItems(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"results":{"bindings":[
			{"i":{"value":"http://www.wikidata.org/entity/Q1000"}},
			{"i":{"value":"http://www.wikidata.org/entity/Q595"}},
			{"i":{"value":"http://www.wikidata.org/entity/Q700"}}]}}`)
	})
	item, err := s.itemByNumber(context.Background(), domain.SourceLink{Site: domain.SiteIMDb, ID: "tt1675434"})
	if item != "Q595" || err != nil {
		t.Errorf("%q %v", item, err)
	}
}

func TestFilmThatIsNotOutYet(t *testing.T) {
	s := wikimediaServer(t, func(rows []any) []any {
		for _, row := range rows {
			if fact := row.(map[string]any); fact["k"].(map[string]any)["value"] == "P577" {
				fact["v"].(map[string]any)["value"] = "2999-05-17T00:00:00Z"
			}
		}
		return rows
	})
	draft, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteKinopoisk, ID: "535341"})
	if err != nil || draft.Info.ReleaseStatus != "announced" {
		t.Errorf("%+v %v", draft.Info, err)
	}
}

func TestOneRequestToWikimediaAtATime(t *testing.T) {
	s := wikimediaServer(t, nil)
	var running, most atomic.Int32
	s.client.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/sparql" || r.URL.Path == "/w/api.php" {
			most.Store(max(most.Load(), running.Add(1)))
			time.Sleep(2 * time.Millisecond)
			defer running.Add(-1)
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteKinopoisk, ID: "535341"}); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if most.Load() != 1 {
		t.Errorf("%d requests at once", most.Load())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKindOfFacts(t *testing.T) {
	for name, tc := range map[string]struct {
		facts facts
		want  string
	}{
		"manga and its anime":  {facts{values: map[string][]string{"P31": {"Q21198342"}, "P4086": {"1"}, "P4087": {"2"}}}, "manga"},
		"anime of a manga":     {facts{values: map[string][]string{"P31": {"Q63952888"}, "P4086": {"1"}, "P4087": {"2"}}}, "anime"},
		"made together":        {facts{values: map[string][]string{"P31": {"Q5398426"}}, country: []string{"KR", "US"}}, "series"},
		"no country":           {facts{values: map[string][]string{"P31": {"Q5398426"}}}, "series"},
		"animated film":        {facts{values: map[string][]string{"P31": {"Q11424", "Q202866"}}, country: []string{"US"}}, "cartoon_movie"},
		"animated short":       {facts{values: map[string][]string{"P31": {"Q17517379"}}}, "cartoon_movie"},
		"silent film":          {facts{values: map[string][]string{"P31": {"Q226730"}}}, "movie"},
		"documentary":          {facts{values: map[string][]string{"P31": {"Q93204"}}}, "movie"},
		"comic that is a book": {facts{values: map[string][]string{"P31": {"Q7725634", "Q3297186"}}}, "comic"},
	} {
		if got, err := tc.facts.kind(); got != tc.want || err != nil {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestAdultKind(t *testing.T) {
	for _, class := range adultClasses {
		if _, err := (facts{values: map[string][]string{"P31": {"Q11424", class}}}).kind(); reasonOf(err) != contract.ReasonAdult {
			t.Errorf("%s: %v", class, err)
		}
	}
}
