package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/internal/domain"
	catalogcontract "review-api/internal/modules/catalog/contract"
)

// Writer persists battles and votes. Methods run in the caller's transaction when the
// context carries one.
type Writer interface {
	// LockAuthor serializes quota checks of one author until the transaction ends.
	LockAuthor(ctx context.Context, authorID uuid.UUID) error
	// CountSince counts the author's battles created after since, deleted ones included.
	CountSince(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error)
	Insert(ctx context.Context, b domain.Battle) error
	// LockOpen locks a battle that is neither deleted nor hidden; contract.ErrNotFound otherwise.
	LockOpen(ctx context.Context, id uuid.UUID) (authorID uuid.UUID, err error)
	// SetVote stores or moves the user's vote and adjusts the counters. It requires LockOpen.
	// first reports that the user had no vote in this battle before; contract.ErrEnded after the end.
	SetVote(ctx context.Context, battleID, userID, optionID uuid.UUID) (first bool, err error)
	// SoftDelete deletes the author's battle; contract.ErrNotFound if it is missing or foreign.
	SoftDelete(ctx context.Context, id, authorID uuid.UUID) error
}

// Publisher stores an outbox event in the caller's transaction.
type Publisher interface {
	Publish(ctx context.Context, eventName, aggregateID string, payload any) error
}

type ModerationWriter interface {
	InsertReport(ctx context.Context, r Report) error
	// ResolveReport closes an open report; contract.ErrConflict if it is already closed.
	ResolveReport(ctx context.Context, id uuid.UUID) (Report, error)
	SetHidden(ctx context.Context, id uuid.UUID, hidden bool) error
}

// CatalogWork is what an option copies from the catalog.
type CatalogWork struct {
	Title     string
	PosterURL string // empty when the work has no poster
}

type Catalog interface {
	// Work returns contract.ErrNotFound for an unknown work.
	Work(ctx context.Context, key catalogcontract.Key) (CatalogWork, error)
}

type Image struct {
	URL       string
	SizeBytes int
}

type Images interface {
	// Attach marks the owner's upload as used; contract.ErrNotFound if it is missing or foreign.
	Attach(ctx context.Context, ownerID, id uuid.UUID) (Image, error)
}

// Ultimate tells whether a user has the paid subscription.
type Ultimate interface {
	IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error)
}

type ReportReasons interface {
	RequireActive(ctx context.Context, code string) error
}

type Author struct {
	ID          uuid.UUID
	Username    string
	PhotoURL    string
	AvatarFrame string
	Nameplate   string
	Badge       string
}

// OptionView carries VotesCount only when the viewer may see the results.
type OptionView struct {
	domain.Option
	VotesCount *int64
}

// BattleView is a battle as one viewer sees it.
type BattleView struct {
	ID             uuid.UUID
	Author         Author
	Question       string
	VotesCount     int64
	ViewerOptionID *uuid.UUID
	Hidden         bool // hidden by a moderator; only the author ever gets such a battle
	Options        []OptionView
	CreatedAt      time.Time
	EndsAt         *time.Time
	Ended          bool // by the clock of the database
}

type PageCursor struct {
	T  time.Time
	ID uuid.UUID
}

// ListQuery with a nil AuthorID lists the public section, otherwise one author's profile.
type ListQuery struct {
	AuthorID uuid.UUID
	ViewerID uuid.UUID // uuid.Nil for guests
	After    *PageCursor
	Limit    int
}

// Reader returns only battles the viewer may open: not deleted, and hidden ones to the author only.
type Reader interface {
	Battle(ctx context.Context, id, viewerID uuid.UUID) (BattleView, error)
	List(ctx context.Context, q ListQuery) ([]BattleView, error)
}

type ReportStatus string

const (
	ReportOpen     ReportStatus = "open"
	ReportResolved ReportStatus = "resolved"
)

type Report struct {
	ID         uuid.UUID
	BattleID   uuid.UUID
	ReporterID uuid.UUID
	ReasonCode string
	Status     ReportStatus
	CreatedAt  time.Time
	ResolvedAt *time.Time
}

// ReportCard is a report with what a moderator needs to decide.
type ReportCard struct {
	Report
	Question string
	AuthorID uuid.UUID
	Hidden   bool
	Deleted  bool
}

type ReportReader interface {
	OpenReports(ctx context.Context, after *PageCursor, limit int) ([]ReportCard, error)
}
