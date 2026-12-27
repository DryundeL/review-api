package consumer

import (
	"context"
	"fmt"
	"maps"
	"testing"

	"github.com/google/uuid"
)

func TestBattleEvents(t *testing.T) {
	t.Parallel()
	battle, author, voter := uuid.New(), uuid.New(), uuid.New()
	published := fmt.Sprintf(`{"id":%q,"authorId":%q}`, battle, author)
	voted := func(user uuid.UUID) string {
		return fmt.Sprintf(`{"battleId":%q,"authorId":%q,"userId":%q}`, battle, author, user)
	}
	type handler interface {
		Handle(ctx context.Context, eventName string, payload []byte) error
	}
	for name, tc := range map[string]struct {
		handler func(MetricAdvancer) handler
		payload string
		want    map[string]int
	}{
		"published": {
			func(a MetricAdvancer) handler { return NewBattlePublishedHandler(a) }, published,
			map[string]int{"battles_published:" + author.String(): 1},
		},
		"voted": {
			func(a MetricAdvancer) handler { return NewBattleVotedHandler(a) }, voted(voter),
			map[string]int{"battle_votes_given:" + voter.String(): 1, "battle_votes_received:" + author.String(): 1},
		},
		"own vote": {
			func(a MetricAdvancer) handler { return NewBattleVotedHandler(a) }, voted(author), map[string]int{},
		},
	} {
		adv := newFakeAdvancer()
		h := tc.handler(adv)
		// The second delivery must change nothing.
		for range 2 {
			if err := h.Handle(context.Background(), "", []byte(tc.payload)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if !maps.Equal(adv.values, tc.want) {
			t.Fatalf("%s: %v, want %v", name, adv.values, tc.want)
		}
		if err := h.Handle(context.Background(), "", []byte(`{`)); err == nil {
			t.Fatalf("%s: malformed payload accepted", name)
		}
		if err := h.Handle(context.Background(), "", []byte(`{"id":"x","battleId":"x","authorId":"x","userId":"x"}`)); err != nil {
			t.Fatalf("%s: invalid ids: %v", name, err)
		}
	}
}
