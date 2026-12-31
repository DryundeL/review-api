package domain

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/pkg/profanity"
)

const (
	maxReviewTitleLen = 256
	minRating         = 1
	maxRating         = 10
)

// Body text limits: what an author may write, and what an Ultimate subscriber may.
const (
	MaxBodyLen         = 20000
	MaxUltimateBodyLen = 50000
)

const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// Stable 422 reasons returned to the client.
const (
	ReasonRequired = "required"
	ReasonTooLong  = "too_long"
	ReasonInvalid  = "invalid"

	ReasonTooManyPhotos    = "too_many_photos"
	ReasonPhotoNotFound    = "photo_not_found"
	ReasonUltimateRequired = "ultimate_required"

	ReasonProfanity = "profanity"
)

// Review is the write-side aggregate. Title, Rating and Body are the working version;
// PublicBody is the text that readers see.
type Review struct {
	ID                uuid.UUID
	AuthorID          uuid.UUID
	MediaObject       catalogcontract.Key
	Status            string
	Title             string
	Rating            *int16
	Body              string
	PublicBody        string
	Revision          int64
	PublishedRevision *int64
}

// Draft is editor input; every field is optional until publication.
type Draft struct {
	Title  string
	Rating *int16
	Body   string
	// Photos are the uploaded images the text may show.
	Photos map[uuid.UUID]Photo
	// PhotosShown tells that the author's app can show photos: without it their absence is not a wish.
	PhotosShown bool
}

func NewReview(authorID uuid.UUID, media catalogcontract.Key, draft Draft, maxBody int) (Review, error) {
	if authorID == uuid.Nil {
		return Review{}, contract.FieldError{Field: "authorId"}
	}
	if err := ValidateMedia(media); err != nil {
		return Review{}, err
	}
	item := Review{
		ID:          uuid.New(),
		AuthorID:    authorID,
		MediaObject: media,
		Status:      StatusDraft,
	}
	if err := item.apply(draft, maxBody); err != nil {
		return Review{}, err
	}
	item.Revision = 1
	return item, nil
}

// ValidateMedia rejects a key that cannot address a catalog work.
func ValidateMedia(media catalogcontract.Key) error {
	if !catalogcontract.IsType(media.Type) {
		return contract.FieldError{Field: "mediaObjectType"}
	}
	if media.ID == uuid.Nil {
		return contract.FieldError{Field: "mediaObjectId"}
	}
	return nil
}

// SaveDraft replaces the working version and bumps the revision. The public version is untouched.
func (r *Review) SaveDraft(draft Draft, maxBody int) error {
	if r == nil {
		return contract.ErrInvalid
	}
	if err := r.apply(draft, maxBody); err != nil {
		return err
	}
	r.Revision++
	return nil
}

// Publish makes the current working revision public. It reports false when it is already public.
func (r *Review) Publish() (bool, error) {
	if r == nil {
		return false, contract.ErrInvalid
	}
	if r.Status == StatusPublished && r.PublishedRevision != nil && *r.PublishedRevision == r.Revision {
		return false, nil
	}
	if r.Rating == nil {
		return false, contract.FieldError{Field: "rating", Reason: ReasonRequired}
	}
	// the author's own limit and the photos were checked on save, so a long draft outlives the subscription
	_, photos := bodyPhotos(r.Body)
	_, hasText, err := parseBody(r.Body, MaxUltimateBodyLen, photos)
	if err != nil {
		return false, err
	}
	if !hasText {
		return false, contract.FieldError{Field: "body", Reason: ReasonRequired}
	}
	if err := checkProfanity("title", r.Title); err != nil {
		return false, err
	}
	if err := checkProfanity("body", plainText(r.Body)); err != nil {
		return false, err
	}
	rev := r.Revision
	r.PublishedRevision = &rev
	r.Status = StatusPublished
	r.PublicBody = r.Body
	return true, nil
}

func (r *Review) apply(draft Draft, maxBody int) error {
	title, err := parseReviewTitle(draft.Title)
	if err != nil {
		return err
	}
	if draft.Rating != nil && (*draft.Rating < minRating || *draft.Rating > maxRating) {
		return contract.FieldError{Field: "rating", Reason: ReasonInvalid}
	}
	body, _, err := parseBody(draft.Body, maxBody, draft.Photos)
	if err != nil {
		return err
	}
	// the media object is fixed after create
	r.Title = title
	r.Rating = draft.Rating
	r.Body = body
	return nil
}

// checkProfanity is only for texts that become public: drafts are saved with any words.
func checkProfanity(field, text string) error {
	if word, found := profanity.Find(text); found {
		return contract.FieldError{Field: field, Reason: ReasonProfanity, Word: word}
	}
	return nil
}

func parseReviewTitle(value string) (string, error) {
	value = strings.TrimSpace(strings.Map(dropControl, value))
	if strings.ContainsAny(value, "<>") {
		return "", contract.FieldError{Field: "title", Reason: ReasonInvalid}
	}
	if utf8.RuneCountInString(value) > maxReviewTitleLen {
		return "", contract.FieldError{Field: "title", Reason: ReasonTooLong}
	}
	return value, nil
}
