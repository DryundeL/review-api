package query

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"review-api/internal/modules/browse/internal/application/ports"
	catalog "review-api/internal/modules/catalog/contract"
)

var ErrNotFound = errors.New("catalog page not found")

const (
	PageSize = 48
	// A genre with fewer works gets no page: it would be a thin one.
	minGenreWorks = 10
	// The listing reads the description of every work, so its result is shared between
	// requests. It holds only ids: about 1 MB for 14 000 works.
	snapshotTTL     = 5 * time.Minute
	snapshotTimeout = 10 * time.Second
)

// Genres that never get a page. The works themselves stay in the catalog.
var excludedGenres = map[string]bool{"erotic": true, "lgbtq": true}

// sluggable genres turn into a URL segment by replacing spaces with hyphens.
var sluggable = regexp.MustCompile(`^[a-z0-9]+([ -][a-z0-9]+)*$`)

type Genre struct {
	Name  string `json:"genre"`
	Slug  string `json:"slug"`
	Count int    `json:"count"`
}

type Section struct {
	Type   string  `json:"type"`
	Count  int     `json:"count"`
	Genres []Genre `json:"genres"`
}

type Page struct {
	Type   string
	Genre  *Genre // nil: the whole type
	Genres []Genre
	Count  int
	Number int
	Pages  int
	Works  []ports.Work
}

// snapshot is shared between requests and never modified after it is built.
type snapshot struct {
	sections []Section
	ids      map[listing][]uuid.UUID
	builtAt  time.Time
}

// listing is a type, or a genre in it when genre is set.
type listing struct{ typeCode, genre string }

// Handler decides which catalog pages exist; the site, its links and sitemap rely on it.
type Handler struct {
	repo    ports.Reader
	now     func() time.Time
	group   singleflight.Group
	current atomic.Pointer[snapshot]
}

func NewHandler(repo ports.Reader) *Handler { return &Handler{repo: repo, now: time.Now} }

// Sections returns the non-empty types in the catalog order.
func (h *Handler) Sections(ctx context.Context) ([]Section, error) {
	snap, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return snap.sections, nil
}

func (h *Handler) Section(ctx context.Context, typeCode string) (Section, error) {
	snap, err := h.snapshot(ctx)
	if err != nil {
		return Section{}, err
	}
	return snap.section(typeCode)
}

// Page returns page number (from 1) of a type, or of a genre in it when slug is set.
func (h *Handler) Page(ctx context.Context, typeCode, slug string, number int) (Page, error) {
	snap, err := h.snapshot(ctx)
	if err != nil {
		return Page{}, err
	}
	section, err := snap.section(typeCode)
	if err != nil {
		return Page{}, err
	}
	page := Page{Type: section.Type, Genres: section.Genres, Number: number}
	key := listing{typeCode: section.Type}
	if slug != "" {
		i := slices.IndexFunc(section.Genres, func(g Genre) bool { return g.Slug == slug })
		if i < 0 {
			return Page{}, ErrNotFound
		}
		genre := section.Genres[i]
		page.Genre, key.genre = &genre, genre.Name
	}
	ids := snap.ids[key]
	page.Count = len(ids)
	page.Pages = (page.Count + PageSize - 1) / PageSize
	if number < 1 || number > page.Pages {
		return Page{}, ErrNotFound
	}
	start := (number - 1) * PageSize
	page.Works, err = h.repo.Works(ctx, section.Type, ids[start:min(start+PageSize, len(ids))])
	if err != nil {
		return Page{}, err
	}
	return page, nil
}

func (h *Handler) snapshot(ctx context.Context) (*snapshot, error) {
	if snap := h.fresh(); snap != nil {
		return snap, nil
	}
	value, err, _ := h.group.Do("", func() (any, error) {
		if snap := h.fresh(); snap != nil {
			return snap, nil
		}
		// Others may be waiting for this result: the first caller leaving must not cancel it.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotTimeout)
		defer cancel()
		works, err := h.repo.Listed(ctx)
		if err != nil {
			return nil, err
		}
		snap := buildSnapshot(works, h.now())
		h.current.Store(snap)
		return snap, nil
	})
	if err != nil {
		return nil, err
	}
	return value.(*snapshot), nil
}

func (h *Handler) fresh() *snapshot {
	snap := h.current.Load()
	if snap == nil || h.now().Sub(snap.builtAt) >= snapshotTTL {
		return nil
	}
	return snap
}

func (s *snapshot) section(typeCode string) (Section, error) {
	i := slices.IndexFunc(s.sections, func(s Section) bool { return s.Type == typeCode })
	if i < 0 {
		return Section{}, ErrNotFound
	}
	return s.sections[i], nil
}

func buildSnapshot(works []ports.Listed, now time.Time) *snapshot {
	ids := map[listing][]uuid.UUID{}
	for _, w := range works {
		ids[listing{typeCode: w.Type}] = append(ids[listing{typeCode: w.Type}], w.ID)
		for _, genre := range w.Genres {
			if excludedGenres[genre] || !sluggable.MatchString(genre) {
				continue
			}
			key := listing{w.Type, genre}
			ids[key] = append(ids[key], w.ID)
		}
	}
	genres := map[string][]Genre{}
	for key, list := range ids {
		if key.genre != "" && len(list) >= minGenreWorks {
			genres[key.typeCode] = append(genres[key.typeCode], Genre{
				Name: key.genre, Slug: strings.ReplaceAll(key.genre, " ", "-"), Count: len(list),
			})
		}
	}
	snap := &snapshot{sections: []Section{}, ids: ids, builtAt: now}
	for _, code := range catalog.Types() {
		count := len(ids[listing{typeCode: code}])
		if count == 0 {
			continue
		}
		list := genres[code]
		if list == nil {
			list = []Genre{}
		}
		slices.SortFunc(list, func(a, b Genre) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
		})
		snap.sections = append(snap.sections, Section{Type: code, Count: count, Genres: list})
	}
	return snap
}
