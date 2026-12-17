package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/internal/domain"
)

type Writer interface {
	// Mark stores the completion and returns when it was first recorded.
	Mark(ctx context.Context, item domain.Completion) (time.Time, error)
	// Unmark removes the completion; an absent one is not an error.
	Unmark(ctx context.Context, item domain.Completion) error
}

// Item is one row of a user's completions tab.
type Item struct {
	Media       catalogcontract.MediaObjectRef
	CompletedAt time.Time
}

type Reader interface {
	// List returns a page of the user's completions, newest first, and the total for the filter.
	List(ctx context.Context, userID uuid.UUID, typeCode string, limit, offset int) ([]Item, int64, error)
	// Status returns when the user completed the work, or nil.
	Status(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error)
}
