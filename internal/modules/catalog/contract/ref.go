package contract

import "github.com/google/uuid"

// MediaObjectRef is the catalog snapshot other modules copy into their own data.
type MediaObjectRef struct {
	ID            uuid.UUID
	Type          string
	Title         string
	OriginalTitle string
	PosterURL     string // empty when the work has no poster
}

// Rating is the published rating summary of a work; Average is nil when Count is 0.
type Rating struct {
	Average *float64
	Count   int64
}
