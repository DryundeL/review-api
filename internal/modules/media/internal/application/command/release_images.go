package command

import (
	"context"

	"github.com/google/uuid"

	"review-api/internal/modules/media/contract"
	"review-api/internal/modules/media/internal/application/ports"
)

// ReleaseImagesHandler gives back images that lost a user. The worker removes them a day
// later unless something else still uses them.
type ReleaseImagesHandler struct {
	repo ports.ImageWriter
}

func NewReleaseImagesHandler(repo ports.ImageWriter) *ReleaseImagesHandler {
	return &ReleaseImagesHandler{repo: repo}
}

func (h *ReleaseImagesHandler) Handle(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error {
	if h == nil || h.repo == nil {
		return contract.ErrInvalid
	}
	if len(ids) == 0 {
		return nil
	}
	return h.repo.Release(ctx, ownerID, ids)
}
