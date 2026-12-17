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

type MarkHandler struct {
	repo ports.Writer
}

func NewMarkHandler(repo ports.Writer) *MarkHandler {
	return &MarkHandler{repo: repo}
}

// Handle marks the work as completed; repeating it keeps the first time.
func (h *MarkHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (time.Time, error) {
	if h == nil || h.repo == nil {
		return time.Time{}, contract.ErrInvalid
	}
	item, err := domain.NewCompletion(userID, media)
	if err != nil {
		return time.Time{}, err
	}
	at, err := h.repo.Mark(ctx, item)
	if err != nil {
		return time.Time{}, fmt.Errorf("mark completion: %w", err)
	}
	return at, nil
}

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
	if err := h.repo.Unmark(ctx, item); err != nil {
		return fmt.Errorf("unmark completion: %w", err)
	}
	return nil
}
