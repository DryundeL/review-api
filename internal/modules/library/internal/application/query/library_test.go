package query_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/application/query"
	"review-api/internal/modules/library/internal/domain"
	reviewscontract "review-api/internal/modules/reviews/contract"
)

type libraryReader struct {
	ports.Reader
	filter ports.Filter
	calls  int
	page   ports.Page
	entry  *ports.Entry
}

func (r *libraryReader) Library(_ context.Context, _ uuid.UUID, f ports.Filter) (ports.Page, error) {
	r.calls++
	r.filter = f
	return r.page, nil
}

func (r *libraryReader) Entry(context.Context, uuid.UUID, catalogcontract.Key) (*ports.Entry, error) {
	r.calls++
	return r.entry, nil
}

type ratings struct {
	asked [][]catalogcontract.Key
	found map[catalogcontract.Key]reviewscontract.UserRating
	err   error
}

func (r *ratings) UserMediaRatings(_ context.Context, _ uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]reviewscontract.UserRating, error) {
	r.asked = append(r.asked, media)
	return r.found, r.err
}

func entryOf(key catalogcontract.Key) ports.Entry {
	return ports.Entry{Media: catalogcontract.MediaObjectRef{ID: key.ID, Type: key.Type}}
}

func TestLibraryNormalizesLimit(t *testing.T) {
	for limit, want := range map[int]int{0: 20, 5: 5, 50: 50, 100: 50} {
		r := &libraryReader{}
		f := ports.Filter{Status: domain.StatusPlanned, Type: "game", Limit: limit, Offset: 10_000}
		if _, err := query.NewLibraryHandler(r, &ratings{}).Handle(context.Background(), uuid.New(), f); err != nil {
			t.Fatal(err)
		}
		f.Limit = want
		if r.filter != f {
			t.Fatalf("limit %d: reader got %+v", limit, r.filter)
		}
	}
}

func TestLibraryRejectsBadFilter(t *testing.T) {
	for field, f := range map[string]ports.Filter{
		"offset": {Offset: 10_001},
		"type":   {Type: "podcast"},
		"status": {Status: "paused"},
	} {
		r := &libraryReader{}
		_, err := query.NewLibraryHandler(r, &ratings{}).Handle(context.Background(), uuid.New(), f)
		var got contract.FieldError
		if !errors.As(err, &got) || got.Field != field || r.calls != 0 {
			t.Errorf("%s: %v, calls %d", field, err, r.calls)
		}
	}
	_, err := query.NewLibraryHandler(&libraryReader{}, &ratings{}).Handle(context.Background(), uuid.Nil, ports.Filter{})
	var got contract.FieldError
	if !errors.As(err, &got) || got.Field != "id" {
		t.Errorf("no user: %v", err)
	}
}

func TestLibraryAttachesReviewRatingsInOneLookup(t *testing.T) {
	a := catalogcontract.Key{Type: "game", ID: uuid.New()}
	b := catalogcontract.Key{Type: "movie", ID: uuid.New()}
	rating := reviewscontract.UserRating{ReviewID: uuid.New(), Rating: 9}
	reviews := &ratings{found: map[catalogcontract.Key]reviewscontract.UserRating{b: rating}}
	r := &libraryReader{page: ports.Page{Items: []ports.Entry{entryOf(a), entryOf(b)}, Total: 2}}
	page, err := query.NewLibraryHandler(r, reviews).Handle(context.Background(), uuid.New(), ports.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].Review != nil || page.Items[1].Review == nil || *page.Items[1].Review != rating {
		t.Fatalf("items %+v", page.Items)
	}
	if !reflect.DeepEqual(reviews.asked, [][]catalogcontract.Key{{a, b}}) {
		t.Fatalf("lookups %+v", reviews.asked)
	}
}

func TestLibraryEmptyPageSkipsLookupAndErrorsSurface(t *testing.T) {
	reviews := &ratings{err: errors.New("db down")}
	if _, err := query.NewLibraryHandler(&libraryReader{}, reviews).Handle(context.Background(), uuid.New(), ports.Filter{}); err != nil || len(reviews.asked) != 0 {
		t.Fatalf("empty page: %v, lookups %d", err, len(reviews.asked))
	}
	r := &libraryReader{page: ports.Page{Items: []ports.Entry{entryOf(catalogcontract.Key{Type: "game", ID: uuid.New()})}}}
	if _, err := query.NewLibraryHandler(r, reviews).Handle(context.Background(), uuid.New(), ports.Filter{}); err == nil {
		t.Fatal("lookup error was hidden")
	}
}

func TestEntryAttachesReview(t *testing.T) {
	key := catalogcontract.Key{Type: "game", ID: uuid.New()}
	rating := reviewscontract.UserRating{ReviewID: uuid.New(), Rating: 9}
	reviews := &ratings{found: map[catalogcontract.Key]reviewscontract.UserRating{key: rating}}
	entry := entryOf(key)
	got, err := query.NewEntryHandler(&libraryReader{entry: &entry}, reviews).Handle(context.Background(), uuid.New(), key)
	if err != nil || got.Review == nil || *got.Review != rating {
		t.Fatalf("got %+v %v", got, err)
	}
	got, err = query.NewEntryHandler(&libraryReader{}, reviews).Handle(context.Background(), uuid.New(), key)
	if err != nil || got != nil || len(reviews.asked) != 1 {
		t.Fatalf("absent: %+v %v, lookups %d", got, err, len(reviews.asked))
	}
	r := &libraryReader{}
	if _, err := query.NewEntryHandler(r, reviews).Handle(context.Background(), uuid.New(), catalogcontract.Key{Type: "x", ID: uuid.New()}); !errors.Is(err, contract.ErrInvalid) || r.calls != 0 {
		t.Fatalf("bad key: %v, calls %d", err, r.calls)
	}
}
