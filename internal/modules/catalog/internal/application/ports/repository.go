package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
)

type MediaObject struct {
	ID             uuid.UUID
	Title          string
	OriginalTitle  string
	Type           string
	Genres         []string
	Countries      []string
	Info           domain.Info
	PosterURL      string
	ExternalSource string
	ExternalID     string
	CreatedBy      *uuid.UUID
}

// MediaObjectDetail is a work with its rating summary (detail endpoint only).
type MediaObjectDetail struct {
	MediaObject
	Rating contract.Rating
}

// Ratings aggregates review ratings of a work; owned by the reviews module.
type Ratings interface {
	MediaRating(ctx context.Context, key contract.Key) (contract.Rating, error)
}

type Writer interface {
	Save(ctx context.Context, item domain.MediaObject) error
}

type Reader interface {
	Get(ctx context.Context, key contract.Key) (MediaObject, error)
	Search(ctx context.Context, query, typeCode string, limit int) ([]MediaObject, error)
}

type TypeChecker interface {
	RequireActive(ctx context.Context, codes []string) error
}

type Publisher interface {
	Publish(ctx context.Context, eventName, aggregateID string, payload any) error
}

// LinkReader finds titles a link may lead to.
type LinkReader interface {
	// ByExternal fails with contract.ErrNotFound when no title came from there.
	ByExternal(ctx context.Context, source, id string) (MediaObject, error)
	// SameName finds titles of the type called exactly like one of the two names.
	SameName(ctx context.Context, typeCode, title, original string, limit int) ([]MediaObject, error)
}

// AddingWriter saves the titles people add. The count is right only after the lock.
type AddingWriter interface {
	Writer
	LockAdder(ctx context.Context, userID uuid.UUID) error
	// AddedToday counts the titles the person added within the last 24 hours.
	AddedToday(ctx context.Context, userID uuid.UUID) (int, error)
}

// Source reads a title from the site a link leads to.
type Source interface {
	Fetch(ctx context.Context, link domain.SourceLink) (domain.Draft, error)
}

// Drafts keep what was read between the look-up and the adding. They may forget at any time.
type Drafts interface {
	Get(ctx context.Context, link domain.SourceLink) (domain.Draft, bool)
	Put(ctx context.Context, link domain.SourceLink, draft domain.Draft)
}

// LookupLimiter counts the titles read for a person.
type LookupLimiter interface {
	Allow(ctx context.Context, userID uuid.UUID) (bool, error)
}

// Ultimate tells whether a user has the paid subscription.
type Ultimate interface {
	IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error)
}

// Lookup is what a link leads to: a title of the catalog or one that can be added.
type Lookup struct {
	Existing  *MediaObject
	Candidate *domain.MediaObject
	Similar   []MediaObject
}

// AddedTitle is a title added by a person, as the owner sees it.
type AddedTitle struct {
	MediaObject
	AddedBy  uuid.UUID
	Username string // empty when the person has none
	AddedAt  time.Time
}

// AddedCursor is the last title of the previous page.
type AddedCursor struct {
	At time.Time
	ID uuid.UUID
}

type AddedReader interface {
	// Added lists the newest first; after is nil for the first page.
	Added(ctx context.Context, after *AddedCursor, limit int) ([]AddedTitle, error)
}

type AddedRemover interface {
	// DeleteAdded removes a title added by a person. It fails with contract.ErrNotFound for any
	// other and with contract.InUseError when people use it.
	DeleteAdded(ctx context.Context, key contract.Key, force bool) error
}
