package ports

import (
	"context"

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
