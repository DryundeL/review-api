package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
)

type Marker interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (time.Time, error)
}

// PublishedHandler marks the work as completed for the author of a newly published review.
type PublishedHandler struct {
	mark Marker
}

func NewPublishedHandler(mark Marker) *PublishedHandler {
	return &PublishedHandler{mark: mark}
}

func (h *PublishedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	if h == nil || h.mark == nil {
		return nil
	}
	var body struct {
		AuthorID      string `json:"authorId"`
		MediaObjectID string `json:"mediaObjectId"`
		MediaType     string `json:"mediaType"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("published payload: %w", err)
	}
	authorID, err := uuid.Parse(body.AuthorID)
	if err != nil || authorID == uuid.Nil {
		return nil
	}
	media, err := catalogcontract.ParseKey(body.MediaType, body.MediaObjectID)
	if err != nil {
		return nil
	}
	// Redelivery is harmless: marking is idempotent. A work or user deleted meanwhile is skipped.
	if _, err := h.mark.Handle(ctx, authorID, media); err != nil && !errors.Is(err, contract.ErrNotFound) {
		return err
	}
	return nil
}
