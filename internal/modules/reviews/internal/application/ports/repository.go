package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
)

// Type is a review_types row returned to the API.
type Type struct {
	ImageURL  string
	Code      string
	Label     string
	LabelEn   string
	SortOrder int
	IsActive  bool
}

type Reader interface {
	List(ctx context.Context, activeOnly bool) ([]Type, error)
}

type Writer interface {
	Update(ctx context.Context, code string, label, labelEn *string, sortOrder *int, active *bool) (domain.ReviewType, error)
}

// MediaObjectRef is a compact catalog title embedded in review responses.
type MediaObjectRef struct {
	ID            uuid.UUID
	Title         string
	OriginalTitle string
	Type          string
	PosterURL     string
}

// AuthorRef is the review author (TG nick may be empty).
type AuthorRef struct {
	ID          uuid.UUID
	Username    string
	PhotoURL    string
	IsFollowing bool
	AvatarFrame string
	Backdrop    string
	Nameplate   string
	Badge       string
}

// Review is a read DTO for one review with counters.
// Lists omit Body and set HasSpoilers; Get fills Body. Rating is nil only in the author's own drafts.
// ViewerIsLike: true=like, false=dislike, nil=no vote / anonymous viewer.
type Review struct {
	ID                    uuid.UUID
	AuthorID              uuid.UUID
	Author                AuthorRef
	MediaObject           MediaObjectRef
	Title                 string
	Rating                *int16
	Status                string
	Body                  string
	HasSpoilers           bool
	HasUnpublishedChanges bool
	LikesCount            int64
	DislikesCount         int64
	ViewsCount            int64
	CommentsCount         int64
	ViewerIsLike          *bool
}

// EditorReview is the author's working version. Never cached or shown to others.
type EditorReview struct {
	ID                    uuid.UUID
	MediaObject           MediaObjectRef
	Status                string
	Title                 string
	Rating                *int16
	Body                  string
	Revision              int64
	HasUnpublishedChanges bool
	PublishedAt           *time.Time
}

// Reason is one active report_reasons row for the public catalog.
type Reason struct {
	Code      string
	Label     string
	LabelEn   string
	SortOrder int
}

// Report is a persisted review complaint.
type Report struct {
	ID         uuid.UUID
	ReviewID   uuid.UUID
	ReporterID uuid.UUID
	ReasonCode string
	CreatedAt  time.Time
}

// ReportedReview is a review with complaints, for the owner of the site.
type ReportedReview struct {
	ReviewID       uuid.UUID
	AuthorID       uuid.UUID
	Title          string
	Status         string
	ReportsCount   int
	Reasons        []string
	LastReportedAt time.Time
}

type ReportReader interface {
	// ReportedReviews returns reviews with complaints, the latest complaint first.
	ReportedReviews(ctx context.Context, limit int) ([]ReportedReview, error)
}

type ReasonReader interface {
	ListActive(ctx context.Context) ([]Reason, error)
	IsActive(ctx context.Context, code string) (bool, error)
}

type ReviewWriter interface {
	// Create reports false when the author already has a review of this media object.
	Create(ctx context.Context, item domain.Review) (bool, error)
	SaveDraft(ctx context.Context, item domain.Review) error
	Publish(ctx context.Context, item domain.Review) error
	Delete(ctx context.Context, id uuid.UUID) error
	Get(ctx context.Context, id uuid.UUID) (domain.Review, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Review, error)
	// GetForCounterUpdate locks the review for a writer that then bumps one of its counters.
	GetForCounterUpdate(ctx context.Context, id uuid.UUID) (domain.Review, error)
	UpsertVote(ctx context.Context, reviewID, userID uuid.UUID, isLike bool) error
	InsertView(ctx context.Context, reviewID, userID uuid.UUID) (inserted bool, err error)
	// InsertGuestView records the first view of a guest visitor and bumps the counter.
	InsertGuestView(ctx context.Context, reviewID, visitorID uuid.UUID) error
	InsertReport(ctx context.Context, report Report) error
	CountDistinctReporters(ctx context.Context, reviewID uuid.UUID) (int, error)
	Unpublish(ctx context.Context, reviewID uuid.UUID) error
}

type ReviewReader interface {
	TopByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID) ([]Review, error)
	Get(ctx context.Context, id, viewerID uuid.UUID) (Review, error)
	ListByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID, limit int) ([]Review, error)
	ListByAuthor(ctx context.Context, authorID, viewerID uuid.UUID, publishedOnly bool, limit int) ([]Review, error)
	Editor(ctx context.Context, id, authorID uuid.UUID) (EditorReview, error)
	EditorByMedia(ctx context.Context, authorID uuid.UUID, media catalogcontract.Key) (EditorReview, error)
}

// RatingReader aggregates published ratings of a work.
type RatingReader interface {
	MediaRating(ctx context.Context, media catalogcontract.Key) (contract.MediaRating, error)
	// UserMediaRatings returns the user's published ratings; works without one are absent.
	UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]contract.UserRating, error)
}

type Publisher interface {
	Publish(ctx context.Context, eventName, aggregateID string, payload any) error
}
