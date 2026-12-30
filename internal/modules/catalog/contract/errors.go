package contract

import "errors"

const EventCreated = "media_object.created"

var (
	ErrNotFound = errors.New("media object not found")
	ErrInvalid  = errors.New("invalid media object")
	// ErrSourceUnavailable: the site a title is read from did not answer as expected.
	ErrSourceUnavailable = errors.New("source unavailable")
	// ErrRateLimited: too many links looked up within an hour.
	ErrRateLimited = errors.New("too many look-ups")
	// ErrTitlesLimit: too many titles added within a day.
	ErrTitlesLimit = errors.New("too many added titles")
)

// Reasons to refuse a link to a title.
const (
	ReasonUltimateRequired = "ultimate_required"
	ReasonUnsupportedSite  = "unsupported_site"
	ReasonNotATitle        = "not_a_title"
	ReasonNotFound         = "not_found"
	ReasonUnsupportedKind  = "unsupported_kind"
	// ReasonUseShikimori: anime and manga are read from Shikimori, and its number is not known.
	ReasonUseShikimori = "use_shikimori"
	ReasonAdult        = "adult"
)

// What keeps a title from being removed.
const (
	UsedByReviews   = "reviews"
	UsedByLibraries = "libraries"
)

// InUseError: people already use the title.
type InUseError struct {
	By    string
	Count int
}

func (e InUseError) Error() string { return "media object is used by " + e.By }

// RefuseLink is the refusal of a link for one of the reasons above.
func RefuseLink(reason string) FieldError {
	return FieldError{Field: "url", Index: -1, Reason: reason}
}

// FieldError names the rejected field. The field is a fixed token, never raw input.
type FieldError struct {
	Field string
	Index int // set for batch import; -1 when not applicable
	// Reason is a fixed token; empty when the field alone says enough.
	Reason string
}

func (e FieldError) Error() string {
	if e.Field == "" {
		return ErrInvalid.Error()
	}
	return "invalid " + e.Field
}

func (e FieldError) Unwrap() error {
	return ErrInvalid
}
