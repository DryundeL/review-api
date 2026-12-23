package ports

import (
	"context"

	"github.com/google/uuid"
)

// Listed is a work of the catalog pages.
type Listed struct {
	Type   string
	ID     uuid.UUID
	Genres []string
}

type Work struct {
	ID            uuid.UUID
	Type          string
	Title         string
	OriginalTitle string
	PosterURL     string
	ReleaseYear   *int
	// Average is nil for a work without published reviews.
	Average *float64
}

type Reader interface {
	// Listed returns every listed work in the order of the pages.
	Listed(ctx context.Context) ([]Listed, error)
	// Works returns the works of a type in the order of ids; missing ones are skipped.
	Works(ctx context.Context, typeCode string, ids []uuid.UUID) ([]Work, error)
}
