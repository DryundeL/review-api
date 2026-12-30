package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

type DeleteReviewHandler struct {
	repo   ports.ReviewWriter
	tx     transaction.Manager
	photos PhotoStore
}

func NewDeleteReviewHandler(repo ports.ReviewWriter, tx transaction.Manager, photos PhotoStore) *DeleteReviewHandler {
	return &DeleteReviewHandler{repo: repo, tx: tx, photos: photos}
}

func (h *DeleteReviewHandler) Handle(ctx context.Context, reviewID, authorID uuid.UUID) error {
	if h == nil || h.repo == nil || h.tx == nil {
		return contract.ErrInvalid
	}
	if reviewID == uuid.Nil || authorID == uuid.Nil {
		return contract.ErrInvalid
	}
	return h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		item, err := h.repo.GetForUpdate(ctx, reviewID)
		if err != nil {
			return err
		}
		if item.AuthorID != authorID {
			return contract.ErrForbidden
		}
		if err := h.repo.Delete(ctx, reviewID); err != nil {
			return fmt.Errorf("delete review: %w", err)
		}
		return releasePhotos(ctx, h.photos, authorID, domain.BodyPhotoIDs(item.Body+item.PublicBody), nil)
	})
}
