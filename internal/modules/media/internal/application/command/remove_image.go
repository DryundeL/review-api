package command

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"review-api/internal/modules/media/contract"
	"review-api/internal/modules/media/internal/application/ports"
	"review-api/internal/platform/transaction"
)

// RemoveImageHandler takes an image down by admin request. The row stays, so the image
// cannot be attached again; a repeated removal is harmless.
type RemoveImageHandler struct {
	repo  ports.ImageWriter
	files ports.FileStore
	tx    transaction.Manager
}

func NewRemoveImageHandler(repo ports.ImageWriter, files ports.FileStore, tx transaction.Manager) *RemoveImageHandler {
	return &RemoveImageHandler{repo: repo, files: files, tx: tx}
}

func (h *RemoveImageHandler) Handle(ctx context.Context, id uuid.UUID) error {
	if h == nil || h.repo == nil || h.files == nil || h.tx == nil {
		return contract.ErrInvalid
	}
	err := h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		key, err := h.repo.MarkRemoved(txCtx, id)
		if err != nil {
			return err
		}
		return h.files.Delete(txCtx, key)
	})
	if err != nil {
		return fmt.Errorf("remove image: %w", err)
	}
	slog.InfoContext(ctx, "admin action", "action", "media.remove_image", "target", "image", "id", id)
	return nil
}
