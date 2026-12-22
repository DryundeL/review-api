package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// MetricAdvancer advances an achievement metric once per source key.
type MetricAdvancer interface {
	Handle(ctx context.Context, userID uuid.UUID, metric string, delta int, sourceKey string) (bool, int, error)
}

// topFormatMetrics maps list formats to metrics; a format without one counts only as a top.
var topFormatMetrics = map[string]string{
	"tiers":      "tops_format_tiers",
	"ranked":     "tops_format_ranked",
	"collection": "tops_format_collection",
}

// TopPublishedHandler counts public tops. Migration 00051 credits earlier tops with the same source keys.
type TopPublishedHandler struct {
	advance MetricAdvancer
}

func NewTopPublishedHandler(advance MetricAdvancer) *TopPublishedHandler {
	return &TopPublishedHandler{advance: advance}
}

func (h *TopPublishedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	if h == nil || h.advance == nil {
		return nil
	}
	var body struct {
		ID       string `json:"id"`
		AuthorID string `json:"authorId"`
		Format   string `json:"format"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("top published payload: %w", err)
	}
	resultID, err := uuid.Parse(body.ID)
	if err != nil {
		return nil
	}
	authorID, err := uuid.Parse(body.AuthorID)
	if err != nil {
		return nil
	}
	key := "ach:top:" + resultID.String()
	if _, _, err := h.advance.Handle(ctx, authorID, "tops_published", 1, key+":published"); err != nil {
		return err
	}
	metric, ok := topFormatMetrics[body.Format]
	if !ok {
		return nil
	}
	_, _, err = h.advance.Handle(ctx, authorID, metric, 1, key+":format")
	return err
}
