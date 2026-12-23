package query

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/browse/internal/application/ports"
)

type fakeRepo struct {
	works []ports.Listed
	loads int
	err   error
	asked [][]uuid.UUID
}

func (r *fakeRepo) Listed(context.Context) ([]ports.Listed, error) {
	r.loads++
	return r.works, r.err
}

func (r *fakeRepo) Works(_ context.Context, typeCode string, ids []uuid.UUID) ([]ports.Work, error) {
	r.asked = append(r.asked, ids)
	return []ports.Work{{Type: typeCode, Title: "Work"}}, nil
}

func (r *fakeRepo) add(n int, typeCode string, genres ...string) {
	for range n {
		r.works = append(r.works, ports.Listed{Type: typeCode, ID: uuid.New(), Genres: genres})
	}
}

// 100 movies and 3 manga; every movie group has its own genres.
func newFake() *fakeRepo {
	r := &fakeRepo{}
	r.add(10, "movie", "slice of life", "drama", "action")
	r.add(39, "movie", "action", "drama", "erotic", "lgbtq", "Экшен/RPG", "")
	r.add(9, "movie", "western")
	r.add(42, "movie")
	r.add(3, "manga", "drama")
	r.add(3, "unknown")
	return r
}

func TestSectionsListOnlyGenresWithAPage(t *testing.T) {
	sections, err := NewHandler(newFake()).Sections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Types keep the catalog order; genres go by size, then by name.
	want := []Section{
		{Type: "manga", Count: 3, Genres: []Genre{}},
		{Type: "movie", Count: 100, Genres: []Genre{
			{Name: "action", Slug: "action", Count: 49},
			{Name: "drama", Slug: "drama", Count: 49},
			{Name: "slice of life", Slug: "slice-of-life", Count: 10},
		}},
	}
	if !reflect.DeepEqual(sections, want) {
		t.Fatalf("sections=%+v", sections)
	}
}

func TestPage(t *testing.T) {
	repo := newFake()
	h := NewHandler(repo)
	page, err := h.Page(context.Background(), "movie", "", 3)
	if err != nil || page.Count != 100 || page.Pages != 3 || page.Number != 3 || page.Genre != nil || len(page.Genres) != 3 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	page, err = h.Page(context.Background(), "movie", "slice-of-life", 1)
	if err != nil || page.Count != 10 || page.Pages != 1 || page.Genre == nil || page.Genre.Name != "slice of life" {
		t.Fatalf("genre page=%+v err=%v", page, err)
	}
	// The last page of a type and a genre page keep the order of the listing.
	var movies, slice []uuid.UUID
	for _, w := range repo.works {
		if w.Type == "movie" {
			movies = append(movies, w.ID)
			if len(slice) < 10 {
				slice = append(slice, w.ID)
			}
		}
	}
	if want := [][]uuid.UUID{movies[2*PageSize:], slice}; !reflect.DeepEqual(repo.asked, want) {
		t.Fatalf("asked=%v want=%v", repo.asked, want)
	}
}

func TestPageNotFound(t *testing.T) {
	for name, tc := range map[string]struct {
		typ, genre string
		page       int
	}{
		"unknown type":     {"nope", "", 1},
		"empty type":       {"game", "", 1},
		"small genre":      {"movie", "western", 1},
		"excluded genre":   {"movie", "erotic", 1},
		"genre, not slug":  {"movie", "slice of life", 1},
		"after the last":   {"movie", "", 4},
		"zero page":        {"movie", "", 0},
		"offset overflow":  {"movie", "", 1 << 62},
		"other type genre": {"manga", "drama", 1},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFake()
			if _, err := NewHandler(repo).Page(context.Background(), tc.typ, tc.genre, tc.page); !errors.Is(err, ErrNotFound) {
				t.Fatalf("err=%v", err)
			}
			if len(repo.asked) != 0 {
				t.Fatal("a missing page must not query works")
			}
		})
	}
}

func TestSectionsAreCachedAndErrorsAreNot(t *testing.T) {
	repo := newFake()
	h := NewHandler(repo)
	now := time.Now()
	h.now = func() time.Time { return now }
	repo.err = errors.New("db down")
	if _, err := h.Sections(context.Background()); err == nil {
		t.Fatal("error is lost")
	}
	repo.err = nil
	for range 3 {
		if _, err := h.Sections(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if repo.loads != 2 {
		t.Fatalf("loads=%d", repo.loads)
	}
	now = now.Add(snapshotTTL)
	if _, err := h.Sections(context.Background()); err != nil || repo.loads != 3 {
		t.Fatalf("loads=%d err=%v", repo.loads, err)
	}
}

// A visitor who leaves must not fail the count for the others waiting on it.
func TestSectionsSurviveCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := NewHandler(ctxRepo{newFake()})
	if _, err := h.Sections(ctx); err != nil {
		t.Fatal(err)
	}
}

type ctxRepo struct{ *fakeRepo }

func (r ctxRepo) Listed(ctx context.Context) ([]ports.Listed, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return r.fakeRepo.Listed(ctx)
}
