package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalog "review-api/internal/modules/catalog/contract"
)

type Entry struct {
	ID        uuid.UUID
	UpdatedAt time.Time
}

type MediaEntry struct {
	Key catalog.Key
	// UpdatedAt is nil for a work without published reviews: the catalog keeps no edit time.
	UpdatedAt *time.Time
}

type Reader interface {
	List(ctx context.Context, entity string, after uuid.UUID, limit int) ([]Entry, error)
	// ListMedia returns works with a published review or a description, ordered by (type, id) after the key.
	ListMedia(ctx context.Context, after catalog.Key, limit int) ([]MediaEntry, error)
}
