package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

// serve answers like the real sites do, from saved answers.
func serve(t *testing.T, handler http.HandlerFunc) *Sources {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	s := New("https://example.org/app")
	s.shikimori, s.steam, s.openLibrary, s.wikidata, s.posters = server.URL, server.URL, server.URL, server.URL, server.URL
	s.wikipedia = map[string]string{"ru": server.URL, "en": server.URL}
	return s
}

func saved(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// accepted reads a title and passes it through the rules of the catalog.
func accepted(t *testing.T, s *Sources, site domain.Site, id string) domain.MediaObject {
	t.Helper()
	draft, err := s.Fetch(context.Background(), domain.SourceLink{Site: site, ID: id})
	if err != nil {
		t.Fatalf("%s %s: %v %s", site, id, err, reasonOf(err))
	}
	item, err := domain.NewImported(draft)
	if err != nil {
		t.Fatalf("%s %s is refused by the catalog: %v", site, id, err)
	}
	return item
}

func reasonOf(err error) string {
	var field contract.FieldError
	if errors.As(err, &field) {
		return field.Reason
	}
	return ""
}

func shikimoriServer(t *testing.T, change func(title map[string]any)) *Sources {
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/api/v3/titles/graphql" {
			t.Errorf("request %s %v", r.URL.Path, err)
		}
		section := "anime"
		if strings.Contains(body.Query, "titles:mangas(") {
			section = "manga"
		}
		raw, err := os.ReadFile("testdata/" + section + "_" + body.Variables["ids"] + ".json")
		if err != nil {
			raw = saved(t, "anime_none.json")
		} else if change != nil {
			var answer map[string]any
			_ = json.Unmarshal(raw, &answer)
			change(answer["data"].(map[string]any)["titles"].([]any)[0].(map[string]any))
			raw, _ = json.Marshal(answer)
		}
		_, _ = w.Write(raw)
	})
}

func TestShikimoriTitles(t *testing.T) {
	s := shikimoriServer(t, nil)

	item := accepted(t, s, domain.SiteMALAnime, "5114")
	if item.Title != "Стальной алхимик: Братство" || item.OriginalTitle != "Fullmetal Alchemist: Brotherhood" ||
		item.Type != "anime_series" || item.ExternalSource != "mal_anime" || item.ExternalID != "5114" {
		t.Errorf("item %+v", item)
	}
	if !slices.Equal(item.Genres, []string{"action", "adventure", "drama", "fantasy", "war"}) {
		t.Errorf("genres %v", item.Genres)
	}
	info := item.Info
	if info.ReleaseDate != "2009-04-05" || info.EndDate != "2010-07-04" || info.ReleaseStatus != "completed" ||
		*info.Episodes != 64 || *info.EpisodeDuration != 24 || info.AgeRating != "R-17" || info.Source != "manga" ||
		!slices.Equal(info.Studios, []string{"Bones"}) {
		t.Errorf("info %+v", info)
	}
	if strings.Contains(info.Description, "[anime") || strings.Contains(info.Description, "[/") ||
		strings.Contains(info.Description, "[[") || !strings.Contains(info.Description, "«Стальной алхимик» 2003 года") {
		t.Errorf("description %q", info.Description)
	}
	kinds := make([]string, 0, 2)
	for _, link := range info.Links {
		kinds = append(kinds, link.Kind)
	}
	if !slices.Equal(kinds, []string{"shikimori", "mal"}) {
		t.Errorf("links %+v", info.Links)
	}

	film := accepted(t, s, domain.SiteMALAnime, "199")
	if film.Type != "anime_movie" || *film.Info.Runtime != 124 || film.Info.Episodes != nil {
		t.Errorf("film %+v %+v", film, film.Info)
	}
	if slices.Contains(film.Genres, "war") {
		t.Errorf("an award is taken for a war: %v", film.Genres)
	}
	if manhwa := accepted(t, s, domain.SiteMALManga, "121496"); manhwa.Type != "manhwa" || !slices.Equal(manhwa.Countries, []string{"KR"}) || *manhwa.Info.Chapters != 201 {
		t.Errorf("manhwa %+v", manhwa)
	}
	novel := accepted(t, s, domain.SiteMALManga, "9115")
	if novel.Type != "light_novel" || novel.Info.Volumes != nil || len(novel.Countries) != 0 ||
		!slices.Equal(novel.Info.Authors, []string{"Исуна Хасэкура"}) || !slices.Equal(novel.Info.En.Authors, []string{"Isuna Hasekura"}) ||
		!slices.Equal(novel.Info.Illustrators, []string{"Дзю Аякура"}) {
		t.Errorf("novel %+v %+v", novel, novel.Info)
	}
}

func TestShikimoriTitleWithoutTranslations(t *testing.T) {
	bare := accepted(t, shikimoriServer(t, func(title map[string]any) { title["english"] = "" }), domain.SiteMALAnime, "199")
	if bare.OriginalTitle != "Sen to Chihiro no Kamikakushi" {
		t.Errorf("original title %q", bare.OriginalTitle)
	}
	novel := accepted(t, shikimoriServer(t, func(title map[string]any) {
		for _, role := range title["personRoles"].([]any) {
			role.(map[string]any)["person"].(map[string]any)["russian"] = ""
		}
	}), domain.SiteMALManga, "9115")
	if !slices.Equal(novel.Info.Authors, []string{"Isuna Hasekura"}) {
		t.Errorf("authors %v", novel.Info.Authors)
	}
}

func TestShikimoriRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(map[string]any)
		id     string
		want   string
	}{
		"unknown":  {nil, "9999999", contract.ReasonNotFound},
		"censored": {func(a map[string]any) { a["isCensored"] = true }, "199", contract.ReasonAdult},
		"rx":       {func(a map[string]any) { a["rating"] = "rx" }, "199", contract.ReasonAdult},
		"music":    {func(a map[string]any) { a["kind"] = "music" }, "199", contract.ReasonUnsupportedKind},
		"pv":       {func(a map[string]any) { a["kind"] = "pv" }, "199", contract.ReasonUnsupportedKind},
		"cm":       {func(a map[string]any) { a["kind"] = "cm" }, "199", contract.ReasonUnsupportedKind},
	} {
		_, err := shikimoriServer(t, tc.change).Fetch(context.Background(), domain.SourceLink{Site: domain.SiteMALAnime, ID: tc.id})
		if reasonOf(err) != tc.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	s := shikimoriServer(t, func(a map[string]any) { a["kind"] = "doujin" })
	if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteMALManga, ID: "9115"}); reasonOf(err) != contract.ReasonUnsupportedKind {
		t.Errorf("doujin: %v", err)
	}
}

func TestSteamGames(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			IDs     []struct{ AppID json.Number }
			Context struct{ Language string }
		}
		if err := json.Unmarshal([]byte(r.URL.Query().Get("input_json")), &input); err != nil {
			t.Error(err)
		}
		_, _ = w.Write(saved(t, "steam_"+input.IDs[0].AppID.String()+"_"+input.Context.Language+".json"))
	})
	item := accepted(t, s, domain.SiteSteam, "620")
	info := item.Info
	if item.Title != "Portal 2" || item.OriginalTitle != "" || item.Type != "game" || item.ExternalSource != "steam" ||
		info.ReleaseDate != "2011-04-19" || !slices.Equal(info.Developers, []string{"Valve"}) ||
		!slices.Equal(info.Platforms, []string{"pc", "linux"}) || !slices.Equal(info.GameModes, []string{"single_player", "multiplayer", "coop"}) {
		t.Errorf("item %+v %+v", item, info)
	}
	if !strings.HasPrefix(info.Description, "Программа вечного тестирования") || info.En == nil || !strings.HasPrefix(info.En.Description, "The ") {
		t.Errorf("descriptions %q %+v", info.Description, info.En)
	}
	if !strings.HasPrefix(item.PosterURL, "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/620/library_600x900.jpg") {
		t.Errorf("poster %q", item.PosterURL)
	}
	if !slices.Contains(item.Genres, "puzzle") || !slices.Contains(item.Genres, "platformer") {
		t.Errorf("genres %v", item.Genres)
	}
	for id, want := range map[string]string{
		"2778580": contract.ReasonUnsupportedKind, "1126320": contract.ReasonAdult, "999999999": contract.ReasonNotFound,
	} {
		if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteSteam, ID: id}); reasonOf(err) != want {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestSteamGameThatIsNotOutYet(t *testing.T) {
	for name, release := range map[string]string{
		"a date ahead": `{"steam_release_date":32503680000}`, "no date": `{"is_coming_soon":true}`,
	} {
		s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"response":{"store_items":[{"id":7,"success":1,"type":0,"name":"Later",
				"platforms":{"mac":true},"release":`+release+`}]}}`)
		})
		item := accepted(t, s, domain.SiteSteam, "7")
		if item.Info.ReleaseStatus != "announced" || !slices.Equal(item.Info.Platforms, []string{"mac"}) {
			t.Errorf("%s: %+v", name, item.Info)
		}
	}
	empty := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"response":{}}`) })
	if _, err := empty.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteSteam, ID: "7"}); !errors.Is(err, contract.ErrSourceUnavailable) {
		t.Errorf("no items: %v", err)
	}
}

