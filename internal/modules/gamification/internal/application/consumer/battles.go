package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// BattlePublishedHandler counts battles. Migration 00053 credits earlier ones with the same source keys.
type BattlePublishedHandler struct {
	advance MetricAdvancer
}

func NewBattlePublishedHandler(advance MetricAdvancer) *BattlePublishedHandler {
	return &BattlePublishedHandler{advance: advance}
}

func (h *BattlePublishedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	if h == nil || h.advance == nil {
		return nil
	}
	var body struct {
		ID       string `json:"id"`
		AuthorID string `json:"authorId"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("battle published payload: %w", err)
	}
	battleID, err := uuid.Parse(body.ID)
	if err != nil {
		return nil
	}
	authorID, err := uuid.Parse(body.AuthorID)
	if err != nil {
		return nil
	}
	_, _, err = h.advance.Handle(ctx, authorID, "battles_published", 1, "ach:battle:"+battleID.String()+":published")
	return err
}

// BattleVotedHandler counts votes for both sides; votes in one's own battle do not count.
// Migration 00053 credits earlier votes with the same source keys.
type BattleVotedHandler struct {
	advance MetricAdvancer
}

func NewBattleVotedHandler(advance MetricAdvancer) *BattleVotedHandler {
	return &BattleVotedHandler{advance: advance}
}

func (h *BattleVotedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	if h == nil || h.advance == nil {
		return nil
	}
	var body struct {
		BattleID string `json:"battleId"`
		AuthorID string `json:"authorId"`
		UserID   string `json:"userId"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("battle voted payload: %w", err)
	}
	battleID, err := uuid.Parse(body.BattleID)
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
	key := battleID.String() + ":" + userID.String()
	if _, _, err := h.advance.Handle(ctx, userID, "battle_votes_given", 1, "ach:battle_vote_given:"+key); err != nil {
		return err
	}
	_, _, err = h.advance.Handle(ctx, authorID, "battle_votes_received", 1, "ach:battle_vote_recv:"+key)
	return err
}
