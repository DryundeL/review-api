package contract

import "github.com/google/uuid"

// ReviewRef is a minimal published-review snapshot for other BCs.
type ReviewRef struct {
	ID       uuid.UUID
	AuthorID uuid.UUID
	Title    string
}

// MediaRating summarizes the published ratings of one work.
// Average is rounded to one decimal place and nil when Count is 0.
type MediaRating struct {
	Average *float64
	Count   int64
}
