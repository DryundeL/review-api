package contract

// Outbox events of battles.
const (
	// EventPublished: a battle was created. Payload: id, authorId.
	EventPublished = "battle.published"
	// EventVoted: a user's first vote in a battle; changing the vote emits nothing.
	// Payload: battleId, authorId, userId.
	EventVoted = "battle.voted"
)
