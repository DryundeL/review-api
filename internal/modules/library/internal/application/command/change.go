package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/platform/transaction"
)

// maxAttempts covers an entry created by a parallel request: the failed insert locks it, so the
// second attempt always finds it.
const maxAttempts = 2

var errContention = errors.New("library entry keeps changing")

// ChangeHandler creates or changes an entry and records the change in history.
type ChangeHandler struct {
	repo ports.Writer
	tx   transaction.Manager
	now  func() time.Time
}

func NewChangeHandler(repo ports.Writer, tx transaction.Manager, now func() time.Time) *ChangeHandler {
	return &ChangeHandler{repo: repo, tx: tx, now: now}
}

func (h *ChangeHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key, change domain.Change, source domain.Source) (domain.State, error) {
	if h == nil || h.repo == nil || h.tx == nil || h.now == nil {
		return domain.State{}, contract.ErrInvalid
	}
	key, err := domain.NewCompletion(userID, media)
	if err != nil {
		return domain.State{}, err
	}
	var state domain.State
	err = h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		for range maxAttempts {
			next, done, err := h.apply(txCtx, key, change, source)
			if err != nil {
				return err
			}
			if done {
				state = next
				return nil
			}
		}
		return errContention
	})
	if err != nil {
		return domain.State{}, fmt.Errorf("change library entry: %w", err)
	}
	return state, nil
}

// apply reports false when another request created the entry first and it must be loaded again.
func (h *ChangeHandler) apply(ctx context.Context, key domain.Completion, change domain.Change, source domain.Source) (domain.State, bool, error) {
	current, err := h.repo.Load(ctx, key)
	if err != nil {
		return domain.State{}, false, err
	}
	// The clock is read under the row lock, so history follows the order of changes.
	// PostgreSQL keeps microseconds; rounding here makes the result equal the stored value.
	now := h.now().UTC().Truncate(time.Microsecond)
	next, changed, err := domain.Apply(current, key.Media.Type, change, now)
	if err != nil {
		return domain.State{}, false, err
	}
	if !changed {
		return next, true, nil
	}
	// Without a locked entry any event found here belongs to a parallel request.
	var last *domain.Event
	if current != nil {
		if last, err = h.repo.LastEvent(ctx, key); err != nil {
			return domain.State{}, false, err
		}
	}
	action, event, next := domain.MergeEvent(last, current, next, source, now)
	if current == nil {
		inserted, err := h.repo.Insert(ctx, key, next)
		if err != nil || !inserted {
			return domain.State{}, false, err
		}
	} else if err := h.repo.Update(ctx, key, next); err != nil {
		return domain.State{}, false, err
	}
	if err := h.repo.SaveEvent(ctx, key, action, event); err != nil {
		return domain.State{}, false, err
	}
	return next, true, nil
}
