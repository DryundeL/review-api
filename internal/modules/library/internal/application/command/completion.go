package command

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

// MarkHandler completes a work on behalf of source.
type MarkHandler struct {
	change *ChangeHandler
	source domain.Source
}

func NewMarkHandler(change *ChangeHandler, source domain.Source) *MarkHandler {
	return &MarkHandler{change: change, source: source}
}

// Handle marks the work as completed; repeating it keeps the first time.
func (h *MarkHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (time.Time, error) {
	if h == nil {
		return time.Time{}, contract.ErrInvalid
	}
	completed := domain.StatusCompleted
	state, err := h.change.Handle(ctx, userID, media, domain.Change{Status: &completed}, h.source)
	if err != nil {
		return time.Time{}, fmt.Errorf("mark completion: %w", err)
	}
	return *state.CompletedAt, nil
}

// UnmarkHandler serves clients that only know completed works: other entries are left alone.
type UnmarkHandler struct {
	repo ports.Writer
}

func NewUnmarkHandler(repo ports.Writer) *UnmarkHandler {
	return &UnmarkHandler{repo: repo}
}

func (h *UnmarkHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) error {
	if h == nil || h.repo == nil {
		return contract.ErrInvalid
	}
	item, err := domain.NewCompletion(userID, media)
	if err != nil {
		return err
	}
	if err := h.repo.DeleteCompleted(ctx, item); err != nil {
		return fmt.Errorf("unmark completion: %w", err)
	}
	return nil
}

// RemoveHandler deletes an entry in any status together with its history.
type RemoveHandler struct {
	repo ports.Writer
}

func NewRemoveHandler(repo ports.Writer) *RemoveHandler {
	return &RemoveHandler{repo: repo}
}

func (h *RemoveHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) error {
	if h == nil || h.repo == nil {
		return contract.ErrInvalid
	}
	item, err := domain.NewCompletion(userID, media)
	if err != nil {
		return err
	}
	if err := h.repo.Delete(ctx, item); err != nil {
		return fmt.Errorf("remove library entry: %w", err)
	}
	return nil
}
