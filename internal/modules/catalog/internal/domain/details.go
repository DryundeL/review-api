package domain

import (
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"review-api/internal/modules/catalog/contract"
	reviewscontract "review-api/internal/modules/reviews/contract"
)

// kind groups types that share the same set of details.
type kind uint8

const (
	kindPrint    kind = 1 << iota // manga, manhwa, manhua, comic
	kindNovel                     // light_novel
	kindBook                      // book
	kindEpisodic                  // series, dorama, anime_series, cartoon_series
	kindFilm                      // movie, anime_movie, cartoon_movie
	kindGame                      // game

	kindAll    = kindPrint | kindNovel | kindBook | kindEpisodic | kindFilm | kindGame
	kindScreen = kindEpisodic | kindFilm
)

var typeKinds = map[string]kind{
	"manga": kindPrint, "manhwa": kindPrint, "manhua": kindPrint, "comic": kindPrint,
	"light_novel": kindNovel,
	"book":        kindBook,
	"series":      kindEpisodic, "dorama": kindEpisodic, "anime_series": kindEpisodic, "cartoon_series": kindEpisodic,
	"movie": kindFilm, "anime_movie": kindFilm, "cartoon_movie": kindFilm,
	"game": kindGame,
}

const (
	maxDescriptionLen = 5000
	maxNameLen        = 200
	maxNames          = 20
	maxCast           = 50
	maxGenres         = 10
	maxCountries      = 10
	maxCount          = 100000
	maxSeasons        = 1000
	maxMinutes        = 10000
	maxSeriesNumber   = 10000
)

