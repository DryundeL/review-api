package sources

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"review-api/internal/modules/catalog/internal/domain"
)

const (
	bookCovers     = "https://covers.openlibrary.org/b/id/"
	maxBookAuthors = 3
)

var (
	workKey    = regexp.MustCompile(`^/works/(OL[0-9]{1,10}W)$`)
	editionKey = regexp.MustCompile(`^/books/(OL[0-9]{1,10}M)$`)
	authorKey  = regexp.MustCompile(`^/authors/(OL[0-9]{1,10}A)$`)
	bookYear   = regexp.MustCompile(`\b(1[89][0-9]{2}|20[0-9]{2})\b`)
)

type libraryKey struct {
	Key string `json:"key"`
}

type libraryPage struct {
	Title        string     `json:"title"`
	Type         libraryKey `json:"type"`
	Location     string     `json:"location"`
	Covers       []int      `json:"covers"`
	FirstPublish string     `json:"first_publish_date"`
	// Description is a string or {"type", "value"}.
	Description json.RawMessage `json:"description"`
	Works       []libraryKey    `json:"works"`
	Authors     []struct {
		Author libraryKey `json:"author"`
	} `json:"authors"`
	Name string `json:"name"`
}

func (s *Sources) edition(ctx context.Context, id string) (domain.Draft, error) {
	page, _, err := s.libraryPage(ctx, "/books/"+id, editionKey)
	if err != nil {
		return domain.Draft{}, err
	}
	if len(page.Works) == 0 {
		return domain.Draft{}, errNotFound
	}
	match := workKey.FindStringSubmatch(page.Works[0].Key)
	if match == nil {
		return domain.Draft{}, errNotFound
	}
	return s.work(ctx, match[1])
}

func (s *Sources) work(ctx context.Context, id string) (domain.Draft, error) {
	draft, err := s.libraryWork(ctx, id)
	if err != nil {
		return domain.Draft{}, err
	}
	// Nobody refreshes a title later, so a silent source is an error, unlike an unknown book.
	if err := s.russianBook(ctx, &draft); err != nil && !errors.Is(err, errNotFound) {
		return domain.Draft{}, err
	}
	return draft, nil
}

// libraryWork reads only Open Library.
func (s *Sources) libraryWork(ctx context.Context, id string) (domain.Draft, error) {
	page, id, err := s.libraryPage(ctx, "/works/"+id, workKey)
	if err != nil {
		return domain.Draft{}, err
	}
	info := &domain.Info{
		ReleaseStatus: statusCompleted,
		Links:         []domain.Link{{Kind: "openlibrary", URL: "https://openlibrary.org/works/" + id}},
		En:            &domain.InfoText{Description: page.text()},
	}
	if year, err := strconv.Atoi(bookYear.FindString(page.FirstPublish)); err == nil {
		info.ReleaseYear = &year
	}
	for _, author := range page.Authors[:min(len(page.Authors), maxBookAuthors)] {
		match := authorKey.FindStringSubmatch(author.Author.Key)
		if match == nil {
			continue
		}
		person, _, err := s.libraryPage(ctx, "/authors/"+match[1], authorKey)
		if err != nil && !errors.Is(err, errNotFound) {
			return domain.Draft{}, err
		}
		if person.Name != "" {
			info.Authors = append(info.Authors, person.Name)
		}
	}
	info.En.Authors = info.Authors
	info.Description = info.En.Description
	draft := domain.Draft{
		Title: page.Title, Type: "book", ExternalSource: "openlibrary", ExternalID: id, Info: info,
	}
	for _, cover := range page.Covers {
		if cover > 0 {
			draft.PosterURL = bookCovers + strconv.Itoa(cover) + "-L.jpg"
			break
		}
	}
	return draft, nil
}

// libraryPage reads a page and follows one redirect left by a merge; the returned id is the
// one of the page that was read.
func (s *Sources) libraryPage(ctx context.Context, path string, key *regexp.Regexp) (libraryPage, string, error) {
	for range 2 {
		var page libraryPage
		if err := s.client.get(ctx, s.openLibrary+path+".json", nil, &page); err != nil {
			return libraryPage{}, "", err
		}
		if page.Type.Key != "/type/redirect" {
			if page.Type.Key == "/type/delete" || (page.Title == "" && page.Name == "") {
				return libraryPage{}, "", errNotFound
			}
			return page, path[strings.LastIndex(path, "/")+1:], nil
		}
		if !key.MatchString(page.Location) {
			break
		}
		path = page.Location
	}
	return libraryPage{}, "", errNotFound
}

func (p libraryPage) text() string {
	var text string
	if json.Unmarshal(p.Description, &text) == nil {
		return text
	}
	var wrapped struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(p.Description, &wrapped)
	return wrapped.Value
}
