package contract

// Outbox events of list results ("tops"). Unlisted results emit neither.
const (
	// EventResultPublished: a result became public. Payload: id, authorId, format.
	// It repeats when the author publishes the result again.
	EventResultPublished = "list_result.published"
	// EventResultVoted: a vote on a public result. Payload: resultId, authorId, userId, isLike.
	EventResultVoted = "list_result.voted"
)