var (
	countryCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode = regexp.MustCompile(`^[a-z]{2}$`)
	ageRating    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+ .-]{0,19}$`)

	demographics = []string{"shonen", "shojo", "seinen", "josei", "kodomo"}
	printFormats = []string{"pages", "webtoon"}
	sources      = []string{"original", "manga", "manhwa", "manhua", "light_novel", "novel", "book", "comic", "game", "other"}
	platforms    = []string{
		"pc", "mac", "linux", "ps5", "ps4", "ps3", "ps_vita", "xbox_series", "xbox_one", "xbox_360",
		"switch", "switch_2", "ios", "android", "web", "vr",
	}
	gameModes = []string{"single_player", "multiplayer", "coop"}
)

// Info is the metadata stored in the info column. Common fields apply to every type;
// the rest belong to the kinds named next to them and are rejected for other types.
type Info struct {
	ReleaseStatus string `json:"releaseStatus"`
	ReleaseYear   *int   `json:"releaseYear,omitempty"`
	// Genre is the legacy single genre: accepted on import and returned as the first of
	// genres, never stored in info.
	Genre             string   `json:"genre,omitempty"`
	ReleaseDate       string   `json:"releaseDate,omitempty"`
	EndDate           string   `json:"endDate,omitempty"` // print, novel, episodic
	Description       string   `json:"description,omitempty"`
	AlternativeTitles []string `json:"alternativeTitles,omitempty"`
	AgeRating         string   `json:"ageRating,omitempty"`
	Links             []Link   `json:"links,omitempty"`

	Authors      []string `json:"authors,omitempty"`      // print, novel, book
	Artists      []string `json:"artists,omitempty"`      // print
	Illustrators []string `json:"illustrators,omitempty"` // novel, book
	Translators  []string `json:"translators,omitempty"`  // print, novel, book
	Publishers   []string `json:"publishers,omitempty"`   // print, novel, book, game
	Volumes      *int     `json:"volumes,omitempty"`      // print, novel
	Chapters     *int     `json:"chapters,omitempty"`     // print, novel
	Demographic  string   `json:"demographic,omitempty"`  // print, novel
	Format       string   `json:"format,omitempty"`       // print
	ISBN13       string   `json:"isbn13,omitempty"`       // book
	Pages        *int     `json:"pages,omitempty"`        // book
	Language     string   `json:"language,omitempty"`     // book
	SeriesName   string   `json:"seriesName,omitempty"`   // book
	SeriesNumber *int     `json:"seriesNumber,omitempty"` // book

	Creators        []string `json:"creators,omitempty"`        // episodic
	Directors       []string `json:"directors,omitempty"`       // episodic, film
	Writers         []string `json:"writers,omitempty"`         // episodic, film
	Cast            []string `json:"cast,omitempty"`            // episodic, film
	Studios         []string `json:"studios,omitempty"`         // episodic, film
	Networks        []string `json:"networks,omitempty"`        // episodic
	Seasons         *int     `json:"seasons,omitempty"`         // episodic
	Episodes        *int     `json:"episodes,omitempty"`        // episodic
	EpisodeDuration *int     `json:"episodeDuration,omitempty"` // episodic, minutes
	Runtime         *int     `json:"runtime,omitempty"`         // film, minutes
	Source          string   `json:"source,omitempty"`          // episodic, film

	Developers  []string `json:"developers,omitempty"` // game
	Platforms   []string `json:"platforms,omitempty"`  // game
	GameModes   []string `json:"gameModes,omitempty"`  // game
	EarlyAccess bool     `json:"earlyAccess,omitempty"`

	// En holds English versions of the text fields above. The base values are Russian,
	// like titles; English responses use En where it is set.
	En *InfoText `json:"en,omitempty"`
}

// InfoText is the language-dependent part of Info: descriptions and the names of people,
// companies and series. Each field follows the rules of the Info field with the same name.
type InfoText struct {
	Description  string   `json:"description,omitempty"`
	SeriesName   string   `json:"seriesName,omitempty"`
	Authors      []string `json:"authors,omitempty"`
	Artists      []string `json:"artists,omitempty"`
	Illustrators []string `json:"illustrators,omitempty"`
	Translators  []string `json:"translators,omitempty"`
	Publishers   []string `json:"publishers,omitempty"`
	Creators     []string `json:"creators,omitempty"`
	Directors    []string `json:"directors,omitempty"`
	Writers      []string `json:"writers,omitempty"`
	Cast         []string `json:"cast,omitempty"`
	Studios      []string `json:"studios,omitempty"`
	Networks     []string `json:"networks,omitempty"`
	Developers   []string `json:"developers,omitempty"`
}

// WithoutText drops the English versions; Russian responses use the base values.
func (i Info) WithoutText() Info {
	i.En = nil
	return i
}

// English returns the info with English versions in place of the base values that have
// one. Fields without an English version keep the base value.
func (i Info) English() Info {
	en := i.En
	i.En = nil
	if en == nil {
		return i
	}
	if en.Description != "" {
		i.Description = en.Description
	}
	if en.SeriesName != "" {
		i.SeriesName = en.SeriesName
	}
	for _, f := range []struct {
		dst *[]string
		src []string
	}{
		{&i.Authors, en.Authors}, {&i.Artists, en.Artists}, {&i.Illustrators, en.Illustrators},
		{&i.Translators, en.Translators}, {&i.Publishers, en.Publishers}, {&i.Creators, en.Creators},
		{&i.Directors, en.Directors}, {&i.Writers, en.Writers}, {&i.Cast, en.Cast},
		{&i.Studios, en.Studios}, {&i.Networks, en.Networks}, {&i.Developers, en.Developers},
	} {
		if len(f.src) > 0 {
			*f.dst = f.src
		}
	}
	return i
}

// infoParser validates the fields of one Info for one kind; the first error wins.
type infoParser struct {
	kind kind
	err  error
}

func (p *infoParser) fail(field string) {
	if p.err == nil {
		p.err = contract.FieldError{Field: field}
	}
}

// allowed reports whether a field may be set for the kind; set says whether it is.
func (p *infoParser) allowed(field string, kinds kind, set bool) bool {
	if !set {
		return false
	}
	if p.kind&kinds == 0 {
		p.fail(field)
		return false
	}
	return true
}

func (p *infoParser) names(field string, kinds kind, values []string, limit int) []string {
	if !p.allowed(field, kinds, len(values) > 0) {
		return nil
	}
	out, ok := parseTextList(values, limit, maxNameLen)
	if !ok {
		p.fail(field)
	}
	return out
}

func (p *infoParser) count(field string, kinds kind, value *int, upper int) *int {
	if !p.allowed(field, kinds, value != nil) {
		return nil
	}
	if *value < 1 || *value > upper {
		p.fail(field)
		return nil
	}
	v := *value
	return &v
}

func (p *infoParser) text(field string, kinds kind, value string, limit int) string {
	value = cleanLine(value)
	if !p.allowed(field, kinds, value != "") {
		return ""
	}
	if utf8.RuneCountInString(value) > limit {
		p.fail(field)
	}
	return value
}

func (p *infoParser) enum(field string, kinds kind, value string, options []string) string {
	value = strings.TrimSpace(value)
	if !p.allowed(field, kinds, value != "") {
		return ""
	}
	if !contains(options, value) {
		p.fail(field)
	}
	return value
}

func (p *infoParser) enums(field string, kinds kind, values []string, options []string) []string {
	if !p.allowed(field, kinds, len(values) > 0) {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !contains(options, value) {
			p.fail(field)
			return nil
		}
		if !contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

func (p *infoParser) date(field string, kinds kind, value string) (string, time.Time) {
	value = strings.TrimSpace(value)
	if !p.allowed(field, kinds, value != "") {
		return "", time.Time{}
	}
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil || parsed.Year() < minYear || parsed.Year() > maxYear {
		p.fail(field)
		return "", time.Time{}
	}
	return value, parsed
}

// infoText validates the English versions with the limits and kinds of the base fields.
// It returns nil when nothing is set.
func (p *infoParser) infoText(in InfoText) *InfoText {
	out := InfoText{
		SeriesName:   p.text("en.seriesName", kindBook, in.SeriesName, maxNameLen),
		Authors:      p.names("en.authors", kindPrint|kindNovel|kindBook, in.Authors, maxNames),
		Artists:      p.names("en.artists", kindPrint, in.Artists, maxNames),
		Illustrators: p.names("en.illustrators", kindNovel|kindBook, in.Illustrators, maxNames),
		Translators:  p.names("en.translators", kindPrint|kindNovel|kindBook, in.Translators, maxNames),
		Publishers:   p.names("en.publishers", kindPrint|kindNovel|kindBook|kindGame, in.Publishers, maxNames),
		Creators:     p.names("en.creators", kindEpisodic, in.Creators, maxNames),
		Directors:    p.names("en.directors", kindScreen, in.Directors, maxNames),
		Writers:      p.names("en.writers", kindScreen, in.Writers, maxNames),
		Cast:         p.names("en.cast", kindScreen, in.Cast, maxCast),
		Studios:      p.names("en.studios", kindScreen, in.Studios, maxNames),
		Networks:     p.names("en.networks", kindEpisodic, in.Networks, maxNames),
		Developers:   p.names("en.developers", kindGame, in.Developers, maxNames),
	}
	description, ok := parseDescription(in.Description)
	if !ok {
		p.fail("en.description")
	}
	out.Description = description
	if reflect.ValueOf(out).IsZero() {
		return nil
	}
	return &out
}

// parseInfo returns a normalized copy of in for the type; it never aliases in.
func parseInfo(typ string, in Info) (Info, error) {
	k, ok := typeKinds[typ]
	if !ok {
		return Info{}, contract.FieldError{Field: "type"}
	}
	if !reviewscontract.IsReleaseStatus(in.ReleaseStatus) {
		return Info{}, contract.FieldError{Field: "releaseStatus"}
	}
	out := Info{ReleaseStatus: in.ReleaseStatus}
	if in.ReleaseYear != nil {
		if *in.ReleaseYear < minYear || *in.ReleaseYear > maxYear {
			return Info{}, contract.FieldError{Field: "releaseYear"}
		}
		year := *in.ReleaseYear
		out.ReleaseYear = &year
	}

	p := &infoParser{kind: k}
	var start, end time.Time
	out.ReleaseDate, start = p.date("releaseDate", kindAll, in.ReleaseDate)
	out.EndDate, end = p.date("endDate", kindPrint|kindNovel|kindEpisodic, in.EndDate)
	out.AlternativeTitles = p.names("alternativeTitles", kindAll, in.AlternativeTitles, maxNames)
	out.AgeRating = strings.TrimSpace(in.AgeRating)
	if out.AgeRating != "" && !ageRating.MatchString(out.AgeRating) {
		p.fail("ageRating")
	}

	out.Authors = p.names("authors", kindPrint|kindNovel|kindBook, in.Authors, maxNames)
	out.Artists = p.names("artists", kindPrint, in.Artists, maxNames)
	out.Illustrators = p.names("illustrators", kindNovel|kindBook, in.Illustrators, maxNames)
	out.Translators = p.names("translators", kindPrint|kindNovel|kindBook, in.Translators, maxNames)
	out.Publishers = p.names("publishers", kindPrint|kindNovel|kindBook|kindGame, in.Publishers, maxNames)
	out.Volumes = p.count("volumes", kindPrint|kindNovel, in.Volumes, maxCount)
	out.Chapters = p.count("chapters", kindPrint|kindNovel, in.Chapters, maxCount)
	out.Demographic = p.enum("demographic", kindPrint|kindNovel, in.Demographic, demographics)
	out.Format = p.enum("format", kindPrint, in.Format, printFormats)
	out.Pages = p.count("pages", kindBook, in.Pages, maxCount)
	out.SeriesName = p.text("seriesName", kindBook, in.SeriesName, maxNameLen)
	out.SeriesNumber = p.count("seriesNumber", kindBook, in.SeriesNumber, maxSeriesNumber)
	if isbn := strings.TrimSpace(in.ISBN13); p.allowed("isbn13", kindBook, isbn != "") {
		if out.ISBN13 = normalizeISBN13(isbn); out.ISBN13 == "" {
			p.fail("isbn13")
		}
	}
	if lang := strings.ToLower(strings.TrimSpace(in.Language)); p.allowed("language", kindBook, lang != "") {
		if out.Language = lang; !languageCode.MatchString(lang) {
			p.fail("language")
		}
	}

	out.Creators = p.names("creators", kindEpisodic, in.Creators, maxNames)
	out.Directors = p.names("directors", kindScreen, in.Directors, maxNames)
	out.Writers = p.names("writers", kindScreen, in.Writers, maxNames)
	out.Cast = p.names("cast", kindScreen, in.Cast, maxCast)
	out.Studios = p.names("studios", kindScreen, in.Studios, maxNames)
	out.Networks = p.names("networks", kindEpisodic, in.Networks, maxNames)
	out.Seasons = p.count("seasons", kindEpisodic, in.Seasons, maxSeasons)
	out.Episodes = p.count("episodes", kindEpisodic, in.Episodes, maxCount)
	out.EpisodeDuration = p.count("episodeDuration", kindEpisodic, in.EpisodeDuration, maxMinutes)
	out.Runtime = p.count("runtime", kindFilm, in.Runtime, maxMinutes)
	out.Source = p.enum("source", kindScreen, in.Source, sources)

	out.Developers = p.names("developers", kindGame, in.Developers, maxNames)
	out.Platforms = p.enums("platforms", kindGame, in.Platforms, platforms)
	out.GameModes = p.enums("gameModes", kindGame, in.GameModes, gameModes)
	out.EarlyAccess = p.allowed("earlyAccess", kindGame, in.EarlyAccess)
	if in.En != nil {
		out.En = p.infoText(*in.En)
	}
	if p.err != nil {
		return Info{}, p.err
	}

	description, ok := parseDescription(in.Description)
	if !ok {
		return Info{}, contract.FieldError{Field: "description"}
	}
	out.Description = description
	links, err := parseLinks(k, in.Links)
	if err != nil {
		return Info{}, err
	}
	out.Links = links

	// The exact date wins over the year: a year alone stays, a matching pair stays,
	// a conflicting pair is rejected rather than silently picking one.
	if out.ReleaseDate != "" {
		if out.ReleaseYear != nil && *out.ReleaseYear != start.Year() {
			return Info{}, contract.FieldError{Field: "releaseYear"}
		}
		year := start.Year()
		out.ReleaseYear = &year
		if out.EndDate != "" && end.Before(start) {
			return Info{}, contract.FieldError{Field: "endDate"}
		}
	}
	return out, nil
}

// parseGenres merges the legacy single genre into genres, trimming and dropping
// case-insensitive duplicates while keeping the order.
func parseGenres(legacy string, genres []string) ([]string, error) {
	all := make([]string, 0, len(genres)+1)
	if legacy = cleanLine(legacy); legacy != "" {
		if utf8.RuneCountInString(legacy) > maxGenreLen {
			return nil, contract.FieldError{Field: "genre"}
		}
		all = append(all, legacy)
	}
	all = append(all, genres...)
	out, ok := parseTextList(all, maxGenres, maxGenreLen)
	if !ok {
		return nil, contract.FieldError{Field: "genres"}
	}
	return out, nil
}

func parseCountries(values []string) ([]string, error) {
	if len(values) > maxCountries {
		return nil, contract.FieldError{Field: "countries"}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToUpper(strings.TrimSpace(value))
		if !countryCode.MatchString(value) {
			return nil, contract.FieldError{Field: "countries"}
		}
		if !contains(out, value) {
			out = append(out, value)
		}
	}
	return out, nil
}

// parseTextList cleans each value; empty values and oversize lists are rejected,
// case-insensitive duplicates are dropped.
func parseTextList(values []string, limit, maxLen int) ([]string, bool) {
	if len(values) > limit {
		return nil, false
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = cleanLine(value)
		if value == "" || utf8.RuneCountInString(value) > maxLen {
			return nil, false
		}
		key := strings.ToLower(value)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out, true
}

// parseDescription keeps line breaks but drops other control characters.
func parseDescription(value string) (string, bool) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		return dropControl(r)
	}, value)
	value = strings.TrimSpace(value)
	return value, utf8.RuneCountInString(value) <= maxDescriptionLen
}

// normalizeISBN13 strips separators and checks the prefix and checksum; "" means invalid.
func normalizeISBN13(raw string) string {
	digits := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, raw)
	if len(digits) != 13 || !(strings.HasPrefix(digits, "978") || strings.HasPrefix(digits, "979")) {
		return ""
	}
	sum := 0
	for i, r := range digits {
		if r < '0' || r > '9' {
			return ""
		}
		d := int(r - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	if sum%10 != 0 {
		return ""
	}
	return digits
}

func cleanLine(value string) string {
	return strings.TrimSpace(strings.Map(dropControl, value))
}

func dropControl(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
