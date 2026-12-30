package sources

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

// censored:false: adult titles are then refused with their own reason instead of "not found".
const (
	animeQuery = `query($ids:String!){titles:animes(ids:$ids,limit:1,censored:false){
id malId name russian english japanese synonyms kind rating status isCensored url description episodes duration origin
airedOn{date year} releasedOn{date} genres{name kind} studios{name} poster{originalUrl}}}`
	mangaQuery = `query($ids:String!){titles:mangas(ids:$ids,limit:1,censored:false){
id malId name russian english japanese synonyms kind status isCensored url description chapters volumes
airedOn{date year} releasedOn{date} genres{name kind} publishers{name} poster{originalUrl} personRoles{rolesEn person{name russian}}}}`
)

type named struct {
	Name string `json:"name"`
}

type shikimoriTitle struct {
	ID          string   `json:"id"`
	MalID       string   `json:"malId"`
	Name        string   `json:"name"`
	Russian     string   `json:"russian"`
	English     string   `json:"english"`
	Japanese    string   `json:"japanese"`
	Synonyms    []string `json:"synonyms"`
	Kind        string   `json:"kind"`
	Rating      string   `json:"rating"`
	Status      string   `json:"status"`
	IsCensored  bool     `json:"isCensored"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Episodes    int      `json:"episodes"`
	Duration    int      `json:"duration"`
	Origin      string   `json:"origin"`
	Chapters    int      `json:"chapters"`
	Volumes     int      `json:"volumes"`
	AiredOn     struct {
		Date string `json:"date"`
		Year *int   `json:"year"`
	} `json:"airedOn"`
	ReleasedOn struct {
		Date string `json:"date"`
	} `json:"releasedOn"`
	Genres []struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"genres"`
	Studios    []named `json:"studios"`
	Publishers []named `json:"publishers"`
	Poster     struct {
		OriginalURL string `json:"originalUrl"`
	} `json:"poster"`
	PersonRoles []struct {
		RolesEn []string `json:"rolesEn"`
		Person  struct {
			Name    string `json:"name"`
			Russian string `json:"russian"`
		} `json:"person"`
	} `json:"personRoles"`
}

var (
	animeTypes = map[string]string{
		"tv": "anime_series", "ova": "anime_series", "ona": "anime_series", "special": "anime_series",
		"tv_special": "anime_series", "movie": "anime_movie",
	}
	mangaTypes = map[string]string{
		"manga": "manga", "one_shot": "manga", "manhwa": "manhwa", "manhua": "manhua",
		"light_novel": "light_novel", "novel": "light_novel",
	}
	// Only these kinds tell the country; anime and light novels come from several.
	kindCountries     = map[string]string{"manga": "JP", "manhwa": "KR", "manhua": "CN"}
	shikimoriStatuses = map[string]string{
		"anons": statusAnnounced, "ongoing": statusOngoing, "released": statusCompleted,
		"paused": statusHiatus, "discontinued": statusCompleted,
	}
	animeRatings = map[string]string{"g": "G", "pg": "PG", "pg_13": "PG-13", "r": "R-17", "r_plus": "R+"}
	animeOrigins = map[string]string{
		"original": "original", "manga": "manga", "web_manga": "manga", "four_koma_manga": "manga",
		"light_novel": "light_novel", "novel": "novel", "web_novel": "novel", "book": "book", "picture_book": "book",
		"visual_novel": "game", "game": "game", "card_game": "game", "music": "other", "radio": "other",
		"mixed_media": "other", "other": "other",
	}
	demographics = map[string]string{
		"Shounen": "shonen", "Shoujo": "shojo", "Seinen": "seinen", "Josei": "josei", "Kids": "kodomo",
	}

	spoiler = regexp.MustCompile(`(?s)\[spoiler[^\]]*\].*?\[/spoiler\]`)
	// bbTag is a tag of Shikimori's markup; names in other alphabets in single brackets stay.
	bbTag    = regexp.MustCompile(`\[/?[a-z_]+(?:[= ][^\]]*)?\]`)
	wikiLink = regexp.MustCompile(`\[\[([^\[\]]*)\]\]`)
)

func (s *Sources) anime(ctx context.Context, id string) (domain.Draft, error) {
	title, draft, err := s.shikimoriTitle(ctx, animeQuery, id, "anime", animeTypes)
	if err != nil {
		return domain.Draft{}, err
	}
	info := draft.Info
	info.AgeRating = animeRatings[title.Rating]
	info.Source = animeOrigins[title.Origin]
	info.Studios = names(title.Studios)
	if draft.Type == "anime_movie" {
		info.Runtime = &title.Duration
		info.EndDate = ""
	} else {
		info.Episodes = &title.Episodes
		info.EpisodeDuration = &title.Duration
	}
	return draft, nil
}

