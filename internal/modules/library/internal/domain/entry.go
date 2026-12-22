package domain

import (
	"time"

	"review-api/internal/modules/library/contract"
)

const (
	maxProgress = 100_000
	minRating   = 1
	maxRating   = 10
)

type Status string

const (
	StatusPlanned    Status = "planned"
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
	StatusDropped    Status = "dropped"
)

func ParseStatus(raw string) (Status, error) {
	switch s := Status(raw); s {
	case StatusPlanned, StatusInProgress, StatusCompleted, StatusDropped:
		return s, nil
	default:
		return "", contract.FieldError{Field: "status"}
	}
}

// Unit is what progress counts; it follows from the type of the work.
type Unit string

const (
	UnitNone     Unit = ""
	UnitEpisodes Unit = "episodes"
	UnitChapters Unit = "chapters"
	UnitPages    Unit = "pages"
)

func UnitFor(mediaType string) Unit {
	switch mediaType {
	case "series", "dorama", "anime_series", "cartoon_series":
		return UnitEpisodes
	case "manga", "manhwa", "manhua", "comic", "light_novel":
		return UnitChapters
	case "book":
		return UnitPages
	default:
		return UnitNone
	}
}

// OptionalInt tells an omitted value (Set is false) from a cleared one (Set with nil Value).
type OptionalInt struct {
	Set   bool
	Value *int
}

// Change lists the fields a request touches; the others keep their values.
type Change struct {
	Status   *Status
	Progress OptionalInt
	Rating   OptionalInt
}

// State is a library entry without its key.
type State struct {
	Status      Status
	Progress    *int
	Rating      *int
	StartedAt   *time.Time
	CompletedAt *time.Time
	UpdatedAt   time.Time
}

// Apply returns the state after change and whether anything changed. current is nil for a new
// entry and is never modified.
func Apply(current *State, mediaType string, change Change, now time.Time) (State, bool, error) {
	if err := change.validate(mediaType); err != nil {
		return State{}, false, err
	}
	var next State
	if current != nil {
		next = *current
	}
	if change.Progress.Set {
		next.Progress = change.Progress.Value
	}
	if change.Rating.Set {
		next.Rating = change.Rating.Value
	}
	advanced := change.Progress.Value != nil && *change.Progress.Value > 0
	switch {
	case change.Status != nil:
		next.Status = *change.Status
	case advanced && (current == nil || current.Status == StatusPlanned):
		next.Status = StatusInProgress
	case current == nil:
		return State{}, false, contract.FieldError{Field: "status"}
	}
	if current != nil && current.Snapshot().equal(next.Snapshot()) {
		return *current, false, nil
	}

	if next.Status == StatusInProgress && next.StartedAt == nil {
		next.StartedAt = &now
	}
	if next.Status != StatusCompleted {
		next.CompletedAt = nil
	} else if next.CompletedAt == nil {
		next.CompletedAt = &now
	}
	next.UpdatedAt = now
	return next, true, nil
}

func (c Change) validate(mediaType string) error {
	if c.Status == nil && !c.Progress.Set && !c.Rating.Set {
		return contract.FieldError{Field: "body"}
	}
	if c.Status != nil {
		if _, err := ParseStatus(string(*c.Status)); err != nil {
			return err
		}
	}
	if c.Progress.Set && UnitFor(mediaType) == UnitNone {
		return contract.FieldError{Field: "progress"}
	}
	if v := c.Progress.Value; v != nil && (*v < 0 || *v > maxProgress) {
		return contract.FieldError{Field: "progress"}
	}
	if v := c.Rating.Value; v != nil && (*v < minRating || *v > maxRating) {
		return contract.FieldError{Field: "rating"}
	}
	return nil
}
