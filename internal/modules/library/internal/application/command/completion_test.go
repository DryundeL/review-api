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
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

type noTx struct{ calls int }

func (n *noTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	n.calls++
	return fn(ctx)
}

// lostRace never manages to insert, as if another request created and removed the entry each time.
type lostRace struct {
	ports.Writer
	inserts int
}

func (*lostRace) Load(context.Context, domain.Completion) (*domain.State, error) { return nil, nil }

func (w *lostRace) Insert(context.Context, domain.Completion, domain.State) (bool, error) {
	w.inserts++
	return false, nil
}

func TestInvalidKeysNeverReachStorage(t *testing.T) {
	ctx := context.Background()
	tx := &noTx{}
	change := command.NewChangeHandler(&lostRace{}, tx, time.Now)
	planned := domain.StatusPlanned
	for name, key := range map[string]struct {
		user uuid.UUID
		work catalogcontract.Key
	}{
		"no user":      {uuid.Nil, catalogcontract.Key{Type: "book", ID: uuid.New()}},
		"unknown type": {uuid.New(), catalogcontract.Key{Type: "x", ID: uuid.New()}},
		"no work":      {uuid.New(), catalogcontract.Key{Type: "book"}},
	} {
		_, changeErr := change.Handle(ctx, key.user, key.work, domain.Change{Status: &planned}, domain.SourceUser)
		_, markErr := command.NewMarkHandler(change, domain.SourceUser).Handle(ctx, key.user, key.work)
		// The writer is nil: reaching it would panic.
		unmarkErr := command.NewUnmarkHandler(&lostRace{}).Handle(ctx, key.user, key.work)
		removeErr := command.NewRemoveHandler(&lostRace{}).Handle(ctx, key.user, key.work)
		for i, err := range []error{changeErr, markErr, unmarkErr, removeErr} {
			if !errors.Is(err, contract.ErrInvalid) {
				t.Errorf("%s, handler %d: %v", name, i, err)
			}
		}
	}
	if tx.calls != 0 {
		t.Fatalf("%d transactions for invalid input", tx.calls)
	}
}

func TestChangeGivesUpAfterThreeLostRaces(t *testing.T) {
	w := &lostRace{}
	planned := domain.StatusPlanned
	_, err := command.NewChangeHandler(w, &noTx{}, time.Now).Handle(context.Background(), uuid.New(),
		catalogcontract.Key{Type: "book", ID: uuid.New()}, domain.Change{Status: &planned}, domain.SourceUser)
	if err == nil || w.inserts != 3 {
		t.Fatalf("err %v after %d inserts", err, w.inserts)
	}
}