func (s *Sources) manga(ctx context.Context, id string) (domain.Draft, error) {
	title, draft, err := s.shikimoriTitle(ctx, mangaQuery, id, "manga", mangaTypes)
	if err != nil {
		return domain.Draft{}, err
	}
	info := draft.Info
	info.Chapters = &title.Chapters
	info.Volumes = &title.Volumes
	info.Publishers = names(title.Publishers)
	if code := kindCountries[draft.Type]; code != "" {
		draft.Countries = []string{code}
	}
	for _, genre := range title.Genres {
		if code := demographics[genre.Name]; code != "" && info.Demographic == "" {
			info.Demographic = code
		}
	}
	info.En = &domain.InfoText{}
	for _, role := range title.PersonRoles {
		russian := role.Person.Russian
		if russian == "" {
			russian = role.Person.Name
		}
		for _, name := range role.RolesEn {
			if strings.HasPrefix(name, "Story") {
				info.Authors = append(info.Authors, russian)
				info.En.Authors = append(info.En.Authors, role.Person.Name)
			}
			if strings.HasSuffix(name, "Art") {
				if draft.Type == "light_novel" {
					info.Illustrators = append(info.Illustrators, russian)
					info.En.Illustrators = append(info.En.Illustrators, role.Person.Name)
				} else {
					info.Artists = append(info.Artists, russian)
					info.En.Artists = append(info.En.Artists, role.Person.Name)
				}
			}
		}
	}
	return draft, nil
}

func (s *Sources) shikimoriTitle(ctx context.Context, query, id, section string, types map[string]string) (shikimoriTitle, domain.Draft, error) {
	var answer struct {
		Data *struct {
			Titles []shikimoriTitle `json:"titles"`
		} `json:"data"`
	}
	err := s.client.postJSON(ctx, s.shikimori+"/api/v3/titles/graphql", map[string]any{
		"query": query, "variables": map[string]string{"ids": id},
	}, &answer)
	if err != nil {
		return shikimoriTitle{}, domain.Draft{}, err
	}
	if answer.Data == nil {
		return shikimoriTitle{}, domain.Draft{}, unavailable("shikimori: no data")
	}
	if len(answer.Data.Titles) == 0 || answer.Data.Titles[0].ID != id {
		return shikimoriTitle{}, domain.Draft{}, errNotFound
	}
	title := answer.Data.Titles[0]
	if title.IsCensored || title.Rating == "rx" || slices.ContainsFunc(title.Genres, func(g struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}) bool {
		return g.Name == "Hentai"
	}) {
		return shikimoriTitle{}, domain.Draft{}, contract.RefuseLink(contract.ReasonAdult)
	}
	typ, ok := types[title.Kind]
	if !ok {
		return shikimoriTitle{}, domain.Draft{}, contract.RefuseLink(contract.ReasonUnsupportedKind)
	}
	status, ok := shikimoriStatuses[title.Status]
	if !ok {
		status = statusCompleted
	}
	original := title.English
	if original == "" {
		original = title.Name
	}
	labels := make([]string, 0, len(title.Genres))
	for _, genre := range title.Genres {
		labels = append(labels, genre.Name)
	}
	links := []domain.Link{{Kind: "shikimori", URL: title.URL}}
	if title.MalID != "" {
		links = append(links, domain.Link{Kind: "mal", URL: "https://myanimelist.net/" + section + "/" + title.MalID})
	}
	return title, domain.Draft{
		Title:          title.Russian,
		OriginalTitle:  original,
		Type:           typ,
		Genres:         genresOf(labels),
		PosterURL:      title.Poster.OriginalURL,
		ExternalSource: "mal_" + section,
		ExternalID:     id,
		Info: &domain.Info{
			ReleaseStatus:     status,
			ReleaseYear:       title.AiredOn.Year,
			ReleaseDate:       title.AiredOn.Date,
			EndDate:           title.ReleasedOn.Date,
			Description:       plainText(title.Description),
			AlternativeTitles: append([]string{title.Name, title.Japanese}, title.Synonyms...),
			Links:             links,
		},
	}, nil
}

func plainText(text string) string {
	text = spoiler.ReplaceAllString(text, "")
	text = wikiLink.ReplaceAllString(text, "$1")
	return bbTag.ReplaceAllString(text, "")
}

func names(items []named) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Name)
	}
	return out
}
