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
	From       *State // nil when the event created the entry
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

// MergeEvent decides how to record the change from current to next, given the entry's latest event.
// last and current are nil when there is none. Quick successive user changes become one event, and
// changes that cancel out leave none. OccurredAt stays at the first change, so steady tapping
// cannot stretch an event forever.
//
// The returned state is the one to save: when a merged change ends in the status it started from,
// the entry gets the dates it had then, so a slip in the status menu does not replace them.
func MergeEvent(last *Event, current *State, next State, source Source, now time.Time) (EventAction, Event, State) {
	to := next.Snapshot()
	if last == nil || last.Source != SourceUser || source != SourceUser || now.Sub(last.OccurredAt) >= mergeWindow {
		return EventInsert, Event{From: current, To: to, Source: source, OccurredAt: now}, next
	}
	merged := *last
	merged.To = to
	if merged.From == nil {
		if next.Status == StatusPlanned {
			next.StartedAt = nil
		}
		return EventUpdate, merged, next
	}
	if merged.From.Snapshot().equal(to) {
		return EventDelete, merged, *merged.From
	}
	if merged.From.Status == next.Status {
		next.StartedAt, next.CompletedAt = merged.From.StartedAt, merged.From.CompletedAt
	}
	return EventUpdate, merged, next
}
