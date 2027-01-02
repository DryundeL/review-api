package domain

import (
	"errors"
	"strings"
	"testing"

	"review-api/internal/modules/catalog/contract"
)

func importInfo(t *testing.T, typ string, info Info) (MediaObject, error) {
	t.Helper()
	if info.ReleaseStatus == "" {
		info.ReleaseStatus = "completed"
	}
	return NewImported(Draft{Title: "T", Type: typ, Info: &info})
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var fe contract.FieldError
	if !errors.As(err, &fe) || fe.Field != field {
		t.Fatalf("err = %v, want field %q", err, field)
	}
}

func TestDetailsPerKind(t *testing.T) {
	t.Parallel()
	item, err := importInfo(t, "game", Info{
		Description: " Line one\r\nline two\x00 ",
		Developers:  []string{" FromSoftware ", "fromsoftware"},
		Publishers:  []string{"Bandai Namco"},
		Platforms:   []string{"pc", "ps5", "pc"},
		GameModes:   []string{"single_player"},
		EarlyAccess: true,
		AgeRating:   "PEGI 16",
		Links: []Link{
			{Kind: "steam", URL: "https://store.steampowered.com/app/1245620/"},
			{Kind: "official", URL: "https://en.bandainamcoent.eu/elden-ring"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	info := item.Info
	if info.Description != "Line one\nline two" {
		t.Fatalf("description = %q", info.Description)
	}
	if len(info.Developers) != 1 || info.Developers[0] != "FromSoftware" {
		t.Fatalf("developers = %v", info.Developers)
	}
	if len(info.Platforms) != 2 || !info.EarlyAccess || len(info.Links) != 2 {
		t.Fatalf("info = %+v", info)
	}

	book, err := importInfo(t, "book", Info{ISBN13: "978-0-306-40615-7", Pages: intPtr(320), Language: "RU", SeriesNumber: intPtr(2)})
	if err != nil {
		t.Fatal(err)
	}
	if book.Info.ISBN13 != "9780306406157" || book.Info.Language != "ru" {
		t.Fatalf("book = %+v", book.Info)
	}

	anime, err := importInfo(t, "anime_series", Info{Seasons: intPtr(2), Episodes: intPtr(24), EpisodeDuration: intPtr(24), Source: "manga", Studios: []string{"MAPPA"}})
	if err != nil || *anime.Info.Episodes != 24 || anime.Info.Source != "manga" {
		t.Fatalf("anime = %+v err = %v", anime.Info, err)
	}
	manga, err := importInfo(t, "manhwa", Info{Volumes: intPtr(10), Format: "webtoon", Demographic: "seinen", Links: []Link{{Kind: "webtoon", URL: "https://www.webtoons.com/en/x"}}})
	if err != nil || manga.Info.Format != "webtoon" {
		t.Fatalf("manhwa = %+v err = %v", manga.Info, err)
	}
}

func TestDetailsRejectedForOtherKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		typ   string
		info  Info
		field string
	}{
		{"movie", Info{Platforms: []string{"pc"}}, "platforms"},
		{"movie", Info{EarlyAccess: true}, "earlyAccess"},
		{"movie", Info{Seasons: intPtr(1)}, "seasons"},
		{"movie", Info{EndDate: "2020-01-01"}, "endDate"},
		{"game", Info{Runtime: intPtr(90)}, "runtime"},
		{"game", Info{Authors: []string{"A"}}, "authors"},
		{"manga", Info{ISBN13: "9780306406157"}, "isbn13"},
		{"book", Info{Format: "webtoon"}, "format"},
		{"series", Info{Volumes: intPtr(3)}, "volumes"},
		{"comic", Info{Cast: []string{"A"}}, "cast"},
	}
	for _, tc := range cases {
		t.Run(tc.typ+"/"+tc.field, func(t *testing.T) {
			t.Parallel()
			_, err := importInfo(t, tc.typ, tc.info)
			wantField(t, err, tc.field)
		})
	}
}

func TestDetailsRejectInvalidValues(t *testing.T) {
	t.Parallel()
	many := make([]string, maxNames+1)
	for i := range many {
		many[i] = strings.Repeat("a", i+1)
	}
	cases := []struct {
		name  string
		typ   string
		info  Info
		field string
	}{
		{"isbn checksum", "book", Info{ISBN13: "9780306406158"}, "isbn13"},
		{"isbn prefix", "book", Info{ISBN13: "1234567890128"}, "isbn13"},
		{"isbn letters", "book", Info{ISBN13: "978030640615X"}, "isbn13"},
		{"language", "book", Info{Language: "rus"}, "language"},
		{"zero pages", "book", Info{Pages: intPtr(0)}, "pages"},
		{"negative episodes", "series", Info{Episodes: intPtr(-1)}, "episodes"},
		{"huge runtime", "movie", Info{Runtime: intPtr(maxMinutes + 1)}, "runtime"},
		{"platform", "game", Info{Platforms: []string{"dreamcast"}}, "platforms"},
		{"game mode", "game", Info{GameModes: []string{"battle royale"}}, "gameModes"},
		{"source", "movie", Info{Source: "podcast"}, "source"},
		{"demographic", "manga", Info{Demographic: "adult"}, "demographic"},
		{"too many names", "movie", Info{Directors: many}, "directors"},
		{"empty name", "movie", Info{Cast: []string{"A", " "}}, "cast"},
		{"long name", "movie", Info{Writers: []string{strings.Repeat("я", maxNameLen+1)}}, "writers"},
		{"long description", "movie", Info{Description: strings.Repeat("я", maxDescriptionLen+1)}, "description"},
		{"age rating", "movie", Info{AgeRating: "<script>"}, "ageRating"},
		{"bad date", "movie", Info{ReleaseDate: "2020-13-01"}, "releaseDate"},
		{"old date", "movie", Info{ReleaseDate: "1700-01-01"}, "releaseDate"},
		{"year mismatch", "movie", Info{ReleaseDate: "2020-05-01", ReleaseYear: intPtr(2019)}, "releaseYear"},
		{"end before start", "series", Info{ReleaseDate: "2020-05-01", EndDate: "2019-01-01"}, "endDate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := importInfo(t, tc.typ, tc.info)
			wantField(t, err, tc.field)
		})
	}
}

func TestReleaseDateSetsYear(t *testing.T) {
	t.Parallel()
	item, err := importInfo(t, "movie", Info{ReleaseDate: "1999-03-31"})
	if err != nil {
		t.Fatal(err)
	}
	if item.Info.ReleaseYear == nil || *item.Info.ReleaseYear != 1999 {
		t.Fatalf("year = %v", item.Info.ReleaseYear)
	}
}

func TestLinks(t *testing.T) {
	t.Parallel()
	ok := []struct {
		typ  string
		link Link
	}{
		{"game", Link{Kind: "steam", URL: "https://store.steampowered.com/app/1"}},
		{"game", Link{Kind: "gog", URL: "https://www.gog.com/game/x"}},
		{"game", Link{Kind: "itch", URL: "https://studio.itch.io/game"}},
		{"game", Link{Kind: "trailer", URL: "https://youtu.be/abc"}},
		{"movie", Link{Kind: "imdb", URL: "https://www.imdb.com/title/tt0133093/"}},
		{"manga", Link{Kind: "mal", URL: "https://myanimelist.net/manga/2"}},
		{"book", Link{Kind: "wikipedia", URL: "https://ru.wikipedia.org/wiki/X"}},
		{"book", Link{Kind: "official", URL: "https://author.example/"}},
		{"movie", Link{Kind: "ivi", URL: "https://www.ivi.ru/watch/105730"}},
		{"cartoon_series", Link{Kind: "ivi", URL: "https://www.ivi.tv/watch/masha_i_medved"}},
		{"movie", Link{Kind: "okko", URL: "https://okko.tv/movie/x"}},
		{"series", Link{Kind: "kion", URL: "https://kion.ru/video/serial/1"}},
		{"series", Link{Kind: "wink", URL: "https://wink.ru/series/x"}},
		{"series", Link{Kind: "premier", URL: "https://premier.one/show/x"}},
		{"series", Link{Kind: "start", URL: "https://start.ru/watch/x"}},
		{"cartoon_series", Link{Kind: "smotrim", URL: "https://smotrim.ru/brand/70953"}},
		{"movie", Link{Kind: "mosfilm", URL: "https://cinema.mosfilm.ru/films/35142/"}},
		{"movie", Link{Kind: "justwatch", URL: "https://www.justwatch.com/us/movie/spirited-away"}},
		{"series", Link{Kind: "prime_video", URL: "https://www.primevideo.com/detail/x"}},
		{"cartoon_movie", Link{Kind: "disney_plus", URL: "https://www.disneyplus.com/movies/x"}},
		{"series", Link{Kind: "hbo_max", URL: "https://play.hbomax.com/show/x"}},
		{"series", Link{Kind: "hbo_max", URL: "https://www.max.com/shows/x"}},
		{"series", Link{Kind: "apple_tv", URL: "https://tv.apple.com/us/show/severance/x"}},
		{"series", Link{Kind: "paramount_plus", URL: "https://www.paramountplus.com/shows/x/"}},
		{"series", Link{Kind: "peacock", URL: "https://www.peacocktv.com/watch-online/tv/x"}},
		{"movie", Link{Kind: "mubi", URL: "https://mubi.com/en/films/first-cow"}},
		{"anime_movie", Link{Kind: "tubi", URL: "https://tubitv.com/movies/1/x"}},
		{"dorama", Link{Kind: "viki", URL: "https://www.viki.com/tv/x"}},
	}
	for _, tc := range ok {
		if _, err := importInfo(t, tc.typ, Info{Links: []Link{tc.link}}); err != nil {
			t.Errorf("%s %+v: %v", tc.typ, tc.link, err)
		}
	}

	bad := []struct {
		name string
		typ  string
		link Link
	}{
		{"unknown kind", "game", Link{Kind: "torrent", URL: "https://example.com/"}},
		{"kind not for type", "movie", Link{Kind: "steam", URL: "https://store.steampowered.com/app/1"}},
		{"foreign host", "game", Link{Kind: "steam", URL: "https://steam-community.example/app/1"}},
		{"suffix without dot", "game", Link{Kind: "steam", URL: "https://evilstore.steampowered.com.attacker.io/"}},
		{"lookalike host", "game", Link{Kind: "gog", URL: "https://notgog.com/"}},
		{"explicit port", "game", Link{Kind: "steam", URL: "https://store.steampowered.com:8443/app/1"}},
		{"http", "game", Link{Kind: "steam", URL: "http://store.steampowered.com/app/1"}},
		{"javascript", "book", Link{Kind: "official", URL: "javascript:alert(1)"}},
		{"credentials", "book", Link{Kind: "official", URL: "https://user:pass@author.example/"}},
		{"private ip", "book", Link{Kind: "official", URL: "https://10.0.0.1/"}},
		{"localhost", "book", Link{Kind: "official", URL: "https://localhost/"}},
		{"empty", "book", Link{Kind: "official", URL: ""}},
		{"cinema for a book", "book", Link{Kind: "ivi", URL: "https://www.ivi.ru/watch/1"}},
		{"cinema for a game", "game", Link{Kind: "okko", URL: "https://okko.tv/movie/x"}},
		{"cinema on another cinema's host", "movie", Link{Kind: "ivi", URL: "https://okko.tv/movie/x"}},
		{"cinema lookalike", "movie", Link{Kind: "start", URL: "https://kickstart.ru/watch/x"}},
		{"streaming service for a book", "book", Link{Kind: "prime_video", URL: "https://www.primevideo.com/detail/x"}},
		{"streaming service for a game", "game", Link{Kind: "justwatch", URL: "https://www.justwatch.com/us/movie/x"}},
		{"apple page outside apple tv", "movie", Link{Kind: "apple_tv", URL: "https://apps.apple.com/app/x"}},
		{"max lookalike", "series", Link{Kind: "hbo_max", URL: "https://imax.com/movies/x"}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := importInfo(t, tc.typ, Info{Links: []Link{tc.link}})
			wantField(t, err, "links")
		})
	}

	dup := []Link{{Kind: "steam", URL: "https://store.steampowered.com/app/1"}, {Kind: "steam", URL: "https://store.steampowered.com/app/2"}}
	_, err := importInfo(t, "game", Info{Links: dup})
	wantField(t, err, "links")

	tooMany := make([]Link, maxLinks+1)
	_, err = importInfo(t, "game", Info{Links: tooMany})
	wantField(t, err, "links")
}

