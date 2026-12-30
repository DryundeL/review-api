package sources

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

const (
	filmPosters = "https://images.metahub.space"
	maxPeople   = 20
)

var (
	itemID  = regexp.MustCompile(`^Q[0-9]{1,10}$`)
	workID  = regexp.MustCompile(`^OL[0-9]{1,10}W$`)
	plainID = regexp.MustCompile(`^(?:tt)?[0-9]{1,10}$`)

	// linkProperties are the Wikidata properties that hold the numbers of other sites.
	linkProperties = map[domain.Site]string{
		domain.SiteIMDb: "P345", domain.SiteKinopoisk: "P2603", domain.SiteTMDBMovie: "P4947",
		domain.SiteTMDBTV: "P4983", domain.SiteOpenLibraryWork: "P648",
	}

	factProperties = []string{
		"P1476",
		"P31", "P345", "P2603", "P4947", "P4983", "P4086", "P4087", "P648",
		"P577", "P580", "P582", "P2437", "P1113", "P2047",
	}
	// Directors, authors, cast, creators and studios.
	nameProperties = []string{"P57", "P50", "P161", "P170", "P272"}
)

// Classes of Wikidata, by the kinds of titles the catalog holds.
var (
	adultClasses = []string{"Q185529", "Q172067"}
	// Printed ones first: an item may describe both a manga and its anime.
	mangaClasses         = []string{"Q8274", "Q21198342", "Q21202185", "Q747381", "Q104213567"}
	animeClasses         = []string{"Q1107", "Q20650540", "Q63952888", "Q220898"}
	comicClasses         = []string{"Q1004", "Q2831984", "Q14406742", "Q725377", "Q838795", "Q1760610", "Q3297186", "Q213369"}
	cartoonMovieClasses  = []string{"Q202866", "Q29168811", "Q17517379"}
	cartoonSeriesClasses = []string{"Q117467246", "Q581714"}
	movieClasses         = []string{"Q11424", "Q506240", "Q24862", "Q93204", "Q226730"}
	seriesClasses        = []string{"Q5398426", miniseriesClass, "Q526877"}
	bookClasses          = []string{"Q7725634", "Q571", "Q8261", "Q47461344", "Q49084", "Q277759", "Q1667921"}

	doramaCountries = []string{"JP", "KR", "CN", "TW", "TH"}
)

const miniseriesClass = "Q1259759"

type person struct{ ru, en string }

// facts is what Wikidata says about one item.
type facts struct {
	id       string
	values   map[string][]string // by property
	genres   []string
	country  []string
	titles   map[string]string            // by language
	articles map[string]string            // addresses by language
	texts    map[string]string            // introductions of the articles by language
	people   map[string]map[string]string // "P57 Q1" -> names by language
	order    map[string][]string          // property -> people in the order of the answer
}

// wikimedia lets one request at a time go to Wikidata and Wikipedia, as they ask.
func (s *Sources) wikimedia(ctx context.Context, request func() error) error {
	select {
	case s.wikimediaTurn <- struct{}{}:
	case <-ctx.Done():
		return unavailable("wikimedia: %v", ctx.Err())
	}
	defer func() { <-s.wikimediaTurn }()
	return request()
}

type binding map[string]struct {
	Value string `json:"value"`
	Lang  string `json:"xml:lang"`
}

func (s *Sources) sparql(ctx context.Context, query string) ([]binding, error) {
	var answer struct {
		Results *struct {
			Bindings []binding `json:"bindings"`
		} `json:"results"`
	}
	err := s.wikimedia(ctx, func() error {
		return s.client.postForm(ctx, s.wikidata+"/sparql", url.Values{"query": {query}, "format": {"json"}}, &answer)
	})
	if err != nil {
		return nil, err
	}
	if answer.Results == nil {
		return nil, unavailable("wikidata: no results")
	}
	return answer.Results.Bindings, nil
}

