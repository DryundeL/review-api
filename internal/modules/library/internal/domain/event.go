package domain

import "time"

// mergeWindow is how long after its first change a user event absorbs further ones.
const mergeWindow = 10 * time.Minute

// Source tells who changed an entry. The migration also wrote "backfill" events.
type Source string

const (
	SourceUser   Source = "user"
	SourceReview Source = "review"
)

// Snapshot is the part of an entry that history records.
type Snapshot struct {
	Status   Status
	Progress *int
	Rating   *int
}

func (s State) Snapshot() Snapshot {
	return Snapshot{Status: s.Status, Progress: s.Progress, Rating: s.Rating}
}

func (s Snapshot) equal(o Snapshot) bool {
	return s.Status == o.Status && equalInt(s.Progress, o.Progress) && equalInt(s.Rating, o.Rating)
}

func equalInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Event is one history record.
type Event struct {
	ID         int64
	From       *Snapshot // nil when the event created the entry
	To         Snapshot
	Source     Source
	OccurredAt time.Time
}

type EventAction int

const (
	EventInsert EventAction = iota
	EventUpdate
	EventDelete
)

// MergeEvent decides how to record a change given the entry's latest event, which may be nil.
// Quick successive user changes become one event, and changes that cancel out leave none.
// OccurredAt stays at the first change, so steady tapping cannot stretch an event forever.
func MergeEvent(last *Event, from *Snapshot, to Snapshot, source Source, now time.Time) (EventAction, Event) {
	if last == nil || last.Source != SourceUser || source != SourceUser || now.Sub(last.OccurredAt) >= mergeWindow {
		return EventInsert, Event{From: from, To: to, Source: source, OccurredAt: now}
	}
	merged := *last
	merged.To = to
	if merged.From != nil && merged.From.equal(to) {
		return EventDelete, merged
	}
	return EventUpdate, merged
}
