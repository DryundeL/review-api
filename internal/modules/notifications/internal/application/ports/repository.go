package ports

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type PrefItem struct {
	Name    string
	Title   string
	Text    string
	TitleEn string
	TextEn  string
	Enabled bool
}

type PrefPatch struct {
	Name    string
	Enabled bool
}

type PrefRepository interface {
	EnsureDefaults(ctx context.Context, userID uuid.UUID) error
	List(ctx context.Context, userID uuid.UUID) ([]PrefItem, error)
	// Patch sets the given types; absent ones keep their value.
	Patch(ctx context.Context, userID uuid.UUID, enabled map[string]bool) error
	// TypeEnabled is false for an unknown type.
	TypeEnabled(ctx context.Context, userID uuid.UUID, name string) (bool, error)
}

// Notification is one card of the inbox. Texts are built from it on read, see domain.Body.
type Notification struct {
	ID       uuid.UUID
	UserID   uuid.UUID
	TypeName string
	// ActorID is the latest person; nil when the event is anonymous, has no other person or the
	// account is gone.
	ActorID *uuid.UUID
	// Subject is the title of the review, top or achievement, or the question of the battle.
	Subject string
	Excerpt string
	// Total is the number of people in the card, for battle votes the votes in the battle, for
	// achievements their number.
	Total int

	ReviewID        *uuid.UUID
	CommentID       *uuid.UUID
	ParentCommentID *uuid.UUID
	ResultID        *uuid.UUID
	BattleID        *uuid.UUID

	ReadAt *time.Time
	// CreatedAt is the time of the latest event in the card.
	CreatedAt time.Time
	// Actors are the latest people, newest first; filled by ListInbox only.
	Actors []Actor
}

type Actor struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	FirstName string    `json:"firstName"`
	PhotoURL  string    `json:"photoUrl"`
}

// Grouping tells how an event joins the unread card with the same key.
type Grouping struct {
	// Key is empty for events that always get their own card.
	Key string
	// ActorID is who caused the event, also when the card must not show it.
	ActorID uuid.UUID
	// OncePerActor drops the event when this person was already counted, in read cards too.
	OncePerActor bool
	// OnceKey is what OncePerActor counts the person under; empty means Key.
	OnceKey string
	// CountActors adds one to Total of the card; otherwise Total is replaced.
	CountActors bool
}

type InboxRepository interface {
	// Save adds a card or updates the unread one of the same group. It returns true only for a new
	// card; an event that was already saved changes nothing.
	Save(ctx context.Context, item Notification, group Grouping) (bool, error)
	ListInbox(ctx context.Context, userID uuid.UUID, limit, offset int) ([]Notification, error)
	UnreadCount(ctx context.Context, userID uuid.UUID) (int64, error)
	MarkRead(ctx context.Context, userID, id uuid.UUID) error
	MarkAllRead(ctx context.Context, userID uuid.UUID) error
}