// byWikidata reads films, series, comics and books known to Wikidata.
func (s *Sources) byWikidata(ctx context.Context, link domain.SourceLink) (domain.Draft, error) {
	var (
		item  = link.ID
		texts = map[string]string{}
		err   error
	)
	switch link.Site {
	case domain.SiteWikipediaRU, domain.SiteWikipediaEN:
		lang := strings.TrimPrefix(string(link.Site), "wikipedia_")
		page, err := s.article(ctx, lang, link.ID)
		if err != nil {
			return domain.Draft{}, err
		}
		if page.Props.Item == "" || page.Props.Disambiguation != nil {
			return domain.Draft{}, errNotFound
		}
		item, texts[lang] = page.Props.Item, page.Extract
	case domain.SiteWikidata:
	default:
		if item, err = s.itemByNumber(ctx, link); err != nil {
			return domain.Draft{}, err
		}
	}
	found, err := s.facts(ctx, item)
	if err != nil {
		return domain.Draft{}, err
	}
	found.texts = texts

	typ, err := found.kind()
	if err != nil {
		return domain.Draft{}, err
	}
	switch typ {
	case "anime":
		return s.anime(ctx, found.number("P4086"))
	case "manga":
		return s.manga(ctx, found.number("P4087"))
	}
	if err := s.readTexts(ctx, &found); err != nil {
		return domain.Draft{}, err
	}
	if id := found.work(); typ == "book" && id != "" {
		draft, err := s.libraryWork(ctx, id)
		if err == nil {
			found.describeBook(&draft)
			return draft, nil
		}
		if !errors.Is(err, errNotFound) {
			return domain.Draft{}, err
		}
	}
	draft := found.draft(typ)
	if draft.Title == "" && draft.OriginalTitle == "" {
		// A rare title may have a name only in its own language.
		if len(found.values["P1476"]) == 0 {
			return domain.Draft{}, errNotFound
		}
		draft.Title = slices.Min(found.values["P1476"])
	}
	if imdb := found.value("P345"); imdb != "" && typ != "book" && typ != "comic" {
		if path := "/poster/medium/" + imdb + "/img"; s.client.isImage(ctx, s.posters+path) {
			draft.PosterURL = filmPosters + path
		}
	}
	return draft, nil
}

// itemByNumber finds the item that holds the number of another site.
func (s *Sources) itemByNumber(ctx context.Context, link domain.SourceLink) (string, error) {
	property := linkProperties[link.Site]
	if property == "" || (!plainID.MatchString(link.ID) && !workID.MatchString(link.ID)) {
		return "", errNotFound
	}
	rows, err := s.sparql(ctx, `SELECT DISTINCT ?i WHERE { ?i wdt:`+property+` "`+link.ID+`" } LIMIT 3`)
	if err != nil {
		return "", err
	}
	items := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := entity(row["i"].Value); id != "" {
			items = append(items, id)
		}
	}
	if len(items) == 0 {
		return "", errNotFound
	}
	// The older item is the main one when several hold the number.
	return slices.MinFunc(items, compareNumbers), nil
}

func factsQuery(item string) string {
	subject := "wd:" + item
	parts := make([]string, 0, len(factProperties)+8)
	for _, property := range factProperties {
		parts = append(parts, `{ `+subject+` wdt:`+property+` ?v BIND("`+property+`" AS ?k) }`)
	}
	parts = append(parts,
		`{ `+subject+` wdt:P495/wdt:P297 ?v BIND("country" AS ?k) }`,
		`{ `+subject+` wdt:P136/rdfs:label ?v FILTER(LANG(?v)="en") BIND("genre" AS ?k) }`,
		`{ `+subject+` rdfs:label ?v FILTER(LANG(?v) IN ("ru","en","mul")) BIND("title" AS ?k) }`,
		`{ ?v schema:about `+subject+` ; schema:isPartOf <https://ru.wikipedia.org/> BIND("ru" AS ?k) }`,
		`{ ?v schema:about `+subject+` ; schema:isPartOf <https://en.wikipedia.org/> BIND("en" AS ?k) }`,
	)
	for _, property := range nameProperties {
		parts = append(parts, `{ `+subject+` wdt:`+property+` ?o . ?o rdfs:label ?v FILTER(LANG(?v) IN ("ru","en","mul")) BIND("`+property+`" AS ?k) }`)
	}
	return `SELECT ?k ?v ?o WHERE { ` + strings.Join(parts, " UNION ") + ` } LIMIT 1000`
}

