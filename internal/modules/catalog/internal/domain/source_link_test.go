package domain

import (
	"errors"
	"strings"
	"testing"

	"review-api/internal/modules/catalog/contract"
)

func TestParseSourceLink(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		site Site
		id   string
	}{
		{"https://shikimori.io/animes/z5114-fullmetal-alchemist-brotherhood", SiteMALAnime, "5114"},
		{"https://shikimori.one/ranobe/9115-ookami-to-koushinryou", SiteMALManga, "9115"},
		{"https://shikimori.me/mangas/y2-berserk?x=1#top", SiteMALManga, "2"},
		{"https://myanimelist.net/manga/121496/Solo_Leveling", SiteMALManga, "121496"},
		{"https://myanimelist.net/anime/5114", SiteMALAnime, "5114"},
		{"https://m.imdb.com/ru/title/tt0133093/?ref_=x", SiteIMDb, "tt0133093"},
		{"https://www.imdb.com/title/tt0133093", SiteIMDb, "tt0133093"},
		{"https://www.kinopoisk.ru/series/464963/", SiteKinopoisk, "464963"},
		{" https://kinopoisk.ru/film/301/ ", SiteKinopoisk, "301"},
		{"https://www.themoviedb.org/movie/603-the-matrix", SiteTMDBMovie, "603"},
		{"https://www.themoviedb.org/tv/1396", SiteTMDBTV, "1396"},
		{"https://ru.m.wikipedia.org/wiki/%D0%91%D1%80%D0%B0%D1%82", SiteWikipediaRU, "Брат"},
		{"https://en.wikipedia.org/wiki/Berserk_(manga)", SiteWikipediaEN, "Berserk (manga)"},
		{"https://ru.wikipedia.org/wiki/Мстители:_Финал", SiteWikipediaRU, "Мстители: Финал"},
		{"https://www.wikidata.org/wiki/Q83495", SiteWikidata, "Q83495"},
		{"https://openlibrary.org/works/OL45804W/Fantastic_Mr_Fox", SiteOpenLibraryWork, "OL45804W"},
		{"https://openlibrary.org/books/OL7353617M", SiteOpenLibraryBook, "OL7353617M"},
		{"https://store.steampowered.com/app/620/Portal_2/", SiteSteam, "620"},
		{"HTTPS://Store.SteamPowered.com/app/620", SiteSteam, "620"},
	} {
		got, err := ParseSourceLink(tc.raw)
		if err != nil || got != (SourceLink{Site: tc.site, ID: tc.id}) {
			t.Errorf("%s: %+v, %v", tc.raw, got, err)
		}
	}
}

func TestParseSourceLinkRefusals(t *testing.T) {
	for reason, links := range map[string][]string{
		contract.ReasonUnsupportedSite: {
			"", "не ссылка", "imdb.com/title/tt0133093",
			"https://example.org/title/tt0133093", "http://www.imdb.com/title/tt0133093",
			"https://www.imdb.com:8443/title/tt0133093", "https://imdb.com.evil.example/title/tt0133093",
			"https://imdb.com@evil.example/title/tt0133093", "https://user:pass@www.imdb.com/title/tt0133093",
			"https://evil.example/imdb.com/title/tt0133093", "https://127.0.0.1/title/tt0133093",
			"https://de.wikipedia.org/wiki/Matrix", "https://evil.imdb.com/title/tt0133093",
			"https://www.imdb.com/title/tt0133093?" + strings.Repeat("a", 2048),
		},
		contract.ReasonNotATitle: {
			"https://www.imdb.com/", "https://www.imdb.com/name/nm0000206/", "https://www.imdb.com/title/tt1%22%7D",
			"https://www.imdb.com/x/title/tt0133093", "https://www.kinopoisk.ru/film/12345678901/",
			"https://www.kinopoisk.ru/film/301x/", "https://www.themoviedb.org/person/1",
			"https://openlibrary.org/authors/OL1A", "https://store.steampowered.com/bundle/232",
			// The same game under another number would be a duplicate.
			"https://store.steampowered.com/app/000620/", "https://store.steampowered.com/app/0",
			"https://ru.wikipedia.org/wiki/", "https://ru.wikipedia.org/wiki/Служебная:Поиск",
			"https://en.wikipedia.org/wiki/special:Search", "https://ru.wikipedia.org/w/index.php?title=Брат",
			"https://ru.wikipedia.org/wiki/" + strings.Repeat("%D0%91", 128), "https://ru.wikipedia.org/wiki/a%0Ab",
			"https://ru.wikipedia.org/wiki/a%7Cb", "https://ru.wikipedia.org/wiki/%FF",
			"https://shikimori.io/animes/kind/tv", "https://www.wikidata.org/wiki/Property:P31",
		},
	} {
		for _, raw := range links {
			_, err := ParseSourceLink(raw)
			var field contract.FieldError
			if !errors.As(err, &field) || field.Field != "url" || field.Reason != reason {
				t.Errorf("%.80s: want %s, got %+v", raw, reason, err)
			}
		}
	}
}
