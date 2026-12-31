package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/contract"
)

func TestNewCommentValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"trim", "  Привет 🙂  ", true},
		{"unicode boundary", strings.Repeat("🙂", 2000), true},
		{"too long", strings.Repeat("я", 2001), false},
		{"empty", " \n\t", false},
		{"invalid utf8", string([]byte{0xff}), false},
		{"nul", "a\x00b", false},
		{"obscene", "ну и хуйня", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewComment(uuid.New(), uuid.New(), nil, tc.body)
			if (err == nil) != tc.valid {
				t.Fatalf("comment=%+v err=%v", c, err)
			}
			if tc.valid && (c.Body != strings.TrimSpace(tc.body) || c.ID == uuid.Nil || c.CreatedAt.IsZero()) {
				t.Fatalf("comment=%+v", c)
			}
		})
	}
	id := uuid.New()
	zero := uuid.Nil
	for _, args := range []struct {
		review, author uuid.UUID
		parent         *uuid.UUID
	}{
		{uuid.Nil, id, nil}, {id, uuid.Nil, nil}, {id, id, &zero},
	} {
		if _, err := NewComment(args.review, args.author, args.parent, "text"); err == nil {
			t.Fatal("accepted nil ID")
		}
	}
}

func TestCommentEdit(t *testing.T) {
	author := uuid.New()
	newComment := func(t *testing.T) Comment {
		t.Helper()
		c, err := NewComment(uuid.New(), author, nil, "Текст")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("changes text and marks edit", func(t *testing.T) {
		c := newComment(t)
		now := c.CreatedAt.Add(time.Minute)
		changed, err := c.Edit(author, "  Новый текст 🙂 ", now)
		if err != nil || !changed || c.Body != "Новый текст 🙂" || c.EditedAt == nil || !c.EditedAt.Equal(now) {
			t.Fatalf("changed=%v err=%v comment=%+v", changed, err, c)
		}
	})
	t.Run("same text is not an edit", func(t *testing.T) {
		c := newComment(t)
		changed, err := c.Edit(author, " Текст\n", c.CreatedAt.Add(time.Minute))
		if err != nil || changed || c.EditedAt != nil {
			t.Fatalf("changed=%v err=%v comment=%+v", changed, err, c)
		}
	})
	t.Run("not earlier than creation", func(t *testing.T) {
		c := newComment(t)
		if _, err := c.Edit(author, "Другой", c.CreatedAt.Add(-time.Hour)); err != nil || !c.EditedAt.Equal(c.CreatedAt) {
			t.Fatalf("err=%v editedAt=%v createdAt=%v", err, c.EditedAt, c.CreatedAt)
		}
	})
	t.Run("only author", func(t *testing.T) {
		c := newComment(t)
		for _, editor := range []uuid.UUID{uuid.New(), uuid.Nil} {
			if _, err := c.Edit(editor, "Чужой", time.Now()); !errors.Is(err, contract.ErrForbidden) || c.Body != "Текст" {
				t.Fatalf("err=%v comment=%+v", err, c)
			}
		}
	})
	t.Run("invalid text keeps comment", func(t *testing.T) {
		for _, body := range []string{" ", strings.Repeat("я", 2001), "a\x00b", string([]byte{0xff})} {
			c := newComment(t)
			var field contract.FieldError
			if _, err := c.Edit(author, body, time.Now()); !errors.As(err, &field) || field.Field != "body" || c.Body != "Текст" || c.EditedAt != nil {
				t.Fatalf("body=%q err=%v comment=%+v", body, err, c)
			}
		}
	})
}

func TestCommentProfanity(t *testing.T) {
	const obscene = "Ну и Хуйня"
	author := uuid.New()
	check := func(t *testing.T, err error) {
		t.Helper()
		var field contract.FieldError
		if !errors.As(err, &field) || field.Field != "body" || field.Reason != ReasonProfanity || field.Word != "Хуйня" {
			t.Fatalf("err=%+v", err)
		}
		if strings.Contains(err.Error(), "Хуйня") {
			t.Fatalf("the word is in the error text: %q", err)
		}
	}
	_, err := NewComment(uuid.New(), author, nil, obscene)
	check(t, err)

	c, err := NewComment(uuid.New(), author, nil, "Текст")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Edit(author, obscene, time.Now())
	check(t, err)
	if c.Body != "Текст" || c.EditedAt != nil {
		t.Fatalf("refused edit changed the comment: %+v", c)
	}
}

func TestOldObsceneComment(t *testing.T) {
	c := Comment{ID: uuid.New(), ReviewID: uuid.New(), AuthorID: uuid.New(), Body: "Хуйня", CreatedAt: time.Now()}
	if changed, err := c.Edit(c.AuthorID, " Хуйня ", time.Now()); err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
}
