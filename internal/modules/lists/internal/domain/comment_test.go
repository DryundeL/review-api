package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/lists/contract"
)

func TestCommentEdit(t *testing.T) {
	author := uuid.New()
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	newComment := func(t *testing.T) Comment {
		t.Helper()
		c, err := NewComment(uuid.New(), uuid.New(), author, nil, "Текст", created)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("changes text and marks edit", func(t *testing.T) {
		c := newComment(t)
		at := created.Add(time.Minute)
		changed, err := c.Edit(author, "  Новый текст 🙂 ", at)
		if err != nil || !changed || c.Body != "Новый текст 🙂" || c.EditedAt == nil || !c.EditedAt.Equal(at) {
			t.Fatalf("changed=%v err=%v comment=%+v", changed, err, c)
		}
	})
	t.Run("same text is not an edit", func(t *testing.T) {
		c := newComment(t)
		changed, err := c.Edit(author, " Текст ", created.Add(time.Minute))
		if err != nil || changed || c.EditedAt != nil {
			t.Fatalf("changed=%v err=%v comment=%+v", changed, err, c)
		}
	})
	t.Run("not earlier than creation", func(t *testing.T) {
		c := newComment(t)
		if _, err := c.Edit(author, "Другой", created.Add(-time.Hour)); err != nil || !c.EditedAt.Equal(created) {
			t.Fatalf("err=%v editedAt=%v", err, c.EditedAt)
		}
	})
	t.Run("only author", func(t *testing.T) {
		c := newComment(t)
		for _, editor := range []uuid.UUID{uuid.New(), uuid.Nil} {
			if _, err := c.Edit(editor, "Чужой", created); !errors.Is(err, contract.ErrForbidden) || c.Body != "Текст" {
				t.Fatalf("err=%v comment=%+v", err, c)
			}
		}
	})
	t.Run("invalid text keeps comment", func(t *testing.T) {
		for _, body := range []string{" ", strings.Repeat("я", MaxCommentLen+1), "a\x00b"} {
			c := newComment(t)
			var field contract.FieldError
			if _, err := c.Edit(author, body, created); !errors.As(err, &field) || field.Field != "body" || c.Body != "Текст" || c.EditedAt != nil {
				t.Fatalf("body=%q err=%v comment=%+v", body, err, c)
			}
		}
	})
}