func (s *Sources) facts(ctx context.Context, item string) (facts, error) {
	if !itemID.MatchString(item) {
		return facts{}, errNotFound
	}
	rows, err := s.sparql(ctx, factsQuery(item))
	if err != nil {
		return facts{}, err
	}
	if len(rows) == 0 {
		return facts{}, errNotFound
	}
	found := facts{
		id: item, values: map[string][]string{}, titles: map[string]string{}, articles: map[string]string{},
		texts: map[string]string{}, people: map[string]map[string]string{}, order: map[string][]string{},
	}
	for _, row := range rows {
		key, value := row["k"].Value, row["v"].Value
		switch key {
		case "country":
			if !slices.Contains(found.country, value) {
				found.country = append(found.country, value)
			}
		case "genre":
			found.genres = append(found.genres, value)
		case "title":
			found.titles[row["v"].Lang] = value
		case "ru", "en":
			found.articles[key] = value
		case "P57", "P50", "P161", "P170", "P272":
			who := key + " " + row["o"].Value
			if found.people[who] == nil {
				found.people[who] = map[string]string{}
				found.order[key] = append(found.order[key], who)
			}
			found.people[who][row["v"].Lang] = value
		case "P31":
			found.values[key] = append(found.values[key], entity(value))
		default:
			found.values[key] = append(found.values[key], value)
		}
	}
	return found, nil
}

// kind returns a type of the catalog, or "anime" and "manga" for titles Shikimori describes.
func (f facts) kind() (string, error) {
	is := func(classes []string) bool {
		return slices.ContainsFunc(f.values["P31"], func(class string) bool { return slices.Contains(classes, class) })
	}
	if is(adultClasses) || slices.ContainsFunc(f.genres, func(genre string) bool {
		genre = strings.ToLower(genre)
		return strings.Contains(genre, "pornograph") || strings.Contains(genre, "hentai")
	}) {
		return "", contract.RefuseLink(contract.ReasonAdult)
	}
	hasAnime, hasManga := f.number("P4086") != "", f.number("P4087") != ""
	onlyJapan := len(f.country) == 1 && f.country[0] == "JP"
	switch {
	case hasManga && (!hasAnime || is(mangaClasses)):
		return "manga", nil
	case hasAnime:
		return "anime", nil
	case is(mangaClasses), is(animeClasses), onlyJapan && (is(cartoonMovieClasses) || is(cartoonSeriesClasses)):
		return "", contract.RefuseLink(contract.ReasonUseShikimori)
	case is(comicClasses):
		return "comic", nil
	case is(cartoonMovieClasses):
		return "cartoon_movie", nil
	case is(cartoonSeriesClasses):
		return "cartoon_series", nil
	case is(movieClasses):
		return "movie", nil
	case is(seriesClasses):
		// The order of countries means nothing, so a series made together with others is not a dorama.
		if len(f.country) > 0 && !slices.ContainsFunc(f.country, func(code string) bool { return !slices.Contains(doramaCountries, code) }) {
			return "dorama", nil
		}
		return "series", nil
	case is(bookClasses):
		return "book", nil
	}
	return "", contract.RefuseLink(contract.ReasonUnsupportedKind)
}

func (f facts) draft(typ string) domain.Draft {
	draft := domain.Draft{
		Title: f.titles["ru"], OriginalTitle: f.englishTitle(), Type: typ, Genres: genresOf(f.genres),
		Countries: f.country, ExternalSource: "wikidata", ExternalID: f.id,
	}
	info := &domain.Info{
		Description: f.texts["ru"], Links: f.links(typ), En: &domain.InfoText{Description: f.texts["en"]},
	}
	draft.Info = info

	start := f.start("P580")
	end := f.latest("P582")
	if start.IsZero() || typ == "movie" || typ == "cartoon_movie" || typ == "book" {
		start = f.start("P577")
	}
	if !start.IsZero() {
		year := start.Year()
		info.ReleaseYear = &year
		if exact(start) {
			info.ReleaseDate = start.Format(time.DateOnly)
		}
	}
	now := time.Now()
	info.ReleaseStatus = statusCompleted
	if start.After(now) {
		info.ReleaseStatus = statusAnnounced
	}

	switch typ {
	case "movie", "cartoon_movie":
		info.Runtime = f.count("P2047", slices.Min)
	case "series", "dorama", "cartoon_series":
		info.Seasons = f.count("P2437", slices.Max)
		info.Episodes = f.count("P1113", slices.Max)
		info.EpisodeDuration = f.count("P2047", slices.Min)
	case "book", "comic":
		info.Authors, info.En.Authors = f.names("P50")
	}
	switch typ {
	case "series", "dorama", "cartoon_series", "comic":
		if exact(end) {
			info.EndDate = end.Format(time.DateOnly)
		}
		if !start.IsZero() && start.Before(now) && (end.IsZero() || end.After(now)) &&
			typ != "comic" && !slices.Contains(f.values["P31"], miniseriesClass) {
			info.ReleaseStatus = statusOngoing
		}
	}
	if typ != "book" && typ != "comic" {
		info.Cast, info.En.Cast = f.names("P161")
		info.Studios, info.En.Studios = f.names("P272")
		if typ != "movie" && typ != "cartoon_movie" {
			info.Creators, info.En.Creators = f.names("P170")
		}
		// For a series with known creators these are the directors of single episodes.
		if len(info.Creators) == 0 {
			info.Directors, info.En.Directors = f.names("P57")
		}
	}
	return draft
}

