package command

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/contract"
	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
)

type UpdatePrefsHandler struct {
	repo ports.PrefRepository
}

func NewUpdatePrefsHandler(repo ports.PrefRepository) *UpdatePrefsHandler {
	return &UpdatePrefsHandler{repo: repo}
}

func (h *UpdatePrefsHandler) Handle(ctx context.Context, userID uuid.UUID, items []ports.PrefPatch) ([]ports.PrefItem, error) {
	if userID == uuid.Nil {
		return nil, contract.ErrNotFound
	}
	if len(items) == 0 {
		return nil, contract.FieldError{Field: "items"}
	}
	enabled := make(map[string]bool, len(items))
	for _, item := range items {
		if _, dup := enabled[item.Name]; dup || !slices.Contains(domain.Types, item.Name) {
			return nil, contract.FieldError{Field: "name"}
		}
		enabled[item.Name] = item.Enabled
	}
	if err := h.repo.EnsureDefaults(ctx, userID); err != nil {
		return nil, fmt.Errorf("update prefs: %w", err)
	}
	if err := h.repo.Patch(ctx, userID, enabled); err != nil {
		return nil, fmt.Errorf("update prefs: %w", err)
	}
	return h.repo.List(ctx, userID)
}
