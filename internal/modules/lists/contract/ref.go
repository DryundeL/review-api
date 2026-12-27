package contract

import "github.com/google/uuid"

// ResultRef is a minimal snapshot of a public list result ("top") for other BCs.
type ResultRef struct {
	ID       uuid.UUID
	AuthorID uuid.UUID
	Title    string
}
