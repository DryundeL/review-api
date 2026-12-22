package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/internal/domain"
	reviewscontract "review-api/internal/modules/reviews/contract"
)

// Writer stores entries and their history. Load, Insert, Update, LastEvent and SaveEvent
// require a transaction in ctx.
type Writer interface {
	// Load locks the entry for the rest of the transaction; nil means there is none.
	Load(ctx context.Context, key domain.Completion) (*domain.State, error)
	// Insert reports false when the entry already exists; it is then locked for Load.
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

// Entry is a library entry with what the catalog and the user's review add to it.
type Entry struct {
	Media catalogcontract.MediaObjectRef
	State domain.State
	// ProgressTotal is the catalog's number of episodes, chapters or pages; nil when unknown.
	ProgressTotal *int
	// Review is the user's published review of the work, if any.
	Review *reviewscontract.UserRating
}

// Filter selects a page of a library; an empty Status or Type matches everything.
type Filter struct {
	Status        domain.Status
	Type          string
	Limit, Offset int
}

type StatusCounts struct {
	Planned, InProgress, Completed, Dropped int64
}

type Page struct {
	Items []Entry
	Total int64
	// Counts respects the type filter but not the status one.
	Counts StatusCounts
}

// RatingReader is served by the reviews module.
type RatingReader interface {
	UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]reviewscontract.UserRating, error)
}

type Reader interface {
	// Entry returns nil when the user has no entry and ErrNotFound when there is no such work.
	Entry(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*Entry, error)
	// Library returns completed entries by completion date and any other selection by last change,
	// newest first.
	Library(ctx context.Context, userID uuid.UUID, filter Filter) (Page, error)
	// List returns a page of the user's completions, newest first, and the total for the filter.
	List(ctx context.Context, userID uuid.UUID, typeCode string, limit, offset int) ([]Item, int64, error)
	// Status returns when the user completed the work, or nil.
	Status(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error)
}
