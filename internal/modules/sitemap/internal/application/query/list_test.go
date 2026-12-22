package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	catalog "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/sitemap/internal/application/ports"
)

func TestParseRequest(t *testing.T) {
	id := uuid.New()
	for _, entity := range []string{"reviews", "authors", "list-results"} {
		req, err := ParseRequest(entity, "", "")
		if err != nil || req.Limit != 500 || req.After != uuid.Nil {
			t.Fatalf("default request: %+v, %v", req, err)
		}
		req, err = ParseRequest(entity, "1000", id.String())
		if err != nil || req.Limit != 1000 || req.After != id {
			t.Fatalf("explicit request: %+v, %v", req, err)
		}
	}
	for _, input := range [][3]string{
		{"users", "", ""}, {"media-objects", "", ""}, {"lists", "", ""}, {"list_results", "", ""}, {"reviews", "0", ""}, {"reviews", "-1", ""},
		{"reviews", "1001", ""}, {"reviews", "abc", ""},
		{"reviews", "99999999999999999999999999", ""},
		{"reviews", "", "bad"}, {"reviews", "", uuid.Nil.String()},
	} {
		if _, err := ParseRequest(input[0], input[1], input[2]); err == nil {
			t.Fatalf("accepted invalid request: %v", input)
		}
	}
}

func TestParseMediaRequest(t *testing.T) {
	id := uuid.New()
	req, err := ParseMediaRequest("", "")
	if err != nil || req.Limit != 500 || !req.After.IsZero() {
		t.Fatalf("default request: %+v, %v", req, err)
	}
	req, err = ParseMediaRequest("1000", "anime_movie:"+id.String())
	if err != nil || req.Limit != 1000 || req.After != (catalog.Key{Type: "anime_movie", ID: id}) {
		t.Fatalf("explicit request: %+v, %v", req, err)
	}
	for _, input := range [][2]string{
		{"0", ""}, {"1001", ""}, {"abc", ""},
		{"", id.String()}, {"", "movie"}, {"", "movie:"}, {"", ":" + id.String()},
		{"", "unknown:" + id.String()}, {"", "movie:bad"}, {"", "movie:" + uuid.Nil.String()},
		{"", " movie:" + id.String()}, {"", "movie:" + id.String() + ":x"},
	} {
		if _, err := ParseMediaRequest(input[0], input[1]); err == nil {
			t.Fatalf("accepted invalid request: %v", input)
		}
	}
}

func TestPagination(t *testing.T) {
	at := time.Date(2026, 12, 1, 13, 0, 0, 123456789, time.FixedZone("UTC+3", 3*3600))
	entries := []ports.Entry{{ID: uuid.New(), UpdatedAt: at}, {ID: uuid.New(), UpdatedAt: at}, {ID: uuid.New(), UpdatedAt: at}}
	for _, count := range []int{0, 1, 2, 3} {
		h := NewListHandler(&stubReader{entries: entries[:count]})
		page, err := h.Handle(context.Background(), Request{Entity: "reviews", Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		want := min(count, 2)
		if page.Items == nil || len(page.Items) != want {
			t.Fatalf("page: %+v", page)
		}
		if count > 2 {
			if page.NextCursor != entries[1].ID.String() {
				t.Fatalf("cursor: %q", page.NextCursor)
			}
		} else if page.NextCursor != "" {
			t.Fatalf("unexpected cursor: %q", page.NextCursor)
		}
		for i, item := range page.Items {
			if item.ID != entries[i].ID {
				t.Fatal("ID changed")
			}
			if !item.UpdatedAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) || item.UpdatedAt.Location() != time.UTC {
				t.Fatalf("updatedAt: %v", item.UpdatedAt)
			}
		}
	}
	errDB := errors.New("database unavailable")
	if _, err := NewListHandler(&stubReader{err: errDB}).Handle(context.Background(), Request{Entity: "reviews", Limit: 2}); !errors.Is(err, errDB) {
		t.Fatalf("error lost: %v", err)
	}
}

func TestMediaPagination(t *testing.T) {
	keys := []catalog.Key{{Type: "book", ID: uuid.New()}, {Type: "movie", ID: uuid.New()}, {Type: "movie", ID: uuid.New()}}
	media := make([]ports.MediaEntry, len(keys))
	for i, k := range keys {
		media[i] = ports.MediaEntry{Key: k}
		if i == 0 {
			at := time.Date(2026, 12, 1, 13, 0, 0, 123456789, time.FixedZone("UTC+3", 3*3600))
			media[i].UpdatedAt = &at
		}
	}
	for _, count := range []int{0, 1, 2, 3} {
		stub := &stubReader{media: media[:count]}
		after := catalog.Key{Type: "anime_movie", ID: uuid.New()}
		page, err := NewListHandler(stub).HandleMedia(context.Background(), MediaRequest{After: after, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if stub.after != after || stub.limit != 3 {
			t.Fatalf("repository got after=%v limit=%d", stub.after, stub.limit)
		}
		if page.Items == nil || len(page.Items) != min(count, 2) {
			t.Fatalf("page: %+v", page)
		}
		wantCursor := ""
		if count > 2 {
			wantCursor = "movie:" + keys[1].ID.String()
		}
		if page.NextCursor != wantCursor {
			t.Fatalf("cursor: %q want %q", page.NextCursor, wantCursor)
		}
		for i, item := range page.Items {
			if item.Type != keys[i].Type || item.ID != keys[i].ID {
				t.Fatal("key changed")
			}
			// Only the first work has a date; an unknown date stays absent.
			if i == 0 && (item.UpdatedAt == nil || !item.UpdatedAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))) ||
				i > 0 && item.UpdatedAt != nil {
				t.Fatalf("item %d updatedAt: %v", i, item.UpdatedAt)
			}
		}
		// The cursor we produce must be accepted back.
		if wantCursor != "" {
			if req, err := ParseMediaRequest("2", wantCursor); err != nil || req.After != keys[1] {
				t.Fatalf("round trip: %+v, %v", req, err)
			}
		}
	}
	for _, req := range []MediaRequest{
		{Limit: 0}, {Limit: 1001},
		{After: catalog.Key{Type: "unknown", ID: uuid.New()}, Limit: 1},
		{After: catalog.Key{Type: "movie"}, Limit: 1},
	} {
		if _, err := NewListHandler(&stubReader{}).HandleMedia(context.Background(), req); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v: %v", req, err)
		}
	}
}

type stubReader struct {
	entries []ports.Entry
	media   []ports.MediaEntry
	err     error
	after   catalog.Key
	limit   int
}

func (s *stubReader) List(context.Context, string, uuid.UUID, int) ([]ports.Entry, error) {
	return s.entries, s.err
}

func (s *stubReader) ListMedia(_ context.Context, after catalog.Key, limit int) ([]ports.MediaEntry, error) {
	s.after, s.limit = after, limit
	return s.media, s.err
}
