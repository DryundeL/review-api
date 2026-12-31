package domain

import (
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/lists/contract"
	"review-api/internal/pkg/profanity"
)

// MaxCommentLen matches the limit of review comments.
const MaxCommentLen = 2000

// Comment is a comment on a published result. ParentID is set for a reply.
type Comment struct {
	ID        uuid.UUID
	ResultID  uuid.UUID
	AuthorID  uuid.UUID
	ParentID  *uuid.UUID
	Body      string
	CreatedAt time.Time
	// EditedAt is the time of the last change of Body; nil if the comment was never edited.
	EditedAt *time.Time
}

// NewComment validates the body: trimmed, 1..MaxCommentLen code points, no control characters
// other than newlines and tabs.
func NewComment(id, resultID, authorID uuid.UUID, parentID *uuid.UUID, body string, now time.Time) (Comment, error) {
	if id == uuid.Nil || resultID == uuid.Nil || authorID == uuid.Nil {
		return Comment{}, contract.ErrInvalid
	}
	if parentID != nil && *parentID == uuid.Nil {
		return Comment{}, contract.Field("parentId", contract.ReasonInvalid)
	}
	clean, err := cleanField(body, MaxCommentLen, true, "body", -1)
	if err != nil {
		return Comment{}, err
	}
	if clean == "" {
		return Comment{}, contract.Field("body", contract.ReasonRequired)
	}
	if err := checkProfanity(clean); err != nil {
		return Comment{}, err
	}
	return Comment{
		ID: id, ResultID: resultID, AuthorID: authorID, ParentID: cloneID(parentID), Body: clean, CreatedAt: now.UTC(),
	}, nil
}

// Edit replaces the text on behalf of editorID, who must be the author, with the rules of
// NewComment. It reports whether the text changed: the same text keeps EditedAt as it is.
func (c *Comment) Edit(editorID uuid.UUID, body string, now time.Time) (bool, error) {
	if editorID == uuid.Nil || editorID != c.AuthorID {
		return false, contract.ErrForbidden
	}
	clean, err := cleanField(body, MaxCommentLen, true, "body", -1)
	if err != nil {
		return false, err
	}
	if clean == "" {
		return false, contract.Field("body", contract.ReasonRequired)
	}
	if clean == c.Body {
		return false, nil
	}
	if err := checkProfanity(clean); err != nil {
		return false, err
	}
	// Clocks of different instances may disagree; an edit is never earlier than the comment.
	now = now.UTC()
	if now.Before(c.CreatedAt) {
		now = c.CreatedAt
	}
	c.Body = clean
	c.EditedAt = &now
	return true, nil
}

func checkProfanity(body string) error {
	if word, found := profanity.Find(body); found {
		return contract.FieldError{Field: "body", Index: -1, Reason: contract.ReasonProfanity, Word: word}
	}
	return nil
}
