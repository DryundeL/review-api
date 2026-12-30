package command

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

type SaveDraftHandler struct {
	repo     ports.ReviewWriter
	reader   ports.ReviewReader
	tx       transaction.Manager
	ultimate UltimateLookup
	photos   PhotoStore
}

func NewSaveDraftHandler(repo ports.ReviewWriter, reader ports.ReviewReader, tx transaction.Manager, ultimate UltimateLookup, photos PhotoStore) *SaveDraftHandler {
	return &SaveDraftHandler{repo: repo, reader: reader, tx: tx, ultimate: ultimate, photos: photos}
}

// Handle autosaves the working version. It never touches the public version and emits no events.
func (h *SaveDraftHandler) Handle(ctx context.Context, reviewID, authorID uuid.UUID, revision int64, draft domain.Draft) (ports.EditorReview, error) {
	if h == nil || h.repo == nil || h.reader == nil || h.tx == nil {
		return ports.EditorReview{}, contract.ErrInvalid
	}
	// asked before the transaction, so that one request does not hold two connections
	active, err := isUltimate(ctx, h.ultimate, authorID)
	if err != nil {
		return ports.EditorReview{}, fmt.Errorf("save review draft: %w", err)
	}
	err = h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		item, err := lockOwnReview(txCtx, h.repo, reviewID, authorID, revision)
		if err != nil {
			return err
		}
		draftPhotos, publicPhotos := domain.BodyPhotoIDs(item.Body), domain.BodyPhotoIDs(item.PublicBody)
		if !draft.PhotosShown && len(draftPhotos) > 0 && len(domain.BodyPhotoIDs(draft.Body)) == 0 {
			return contract.ErrOutdatedClient
		}
		draft.Photos, err = attachPhotos(txCtx, h.photos, authorID, draft.Body, active, slices.Concat(draftPhotos, publicPhotos))
		if err != nil {
			return err
		}
		if err := item.SaveDraft(draft, bodyLimit(active)); err != nil {
			return err
		}
		if err := h.repo.SaveDraft(txCtx, item); err != nil {
			return err
		}
		return releasePhotos(txCtx, h.photos, authorID, draftPhotos, slices.Concat(domain.BodyPhotoIDs(item.Body), publicPhotos))
	})
	if err != nil {
		return ports.EditorReview{}, fmt.Errorf("save review draft: %w", err)
	}
	return h.reader.Editor(ctx, reviewID, authorID)
}

// lockOwnReview locks the row and checks owner and expected revision. Foreign reviews are 404.
func lockOwnReview(ctx context.Context, repo ports.ReviewWriter, reviewID, authorID uuid.UUID, revision int64) (domain.Review, error) {
	item, err := repo.GetForUpdate(ctx, reviewID)
	if err != nil {
		return domain.Review{}, err
	}
	if item.AuthorID != authorID {
		return domain.Review{}, contract.ErrNotFound
	}
	if item.Revision != revision {
		return domain.Review{}, contract.ErrRevisionConflict
	}
	return item, nil
}
