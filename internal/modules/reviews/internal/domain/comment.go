package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/contract"
)

type Comment struct {
	ID        uuid.UUID
	ReviewID  uuid.UUID
	AuthorID  uuid.UUID
	ParentID  *uuid.UUID
	Body      string
	CreatedAt time.Time
	// EditedAt is the time of the last change of Body; nil if the comment was never edited.
	EditedAt *time.Time
}

func NewComment(reviewID, authorID uuid.UUID, parentID *uuid.UUID, body string) (Comment, error) {
	if reviewID == uuid.Nil {
		return Comment{}, contract.FieldError{Field: "reviewId"}
	}
	if authorID == uuid.Nil {
		return Comment{}, contract.FieldError{Field: "authorId"}
	}
	if parentID != nil && *parentID == uuid.Nil {
		return Comment{}, contract.FieldError{Field: "parentId"}
	}
	body, err := cleanCommentBody(body)
	if err != nil {
		return Comment{}, err
	}
	if err := checkProfanity("body", body); err != nil {
		return Comment{}, err
	}
	if parentID != nil {
		p := *parentID
		parentID = &p
	}
	return Comment{ID: uuid.New(), ReviewID: reviewID, AuthorID: authorID, ParentID: parentID, Body: body, CreatedAt: time.Now().UTC()}, nil
}

// Edit replaces the text on behalf of editorID, who must be the author. It reports whether
// the text changed: the same text after trimming keeps the comment and EditedAt as they are.
func (c *Comment) Edit(editorID uuid.UUID, body string, now time.Time) (bool, error) {
	if editorID == uuid.Nil || editorID != c.AuthorID {
		return false, contract.ErrForbidden
	}
	body, err := cleanCommentBody(body)
	if err != nil {
		return false, err
	}
	if body == c.Body {
		return false, nil
	}
	if err := checkProfanity("body", body); err != nil {
		return false, err
	}
	// Clocks of different instances may disagree; an edit is never earlier than the comment.
	now = now.UTC()
	if now.Before(c.CreatedAt) {
		now = c.CreatedAt
	}
	c.Body = body
	c.EditedAt = &now
	return true, nil
}

func cleanCommentBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) || utf8.RuneCountInString(body) < 1 || utf8.RuneCountInString(body) > 2000 {
		return "", contract.FieldError{Field: "body"}
	}
	return body, nil
}
