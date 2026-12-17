package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/command"
	"review-api/internal/modules/library/internal/domain"
)

type fakeWriter struct {
	marked   []domain.Completion
	unmarked []domain.Completion
	at       time.Time
	err      error
}

func (f *fakeWriter) Mark(_ context.Context, c domain.Completion) (time.Time, error) {
	f.marked = append(f.marked, c)
	return f.at, f.err
}

func (f *fakeWriter) Unmark(_ context.Context, c domain.Completion) error {
	f.unmarked = append(f.unmarked, c)
	return f.err
}

func TestMarkReturnsStoredTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	w := &fakeWriter{at: at}
	user, media := uuid.New(), catalogcontract.Key{Type: "book", ID: uuid.New()}
	got, err := command.NewMarkHandler(w).Handle(context.Background(), user, media)
	if err != nil || !got.Equal(at) {
		t.Fatalf("got %v, %v", got, err)
	}
	if len(w.marked) != 1 || w.marked[0].UserID != user || w.marked[0].Media != media {
		t.Fatalf("writer got %+v", w.marked)
	}
}

func TestMarkRejectsInvalidInputWithoutWriting(t *testing.T) {
	w := &fakeWriter{}
	_, err := command.NewMarkHandler(w).Handle(context.Background(), uuid.Nil, catalogcontract.Key{Type: "book", ID: uuid.New()})
	if !errors.Is(err, contract.ErrInvalid) || len(w.marked) != 0 {
		t.Fatalf("got %v, writes %d", err, len(w.marked))
	}
}

func TestMarkPassesNotFound(t *testing.T) {
	w := &fakeWriter{err: contract.ErrNotFound}
	_, err := command.NewMarkHandler(w).Handle(context.Background(), uuid.New(), catalogcontract.Key{Type: "book", ID: uuid.New()})
	if !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestUnmark(t *testing.T) {
	w := &fakeWriter{}
	user, media := uuid.New(), catalogcontract.Key{Type: "movie", ID: uuid.New()}
	if err := command.NewUnmarkHandler(w).Handle(context.Background(), user, media); err != nil {
		t.Fatal(err)
	}
	if len(w.unmarked) != 1 || w.unmarked[0].Media != media {
		t.Fatalf("writer got %+v", w.unmarked)
	}
	if err := command.NewUnmarkHandler(w).Handle(context.Background(), user, catalogcontract.Key{Type: "x", ID: uuid.New()}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}
