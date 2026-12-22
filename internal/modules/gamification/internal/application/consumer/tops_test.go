package consumer

import (
	"context"
	"fmt"
	"maps"
	"testing"

	"github.com/google/uuid"
)

// fakeAdvancer counts metrics per user and applies each source key once.
type fakeAdvancer struct {
	seen   map[string]bool
	values map[string]int
}

func newFakeAdvancer() *fakeAdvancer {
	return &fakeAdvancer{seen: map[string]bool{}, values: map[string]int{}}
}

func (f *fakeAdvancer) Handle(_ context.Context, userID uuid.UUID, metric string, delta int, sourceKey string) (bool, int, error) {
	if f.seen[sourceKey] {
		return false, 0, nil
	}
	f.seen[sourceKey] = true
	key := metric + ":" + userID.String()
	f.values[key] += delta
	return true, f.values[key], nil
}

func TestTopPublished(t *testing.T) {
	t.Parallel()
	author := uuid.New()
	for _, tc := range []struct {
		format string
		want   map[string]int
	}{
		{"tiers", map[string]int{"tops_published": 1, "tops_format_tiers": 1}},
		{"ranked", map[string]int{"tops_published": 1, "tops_format_ranked": 1}},
		{"collection", map[string]int{"tops_published": 1, "tops_format_collection": 1}},
		{"other", map[string]int{"tops_published": 1}},
	} {
		adv := newFakeAdvancer()
		h := NewTopPublishedHandler(adv)
		payload := fmt.Appendf(nil, `{"id":%q,"authorId":%q,"format":%q}`, uuid.New(), author, tc.format)
		// The second delivery must change nothing.
		for range 2 {
			if err := h.Handle(context.Background(), "", payload); err != nil {
				t.Fatal(err)
			}
		}
		want := map[string]int{}
		for metric, n := range tc.want {
			want[metric+":"+author.String()] = n
		}
		if !maps.Equal(adv.values, want) {
			t.Fatalf("%s: %v, want %v", tc.format, adv.values, want)
		}
	}
}

func TestTopVoted(t *testing.T) {
	t.Parallel()
	author, fan := uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		voter  uuid.UUID
		isLike string
		want   map[string]int
	}{
		"like":     {fan, "true", map[string]int{"top_likes_given:" + fan.String(): 1, "top_likes_received:" + author.String(): 1}},
		"dislike":  {fan, "false", map[string]int{}},
		"own like": {author, "true", map[string]int{}},
	} {
		adv := newFakeAdvancer()
		h := NewTopVotedHandler(adv)
		payload := fmt.Appendf(nil, `{"resultId":%q,"authorId":%q,"userId":%q,"isLike":%q}`, uuid.New(), author, tc.voter, tc.isLike)
		for range 2 {
			if err := h.Handle(context.Background(), "", payload); err != nil {
				t.Fatal(err)
			}
		}
		if !maps.Equal(adv.values, tc.want) {
			t.Fatalf("%s: %v, want %v", name, adv.values, tc.want)
		}
	}
}

func TestTopEventsBadPayload(t *testing.T) {
	t.Parallel()
	adv := newFakeAdvancer()
	for name, handle := range map[string]func(context.Context, string, []byte) error{
		"published": NewTopPublishedHandler(adv).Handle,
		"voted":     NewTopVotedHandler(adv).Handle,
	} {
		if err := handle(context.Background(), "", []byte(`{`)); err == nil {
			t.Fatalf("%s: malformed payload accepted", name)
		}
		if err := handle(context.Background(), "", []byte(`{"id":"x","resultId":"x","authorId":"x","userId":"x","isLike":"true"}`)); err != nil {
			t.Fatalf("%s: invalid ids: %v", name, err)
		}
	}
	if len(adv.values) != 0 {
		t.Fatalf("metrics = %v", adv.values)
	}
}
