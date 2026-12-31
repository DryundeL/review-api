package contract

import "errors"

var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrAlreadyReported = errors.New("already reported")
	ErrInvalid         = errors.New("invalid")
	ErrForbidden       = errors.New("forbidden")
	// ErrRevisionConflict: the expected revision is no longer current.
	ErrRevisionConflict = errors.New("revision conflict")
	// ErrOutdatedClient: the client cannot show photos and would drop them from the text.
	ErrOutdatedClient = errors.New("outdated client")
)

// FieldError names the rejected field and an optional stable reason. Both are fixed tokens, never raw input.
type FieldError struct {
	Field  string
	Reason string
	// Word is the refused fragment of the author's own text. It is only for the answer to the author
	// and never a part of Error, which may be logged.
	Word string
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