func TestGenresAndCountries(t *testing.T) {
	t.Parallel()
	item, err := NewImported(Draft{
		Title: "T", Type: "dorama", ReleaseStatus: "ongoing",
		Genre:     "Drama",
		Genres:    []string{"drama", " Romance "},
		Countries: []string{"kr", "KR", " jp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(item.Genres, ",") != "Drama,Romance" || strings.Join(item.Countries, ",") != "KR,JP" {
		t.Fatalf("genres = %v countries = %v", item.Genres, item.Countries)
	}

	_, err = NewImported(Draft{Title: "T", Type: "movie", ReleaseStatus: "completed", Countries: []string{"RUS"}})
	wantField(t, err, "countries")
	_, err = NewImported(Draft{Title: "T", Type: "movie", ReleaseStatus: "completed", Genres: make([]string, maxGenres+1)})
	wantField(t, err, "genres")
	_, err = NewImported(Draft{Title: "T", Type: "movie", ReleaseStatus: "completed", Genres: []string{""}})
	wantField(t, err, "genres")
}

func TestParseInfoDoesNotAlias(t *testing.T) {
	t.Parallel()
	in := Info{ReleaseStatus: "completed", Cast: []string{"A"}, Runtime: intPtr(90)}
	item, err := NewImported(Draft{Title: "T", Type: "movie", Info: &in})
	if err != nil {
		t.Fatal(err)
	}
	in.Cast[0] = "B"
	*in.Runtime = 1
	if item.Info.Cast[0] != "A" || *item.Info.Runtime != 90 {
		t.Fatalf("info aliases input: %+v", item.Info)
	}
}

func TestEveryTypeHasKind(t *testing.T) {
	t.Parallel()
	for _, code := range contract.Types() {
		if _, ok := typeKinds[code]; !ok {
			t.Errorf("type %q has no kind", code)
		}
	}
	if len(typeKinds) != len(contract.Types()) {
		t.Errorf("typeKinds has %d entries, contract has %d types", len(typeKinds), len(contract.Types()))
	}
}

func TestEnglishText(t *testing.T) {
	t.Parallel()
	item, err := importInfo(t, "movie", Info{
		Description: "Описание",
		Directors:   []string{"Хаяо Миядзаки"},
		Studios:     []string{"Studio Ghibli"},
		En:          &InfoText{Description: " Description\r\n", Directors: []string{" Hayao Miyazaki ", "hayao miyazaki"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	en := item.Info.English()
	if en.En != nil || en.Description != "Description" || len(en.Directors) != 1 || en.Directors[0] != "Hayao Miyazaki" {
		t.Fatalf("english = %+v", en)
	}
	if len(en.Studios) != 1 || en.Studios[0] != "Studio Ghibli" {
		t.Fatalf("studios without an English version must keep the base value: %v", en.Studios)
	}
	ru := item.Info.WithoutText()
	if ru.En != nil || ru.Description != "Описание" || ru.Directors[0] != "Хаяо Миядзаки" {
		t.Fatalf("base = %+v", ru)
	}
	if item.Info.En == nil {
		t.Fatal("localizing must not change the stored info")
	}

	empty, err := importInfo(t, "movie", Info{En: &InfoText{Description: "  "}})
	if err != nil || empty.Info.En != nil {
		t.Fatalf("empty English text must be dropped: %+v %v", empty.Info.En, err)
	}

	_, err = importInfo(t, "movie", Info{En: &InfoText{Authors: []string{"A"}}})
	wantField(t, err, "en.authors")
	_, err = importInfo(t, "book", Info{En: &InfoText{Description: strings.Repeat("a", maxDescriptionLen+1)}})
	wantField(t, err, "en.description")
}