// describeBook adds to a book of Open Library what Wikidata knows better.
func (f facts) describeBook(draft *domain.Draft) {
	if draft.Info.En == nil {
		draft.Info.En = &domain.InfoText{}
	}
	if title := f.titles["ru"]; title != "" {
		if english := f.englishTitle(); english != "" {
			draft.OriginalTitle = english
		} else {
			draft.OriginalTitle = draft.Title
		}
		draft.Title = title
	}
	if text := f.texts["ru"]; text != "" {
		draft.Info.Description = text
	}
	if draft.Info.En.Description == "" {
		draft.Info.En.Description = f.texts["en"]
	}
	if ru, en := f.names("P50"); len(ru) > 0 {
		draft.Info.Authors, draft.Info.En.Authors = ru, en
	}
	// Open Library often knows only a later edition.
	if published := f.start("P577"); !published.IsZero() {
		if year := published.Year(); draft.Info.ReleaseYear == nil || year < *draft.Info.ReleaseYear {
			draft.Info.ReleaseYear = &year
		}
	}
	draft.Genres = genresOf(f.genres)
	draft.Countries = f.country
	if article := f.article(); article != "" {
		draft.Info.Links = append(draft.Info.Links, domain.Link{Kind: "wikipedia", URL: article})
	}
}

// links puts the page a reader can check first.
func (f facts) links(typ string) []domain.Link {
	var out []domain.Link
	add := func(kind, address string) { out = append(out, domain.Link{Kind: kind, URL: address}) }
	if article := f.article(); article != "" {
		add("wikipedia", article)
	}
	if typ == "book" || typ == "comic" {
		return out
	}
	film := typ == "movie" || typ == "cartoon_movie"
	if id := f.value("P345"); id != "" {
		add("imdb", "https://www.imdb.com/title/"+id+"/")
	}
	if id := f.value("P4947"); id != "" && film {
		add("tmdb", "https://www.themoviedb.org/movie/"+id)
	}
	if id := f.value("P4983"); id != "" && !film {
		add("tmdb", "https://www.themoviedb.org/tv/"+id)
	}
	if id := f.value("P2603"); id != "" {
		if film {
			add("kinopoisk", "https://www.kinopoisk.ru/film/"+id+"/")
		} else {
			add("kinopoisk", "https://www.kinopoisk.ru/series/"+id+"/")
		}
	}
	return out
}

func (f facts) article() string { return cmp.Or(f.articles["ru"], f.articles["en"]) }

func (f facts) englishTitle() string { return cmp.Or(f.titles["en"], f.titles["mul"]) }

func (f facts) work() string {
	for _, id := range f.values["P648"] {
		if workID.MatchString(id) {
			return id
		}
	}
	return ""
}

// value is a number of another site; the lowest one when there are several.
func (f facts) value(property string) string {
	var ids []string
	for _, id := range f.values[property] {
		if plainID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return slices.MinFunc(ids, compareNumbers)
}

func (f facts) number(property string) string {
	if id := f.value(property); !strings.HasPrefix(id, "tt") {
		return id
	}
	return ""
}

func (f facts) count(property string, pick func([]int) int) *int {
	var counts []int
	for _, value := range f.values[property] {
		if number, err := strconv.ParseFloat(value, 64); err == nil && number >= 1 && number < 1e6 {
			counts = append(counts, int(number))
		}
	}
	if len(counts) == 0 {
		return nil
	}
	count := pick(counts)
	return &count
}

func (f facts) dates(property string) []time.Time {
	var out []time.Time
	for _, value := range f.values[property] {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			out = append(out, parsed)
		}
	}
	return out
}

