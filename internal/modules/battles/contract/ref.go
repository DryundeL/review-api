package contract

import "github.com/google/uuid"

// BattleRef is a minimal snapshot of a public battle for other BCs. It has no votes per option.
type BattleRef struct {
	ID         uuid.UUID
	AuthorID   uuid.UUID
	Question   string
	VotesCount int
}