func TestOpenLibraryBooks(t *testing.T) {
	pages := map[string]string{
		"/books/OL7353617M.json": string(saved(t, "ol_OL7353617M.json")),
		"/works/OL45804W.json":   string(saved(t, "ol_OL45804W.json")),
		"/authors/OL34184A.json": string(saved(t, "ol_OL34184A.json")),
		"/works/OL1W.json":       `{"type":{"key":"/type/redirect"},"location":"/works/OL45804W"}`,
		"/works/OL2W.json":       `{"type":{"key":"/type/redirect"},"location":"/works/OL1W"}`,
		"/works/OL3W.json":       `{"type":{"key":"/type/redirect"},"location":"https://evil.example/works/OL45804W"}`,
		"/works/OL4W.json":       `{"type":{"key":"/type/delete"}}`,
		"/works/OL5W.json":       `{"type":{"key":"/type/work"},"title":"Bare","authors":[{"author":{"key":"/authors/OL9A"}}],"covers":[-1]}`,
		"/works/OL6W.json":       `{"type":{"key":"/type/work"},"title":"Odd","authors":[{"author":{"key":"/people/1"}}]}`,
		"/books/OL1M.json":       `{"type":{"key":"/type/edition"},"title":"No work"}`,
		"/books/OL2M.json":       `{"type":{"key":"/type/edition"},"title":"Odd work","works":[{"key":"/works/../OL5W"}]}`,
	}
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		page, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, page)
	})
	for _, link := range []domain.SourceLink{
		{Site: domain.SiteOpenLibraryBook, ID: "OL7353617M"}, {Site: domain.SiteOpenLibraryWork, ID: "OL45804W"},
		{Site: domain.SiteOpenLibraryWork, ID: "OL1W"},
	} {
		item := accepted(t, s, link.Site, link.ID)
		if item.ExternalID != "OL45804W" || item.ExternalSource != "openlibrary" || item.Type != "book" || item.Title != "Fantastic Mr Fox" ||
			!slices.Equal(item.Info.Authors, []string{"Roald Dahl"}) || item.Info.En.Description == "" ||
			!strings.HasPrefix(item.PosterURL, "https://covers.openlibrary.org/b/id/") || strings.Contains(item.PosterURL, "-1-L") {
			t.Errorf("%s: %+v %+v", link.ID, item, item.Info)
		}
	}
	if bare := accepted(t, s, domain.SiteOpenLibraryWork, "OL5W"); bare.PosterURL != "" || len(bare.Info.Authors) != 0 {
		t.Errorf("bare %+v", bare)
	}
	if odd := accepted(t, s, domain.SiteOpenLibraryWork, "OL6W"); len(odd.Info.Authors) != 0 {
		t.Errorf("odd %+v", odd.Info)
	}
	for _, id := range []string{"OL1M", "OL2M"} {
		if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteOpenLibraryBook, ID: id}); reasonOf(err) != contract.ReasonNotFound {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, id := range []string{"OL2W", "OL3W", "OL4W", "OL404W"} {
		if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteOpenLibraryWork, ID: id}); reasonOf(err) != contract.ReasonNotFound {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestGenresOf(t *testing.T) {
	for label, want := range map[string]string{
		"Award Winning": "", "Combat Sports": "sports", "Boys Love": "lgbtq", "Ecchi": "erotic", "Strategy Game": "",
		"drama television series": "drama", "science fiction film": "sci-fi", "war film": "war", "Sci-Fi": "sci-fi",
		"Wargames": "", "romantic comedy": "comedy,romance", "children's film": "family",
	} {
		if got := strings.Join(genresOf([]string{label}), ","); got != want {
			t.Errorf("%s: %q, want %q", label, got, want)
		}
	}
}

func TestBrokenAnswers(t *testing.T) {
	link := domain.SourceLink{Site: domain.SiteMALAnime, ID: "5114"}
	title := saved(t, "anime_5114.json")
	// Both answers are good titles, so only the rule itself can refuse them.
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(title) }))
	defer elsewhere.Close()
	large := append(slices.Clone(title), bytes.Repeat([]byte(" "), maxResponseSize)...)
	for name, handler := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		},
		"error":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"html":      func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html></html>") },
		"half":      func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"data":{"titles":[`) },
		"no data":   func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"errors":[{}]}`) },
		"too large": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(large) },
	} {
		if _, err := serve(t, handler).Fetch(context.Background(), link); !errors.Is(err, contract.ErrSourceUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s := serve(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if _, err := s.Fetch(context.Background(), link); reasonOf(err) != contract.ReasonNotFound {
		t.Errorf("404: %v", err)
	}
}

func TestSilentSource(t *testing.T) {
	release := make(chan struct{})
	s := serve(t, func(http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	s.client.http.Timeout = 50 * time.Millisecond
	if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteMALAnime, ID: "1"}); !errors.Is(err, contract.ErrSourceUnavailable) {
		t.Errorf("silent: %v", err)
	}
}

func TestSourceThatAsksToWait(t *testing.T) {
	requests := 0
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if agent := r.Header.Get("User-Agent"); agent != "review-hub-bot/1.0 (+https://example.org/app)" {
			t.Errorf("agent %q", agent)
		}
		w.Header().Set("Retry-After", "13")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	for range 3 {
		if _, err := s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteMALAnime, ID: "1"}); !errors.Is(err, contract.ErrSourceUnavailable) {
			t.Error(err)
		}
	}
	if requests != 1 {
		t.Errorf("%d requests while the source asked to wait", requests)
	}
	for host := range s.client.pausedUntil {
		s.client.pausedUntil[host] = time.Now().Add(-time.Second)
	}
	_, _ = s.Fetch(context.Background(), domain.SourceLink{Site: domain.SiteMALAnime, ID: "1"})
	if requests != 2 {
		t.Error("the source is not asked again after the pause")
	}
	if agent := newClient(" ").userAgent; agent != "review-hub-bot/1.0" {
		t.Errorf("agent without a site: %q", agent)
	}
}
