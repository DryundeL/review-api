package domain

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"review-api/internal/modules/catalog/contract"
)

// Site is a kind of page a title can be recognised by.
type Site string

const (
	// Shikimori uses the numbers of MyAnimeList.
	SiteMALAnime        Site = "mal_anime"
	SiteMALManga        Site = "mal_manga"
	SiteIMDb            Site = "imdb"
	SiteKinopoisk       Site = "kinopoisk"
	SiteTMDBMovie       Site = "tmdb_movie"
	SiteTMDBTV          Site = "tmdb_tv"
	SiteWikipediaRU     Site = "wikipedia_ru"
	SiteWikipediaEN     Site = "wikipedia_en"
	SiteWikidata        Site = "wikidata"
	SiteOpenLibraryWork Site = "openlibrary"
	SiteOpenLibraryBook Site = "openlibrary_book"
	SiteSteam           Site = "steam"
)

// maxArticleLen is the limit of MediaWiki, in bytes.
const maxArticleLen = 255

// SourceLink is all that is kept of a link a person sent: the address is never opened.
type SourceLink struct {
	Site Site
	ID   string
}

type linkPattern struct {
	site Site
	path *regexp.Regexp
}

func pattern(site Site, path string) linkPattern {
	return linkPattern{site: site, path: regexp.MustCompile(`^` + path + `$`)}
}

var (
	shikimoriPages = []linkPattern{
		pattern(SiteMALAnime, `/animes/[a-z]*([0-9]{1,10})(?:-[^/]*)?(?:/.*)?`),
		pattern(SiteMALManga, `/(?:mangas|ranobe)/[a-z]*([0-9]{1,10})(?:-[^/]*)?(?:/.*)?`),
	}
	malPages = []linkPattern{
		pattern(SiteMALAnime, `/anime/([0-9]{1,10})(?:/.*)?`),
		pattern(SiteMALManga, `/manga/([0-9]{1,10})(?:/.*)?`),
	}
	imdbPages      = []linkPattern{pattern(SiteIMDb, `(?:/[a-z]{2}(?:-[a-z]{2})?)?/title/(tt[0-9]{1,10})(?:/.*)?`)}
	kinopoiskPages = []linkPattern{pattern(SiteKinopoisk, `/(?:film|series)/([0-9]{1,10})(?:/.*)?`)}
	tmdbPages      = []linkPattern{
		pattern(SiteTMDBMovie, `/movie/([0-9]{1,10})(?:-[^/]*)?(?:/.*)?`),
		pattern(SiteTMDBTV, `/tv/([0-9]{1,10})(?:-[^/]*)?(?:/.*)?`),
	}
	openLibraryPages = []linkPattern{
		pattern(SiteOpenLibraryWork, `/works/(OL[0-9]{1,10}W)(?:/.*)?`),
		pattern(SiteOpenLibraryBook, `/books/(OL[0-9]{1,10}M)(?:/.*)?`),
	}
	wikidataPages    = []linkPattern{pattern(SiteWikidata, `/wiki/(Q[0-9]{1,10})`)}
	steamPages       = []linkPattern{pattern(SiteSteam, `/app/([1-9][0-9]{0,9})(?:/.*)?`)}
	wikipediaRUPages = []linkPattern{pattern(SiteWikipediaRU, `/wiki/(.+)`)}
	wikipediaENPages = []linkPattern{pattern(SiteWikipediaEN, `/wiki/(.+)`)}
)

// sourceHosts holds whole host names, so a look-alike or a subdomain never matches.
var sourceHosts = map[string][]linkPattern{
	"shikimori.io": shikimoriPages, "shikimori.one": shikimoriPages, "shikimori.me": shikimoriPages,
	"myanimelist.net": malPages, "www.myanimelist.net": malPages,
	"imdb.com": imdbPages, "www.imdb.com": imdbPages, "m.imdb.com": imdbPages,
	"kinopoisk.ru": kinopoiskPages, "www.kinopoisk.ru": kinopoiskPages, "m.kinopoisk.ru": kinopoiskPages,
	"themoviedb.org": tmdbPages, "www.themoviedb.org": tmdbPages,
	"openlibrary.org": openLibraryPages, "www.openlibrary.org": openLibraryPages,
	"wikidata.org": wikidataPages, "www.wikidata.org": wikidataPages, "m.wikidata.org": wikidataPages,
	"store.steampowered.com": steamPages,
	"ru.wikipedia.org":       wikipediaRUPages, "ru.m.wikipedia.org": wikipediaRUPages,
	"en.wikipedia.org": wikipediaENPages, "en.m.wikipedia.org": wikipediaENPages,
}

// serviceNamespaces are the parts of Wikipedia that hold no articles, in lower case.
var serviceNamespaces = map[string]bool{
	"служебная": true, "special": true, "файл": true, "file": true, "категория": true, "category": true,
	"участник": true, "участница": true, "user": true, "обсуждение": true, "talk": true, "шаблон": true,
	"template": true, "википедия": true, "wikipedia": true, "портал": true, "portal": true, "help": true, "справка": true,
}

// ParseSourceLink recognises a link to a title on a known site.
func ParseSourceLink(raw string) (SourceLink, error) {
	parsed, ok := parsePublicHTTPS(raw)
	if !ok || parsed.Port() != "" {
		return SourceLink{}, contract.RefuseLink(contract.ReasonUnsupportedSite)
	}
	pages, ok := sourceHosts[strings.ToLower(parsed.Host)]
	if !ok {
		return SourceLink{}, contract.RefuseLink(contract.ReasonUnsupportedSite)
	}
	for _, page := range pages {
		match := page.path.FindStringSubmatch(parsed.Path)
		if match == nil {
			continue
		}
		id := match[1]
		if page.site == SiteWikipediaRU || page.site == SiteWikipediaEN {
			if id, ok = articleName(id); !ok {
				break
			}
		}
		return SourceLink{Site: page.site, ID: id}, nil
	}
	return SourceLink{}, contract.RefuseLink(contract.ReasonNotATitle)
}

// articleName turns the path of an article into its name. The characters it refuses are
// not allowed in names; "|" would also join several names in a request.
func articleName(path string) (string, bool) {
	name := strings.TrimSpace(strings.ReplaceAll(path, "_", " "))
	if name == "" || len(name) > maxArticleLen || !utf8.ValidString(name) || strings.ContainsAny(name, "|#<>[]{}") ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}
	if space, _, found := strings.Cut(name, ":"); found && serviceNamespaces[strings.ToLower(strings.TrimSpace(space))] {
		return "", false
	}
	return name, true
}
