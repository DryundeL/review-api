package command

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

type CreateReviewHandler struct {
	repo     ports.ReviewWriter
	reader   ports.ReviewReader
	tx       transaction.Manager
	ultimate UltimateLookup
	photos   PhotoStore
}

func NewCreateReviewHandler(repo ports.ReviewWriter, reader ports.ReviewReader, tx transaction.Manager, ultimate UltimateLookup, photos PhotoStore) *CreateReviewHandler {
	return &CreateReviewHandler{repo: repo, reader: reader, tx: tx, ultimate: ultimate, photos: photos}
}

// errReviewExists rolls the creation back; it never leaves the handler.
var errReviewExists = errors.New("review exists")

// Handle creates a draft on the first edit. If the author already has a review of this
// media object (another tab, retry), it returns that review untouched and created=false.
func (h *CreateReviewHandler) Handle(ctx context.Context, authorID uuid.UUID, media catalogcontract.Key, draft domain.Draft) (ports.EditorReview, bool, error) {
	if h == nil || h.repo == nil || h.reader == nil || h.tx == nil {
		return ports.EditorReview{}, false, contract.ErrInvalid
	}
	// asked before the transaction, so that one request does not hold two connections
	active, err := isUltimate(ctx, h.ultimate, authorID)
	if err != nil {
		return ports.EditorReview{}, false, fmt.Errorf("create review: %w", err)
	}
	err = h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		var err error
		if draft.Photos, err = attachPhotos(txCtx, h.photos, authorID, draft.Body, active, nil); err != nil {
			return err
		}
		item, err := domain.NewReview(authorID, media, draft, bodyLimit(active))
		if err != nil {
			return err
		}
		created, err := h.repo.Create(txCtx, item)
		if err == nil && !created {
			// The text is dropped, so its photos must not stay attached.
			return errReviewExists
		}
		return err
	})
	created := err == nil
	if err != nil && !errors.Is(err, errReviewExists) {
		return ports.EditorReview{}, false, fmt.Errorf("create review: %w", err)
	}
	out, err := h.reader.EditorByMedia(ctx, authorID, media)
	if err != nil {
		return ports.EditorReview{}, false, fmt.Errorf("create review read: %w", err)
	}
	return out, created, nil
}
