package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// TopVotedHandler counts likes on public tops for both sides; dislikes and own likes do not count.
// Migration 00051 credits earlier likes with the same source keys.
type TopVotedHandler struct {
	advance MetricAdvancer
}

func NewTopVotedHandler(advance MetricAdvancer) *TopVotedHandler {
	return &TopVotedHandler{advance: advance}
}

func (h *TopVotedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	if h == nil || h.advance == nil {
		return nil
	}
	var body struct {
		ResultID string `json:"resultId"`
		AuthorID string `json:"authorId"`
		UserID   string `json:"userId"`
		IsLike   string `json:"isLike"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("top voted payload: %w", err)
	}
	if body.IsLike != "true" {
		return nil
	}
	resultID, err := uuid.Parse(body.ResultID)
	if err != nil {
		return nil
	}
	authorID, err := uuid.Parse(body.AuthorID)
	if err != nil {
		return nil
	}
	userID, err := uuid.Parse(body.UserID)
	if err != nil || userID == authorID {
		return nil
	}
	key := resultID.String() + ":" + userID.String()
	if _, _, err := h.advance.Handle(ctx, userID, "top_likes_given", 1, "ach:top_like_given:"+key); err != nil {
		return err
	}
	_, _, err = h.advance.Handle(ctx, authorID, "top_likes_received", 1, "ach:top_like_recv:"+key)
	return err
}
