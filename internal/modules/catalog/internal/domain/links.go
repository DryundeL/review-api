package domain

import (
	"net"
	"net/url"
	"strings"

	"review-api/internal/modules/catalog/contract"
)

const (
	maxURLLen = 2048
	maxLinks  = 20
)

// Link points at an external page of a title: a store, a database or the official site.
type Link struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// linkRule says which types may carry a link kind and which hosts it may point at.
// A kind without domains accepts any public https host.
type linkRule struct {
	kinds   kind
	domains []string
}

var linkRules = map[string]linkRule{
	"official":  {kinds: kindAll},
	"wikipedia": {kinds: kindAll, domains: []string{"wikipedia.org"}},
	"trailer":   {kinds: kindEpisodic | kindFilm | kindGame, domains: []string{"youtube.com", "youtu.be", "vimeo.com"}},

	"mal":       {kinds: kindPrint | kindNovel | kindEpisodic | kindFilm, domains: []string{"myanimelist.net"}},
	"anilist":   {kinds: kindPrint | kindNovel | kindEpisodic | kindFilm, domains: []string{"anilist.co"}},
	"shikimori": {kinds: kindPrint | kindNovel | kindEpisodic | kindFilm, domains: []string{"shikimori.one", "shikimori.io", "shikimori.me"}},

	"mangaupdates": {kinds: kindPrint, domains: []string{"mangaupdates.com"}},
	"webtoon":      {kinds: kindPrint, domains: []string{"webtoons.com"}},
	"mangaplus":    {kinds: kindPrint, domains: []string{"mangaplus.shueisha.co.jp"}},
	"kakao":        {kinds: kindPrint | kindNovel, domains: []string{"kakao.com"}},
	"novelupdates": {kinds: kindNovel, domains: []string{"novelupdates.com"}},

	"goodreads":   {kinds: kindBook | kindNovel | kindPrint, domains: []string{"goodreads.com"}},
	"openlibrary": {kinds: kindBook, domains: []string{"openlibrary.org"}},
	"litres":      {kinds: kindBook | kindNovel, domains: []string{"litres.ru"}},

	"imdb":        {kinds: kindEpisodic | kindFilm, domains: []string{"imdb.com"}},
	"tmdb":        {kinds: kindEpisodic | kindFilm, domains: []string{"themoviedb.org"}},
	"kinopoisk":   {kinds: kindEpisodic | kindFilm, domains: []string{"kinopoisk.ru"}},
	"mydramalist": {kinds: kindEpisodic | kindFilm, domains: []string{"mydramalist.com"}},
	"netflix":     {kinds: kindEpisodic | kindFilm, domains: []string{"netflix.com"}},
	"crunchyroll": {kinds: kindEpisodic | kindFilm, domains: []string{"crunchyroll.com"}},

	"ivi":     {kinds: kindEpisodic | kindFilm, domains: []string{"ivi.ru", "ivi.tv"}},
	"okko":    {kinds: kindEpisodic | kindFilm, domains: []string{"okko.tv"}},
	"kion":    {kinds: kindEpisodic | kindFilm, domains: []string{"kion.ru"}},
	"wink":    {kinds: kindEpisodic | kindFilm, domains: []string{"wink.ru"}},
	"premier": {kinds: kindEpisodic | kindFilm, domains: []string{"premier.one"}},
	"start":   {kinds: kindEpisodic | kindFilm, domains: []string{"start.ru"}},
	"smotrim": {kinds: kindEpisodic | kindFilm, domains: []string{"smotrim.ru"}},
	"mosfilm": {kinds: kindEpisodic | kindFilm, domains: []string{"mosfilm.ru"}},

	"justwatch":      {kinds: kindEpisodic | kindFilm, domains: []string{"justwatch.com"}},
	"prime_video":    {kinds: kindEpisodic | kindFilm, domains: []string{"primevideo.com"}},
	"disney_plus":    {kinds: kindEpisodic | kindFilm, domains: []string{"disneyplus.com"}},
	"hbo_max":        {kinds: kindEpisodic | kindFilm, domains: []string{"hbomax.com", "max.com"}},
	"apple_tv":       {kinds: kindEpisodic | kindFilm, domains: []string{"tv.apple.com"}},
	"paramount_plus": {kinds: kindEpisodic | kindFilm, domains: []string{"paramountplus.com"}},
	"peacock":        {kinds: kindEpisodic | kindFilm, domains: []string{"peacocktv.com"}},
	"mubi":           {kinds: kindEpisodic | kindFilm, domains: []string{"mubi.com"}},
	"tubi":           {kinds: kindEpisodic | kindFilm, domains: []string{"tubitv.com"}},
	"viki":           {kinds: kindEpisodic | kindFilm, domains: []string{"viki.com"}},

	"steam":         {kinds: kindGame, domains: []string{"store.steampowered.com"}},
	"gog":           {kinds: kindGame, domains: []string{"gog.com"}},
	"epic":          {kinds: kindGame, domains: []string{"store.epicgames.com"}},
	"playstation":   {kinds: kindGame, domains: []string{"store.playstation.com"}},
	"xbox":          {kinds: kindGame, domains: []string{"xbox.com", "microsoft.com"}},
	"nintendo":      {kinds: kindGame, domains: []string{"nintendo.com", "nintendo.co.jp", "nintendo.co.uk"}},
	"app_store":     {kinds: kindGame, domains: []string{"apps.apple.com"}},
	"google_play":   {kinds: kindGame, domains: []string{"play.google.com"}},
	"itch":          {kinds: kindGame, domains: []string{"itch.io"}},
	"howlongtobeat": {kinds: kindGame, domains: []string{"howlongtobeat.com"}},
}

// parseLinks validates links for a type: known kind allowed for it, one link per kind,
// and a public https URL on the kind's own domain so a store link cannot point elsewhere.
func parseLinks(k kind, links []Link) ([]Link, error) {
	if len(links) == 0 {
		return nil, nil
	}
	if len(links) > maxLinks {
		return nil, contract.FieldError{Field: "links"}
	}
	out := make([]Link, 0, len(links))
	seen := make(map[string]struct{}, len(links))
	for _, link := range links {
		code := strings.TrimSpace(link.Kind)
		rule, ok := linkRules[code]
		if !ok || rule.kinds&k == 0 {
			return nil, contract.FieldError{Field: "links"}
		}
		if _, dup := seen[code]; dup {
			return nil, contract.FieldError{Field: "links"}
		}
		seen[code] = struct{}{}
		parsed, ok := parsePublicHTTPS(link.URL)
		if !ok || parsed.Port() != "" || (len(rule.domains) > 0 && !hostIn(parsed.Hostname(), rule.domains)) {
			return nil, contract.FieldError{Field: "links"}
		}
		out = append(out, Link{Kind: code, URL: parsed.String()})
	}
	return out, nil
}

// parsePublicHTTPS accepts an absolute https URL without credentials that does not point
// at a local or private address.
func parsePublicHTTPS(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLLen {
		return nil, false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, false
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return nil, false
	case strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal"):
		return nil, false
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return nil, false
	}
	return parsed, true
}

// hostIn reports whether host is one of the domains or a subdomain of one; the label
// boundary is checked, so evilsteampowered.com does not match steampowered.com.
func hostIn(host string, domains []string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
