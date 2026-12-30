// Package domain holds the rules of battles: one question with 2-8 illustrated options.
package domain

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
)

const (
	// MaxTextLen bounds the question and option titles, in Unicode code points after trimming.
	MaxTextLen = 150
	MinOptions = 2
	MaxOptions = 8
	// FreeOptions is the limit without the paid subscription.
	FreeOptions = 4
	// MaxImageBytes caps an uploaded option image; the media module itself accepts larger files.
	MaxImageBytes = 100 * 1024
)

// Option is one answer. MediaObject is set for catalog works; ImageID for the author's uploads.
type Option struct {
	ID          uuid.UUID
	Title       string
	ImageURL    string
	ImageID     *uuid.UUID
	MediaObject *catalogcontract.Key
}

// Battle is immutable after creation: changing an option would reassign votes already given.
type Battle struct {
	ID        uuid.UUID
	AuthorID  uuid.UUID
	Question  string
	Options   []Option
	CreatedAt time.Time
	EndsAt    *time.Time // nil: the battle has no end
}

// New takes durationDays 0 for a battle without an end.
func New(id, authorID uuid.UUID, question string, options []Option, durationDays int, now time.Time) (Battle, error) {
	if id == uuid.Nil || authorID == uuid.Nil {
		return Battle{}, contract.ErrInvalid
	}
	question, reason := cleanText(question)
	if reason != "" {
		return Battle{}, contract.Field("question", reason)
	}
	if err := CheckOptionCount(len(options)); err != nil {
		return Battle{}, err
	}
	works := make(map[catalogcontract.Key]struct{}, len(options))
	clean := make([]Option, 0, len(options))
	for i, o := range options {
		if o.Title, reason = cleanText(o.Title); reason != "" {
			return Battle{}, contract.FieldAt("options.title", i, reason)
		}
		if o.ImageURL == "" {
			return Battle{}, contract.FieldAt("options.image", i, contract.ReasonRequired)
		}
		if o.MediaObject != nil {
			if _, ok := works[*o.MediaObject]; ok {
				return Battle{}, contract.FieldAt("options.mediaObjectId", i, contract.ReasonDuplicate)
			}
			works[*o.MediaObject] = struct{}{}
		}
		clean = append(clean, o)
	}
	b := Battle{ID: id, AuthorID: authorID, Question: question, Options: clean, CreatedAt: now.UTC()}
	if durationDays != 0 {
		if err := CheckDuration(durationDays); err != nil {
			return Battle{}, err
		}
		endsAt := b.CreatedAt.Add(time.Duration(durationDays) * 24 * time.Hour)
		b.EndsAt = &endsAt
	}
	return b, nil
}

// CheckDuration accepts the lengths of a battle offered to authors.
func CheckDuration(days int) error {
	switch days {
	case 1, 3, 7:
		return nil
	default:
		return contract.Field("durationDays", contract.ReasonInvalid)
	}
}

func CheckOptionCount(n int) error {
	switch {
	case n < MinOptions:
		return contract.Field("options", contract.ReasonTooFew)
	case n > MaxOptions:
		return contract.Field("options", contract.ReasonTooMany)
	default:
		return nil
	}
}

// cleanText trims a required single-line text and returns the reason it is rejected, if any.
func cleanText(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) {
		return "", contract.ReasonInvalid
	}
	if s == "" {
		return "", contract.ReasonRequired
	}
	if utf8.RuneCountInString(s) > MaxTextLen {
		return "", contract.ReasonTooLong
	}
	return s, ""
}