// start is the earliest date; within the first year an exact one is preferred.
func (f facts) start(property string) time.Time {
	dates := f.dates(property)
	if len(dates) == 0 {
		return time.Time{}
	}
	slices.SortFunc(dates, time.Time.Compare)
	for _, date := range dates {
		if date.Year() == dates[0].Year() && exact(date) {
			return date
		}
	}
	return dates[0]
}

// exact is false for the first day of a month: Wikidata answers with it when only a year or
// a month is known.
func exact(date time.Time) bool { return !date.IsZero() && date.Day() != 1 }

func (f facts) latest(property string) time.Time {
	if dates := f.dates(property); len(dates) > 0 {
		return slices.MaxFunc(dates, time.Time.Compare)
	}
	return time.Time{}
}

// names returns people in Russian and in English, in the same order.
func (f facts) names(property string) (ru, en []string) {
	for _, who := range f.order[property] {
		labels := f.people[who]
		english := cmp.Or(labels["en"], labels["mul"], labels["ru"])
		ru = append(ru, cmp.Or(labels["ru"], english))
		en = append(en, english)
		if len(ru) == maxPeople {
			break
		}
	}
	return ru, en
}

type wikiPage struct {
	NS      int    `json:"ns"`
	Missing bool   `json:"missing"`
	Invalid bool   `json:"invalid"`
	Extract string `json:"extract"`
	Props   struct {
		Item           string  `json:"wikibase_item"`
		Disambiguation *string `json:"disambiguation"`
	} `json:"pageprops"`
}

// article reads the introduction of an article; Wikipedia follows renamed ones itself.
func (s *Sources) article(ctx context.Context, lang, title string) (wikiPage, error) {
	var answer struct {
		Query *struct {
			Pages []wikiPage `json:"pages"`
		} `json:"query"`
	}
	err := s.wikimedia(ctx, func() error {
		return s.client.get(ctx, s.wikipedia[lang]+"/w/api.php", url.Values{
			"action": {"query"}, "prop": {"pageprops|extracts"}, "ppprop": {"wikibase_item|disambiguation"},
			"exintro": {"1"}, "explaintext": {"1"}, "redirects": {"1"},
			"format": {"json"}, "formatversion": {"2"}, "titles": {title},
		}, &answer)
	})
	if err != nil {
		return wikiPage{}, err
	}
	if answer.Query == nil {
		return wikiPage{}, unavailable("wikipedia: no pages")
	}
	if len(answer.Query.Pages) == 0 {
		return wikiPage{}, errNotFound
	}
	page := answer.Query.Pages[0]
	if page.Missing || page.Invalid || page.NS != 0 {
		return wikiPage{}, errNotFound
	}
	return page, nil
}

func (s *Sources) readTexts(ctx context.Context, found *facts) error {
	for lang, address := range found.articles {
		if found.texts[lang] != "" {
			continue
		}
		parsed, err := url.Parse(address)
		if err != nil {
			continue
		}
		title := strings.ReplaceAll(strings.TrimPrefix(parsed.Path, "/wiki/"), "_", " ")
		page, err := s.article(ctx, lang, title)
		if errors.Is(err, errNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		found.texts[lang] = page.Extract
	}
	return nil
}

// russianBook adds the Russian name and text to a book of Open Library, if Wikidata knows it.
func (s *Sources) russianBook(ctx context.Context, draft *domain.Draft) error {
	item, err := s.itemByNumber(ctx, domain.SourceLink{Site: domain.SiteOpenLibraryWork, ID: draft.ExternalID})
	if err != nil {
		return err
	}
	found, err := s.facts(ctx, item)
	if err != nil {
		return err
	}
	if err := s.readTexts(ctx, &found); err != nil {
		return err
	}
	found.describeBook(draft)
	return nil
}

func entity(address string) string {
	id := address[strings.LastIndex(address, "/")+1:]
	if !itemID.MatchString(id) {
		return ""
	}
	return id
}

// compareNumbers orders ids with the same prefix by their number.
func compareNumbers(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}
