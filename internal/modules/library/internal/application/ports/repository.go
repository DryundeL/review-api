package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/internal/domain"
)

// Writer stores entries and their history. Load, Insert, Update, LastEvent and SaveEvent
// require a transaction in ctx.
type Writer interface {
	// Load locks the entry for the rest of the transaction; nil means there is none.
	Load(ctx context.Context, key domain.Completion) (*domain.State, error)
	// Insert reports false when the entry already exists.
	Insert(ctx context.Context, key domain.Completion, state domain.State) (bool, error)
	Update(ctx context.Context, key domain.Completion, state domain.State) error
	// LastEvent returns the entry's latest history record, or nil.
	LastEvent(ctx context.Context, key domain.Completion) (*domain.Event, error)
	SaveEvent(ctx context.Context, key domain.Completion, action domain.EventAction, event domain.Event) error
	// Delete removes the entry and its history; an absent one is not an error.
	Delete(ctx context.Context, key domain.Completion) error
	// DeleteCompleted is Delete limited to completed entries.
	DeleteCompleted(ctx context.Context, key domain.Completion) error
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
