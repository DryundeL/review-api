package consumer

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/gamification/internal/application/command"
	reviewscontract "review-api/internal/modules/reviews/contract"
)

type failingReviewLookup struct{ err error }

func (f failingReviewLookup) PublishedReviewRef(context.Context, uuid.UUID) (reviewscontract.ReviewRef, error) {
	return reviewscontract.ReviewRef{}, f.err
}

// An error keeps the event in the outbox, so only failures worth a retry may return one.
func TestVotedReviewLookupFailure(t *testing.T) {
	t.Parallel()
	payload := fmt.Appendf(nil, `{"reviewId":%q,"userId":%q,"isLike":"true"}`, uuid.New(), uuid.New())
	temporary := errors.New("connection reset")
	for name, tc := range map[string]struct{ lookup, want error }{
		"review is gone":    {fmt.Errorf("get review: %w", reviewscontract.ErrNotFound), nil},
		"temporary failure": {temporary, temporary},
	} {
		h := NewVotedHandler(command.NewGrantPointsHandler(nil, nil), nil, failingReviewLookup{tc.lookup}, PointsConfig{LikeReceived: 1})
		if err := h.Handle(context.Background(), "", payload); !errors.Is(err, tc.want) {
			t.Errorf("%s: err=%v want %v", name, err, tc.want)
		}
	}
}
