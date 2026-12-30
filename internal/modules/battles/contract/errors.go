package contract

import (
	"errors"
	"strconv"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid")
	// ErrConflict: the report is already resolved.
	ErrConflict = errors.New("conflict")
	// ErrForbidden: the action is not allowed to this user, e.g. reporting one's own battle.
	ErrForbidden = errors.New("forbidden")
	// ErrAlreadyReported: the reporter already has an open report on this battle.
	ErrAlreadyReported = errors.New("already reported")
	// ErrQuotaExceeded: the author reached the daily limit of battles.
	ErrQuotaExceeded = errors.New("quota exceeded")
	// ErrEnded: the battle no longer takes votes.
	ErrEnded = errors.New("battle ended")
)

// Stable reasons for FieldError. They are part of the API contract.
const (
	ReasonRequired  = "required"
	ReasonTooLong   = "too_long"
	ReasonTooFew    = "too_few"
	ReasonTooMany   = "too_many"
	ReasonTooLarge  = "too_large"
	ReasonDuplicate = "duplicate"
	ReasonInvalid   = "invalid"
	// ReasonUltimateRequired: the value is allowed only with the paid subscription.
	ReasonUltimateRequired = "ultimate_required"
)

// FieldError names the rejected field, an optional index in a collection (-1 if none)
// and a stable reason. All parts are fixed tokens or numbers, never raw input.
type FieldError struct {
	Field  string
	Index  int
	Reason string
}

func Field(field, reason string) FieldError {
	return FieldError{Field: field, Index: -1, Reason: reason}
}

func FieldAt(field string, index int, reason string) FieldError {
	return FieldError{Field: field, Index: index, Reason: reason}
}

func (e FieldError) Error() string {
	if e.Index >= 0 {
		return "invalid " + e.Field + "[" + strconv.Itoa(e.Index) + "]"
	}
	return "invalid " + e.Field
}

func (e FieldError) Unwrap() error {
	return ErrInvalid
}
