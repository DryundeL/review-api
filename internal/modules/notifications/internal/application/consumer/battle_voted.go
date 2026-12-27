package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	battlescontract "review-api/internal/modules/battles/contract"
	"review-api/internal/modules/notifications/internal/application/command"
	"review-api/internal/modules/notifications/internal/domain"
)

type BattleLookup interface {
	PublicBattleRef(ctx context.Context, id uuid.UUID) (battlescontract.BattleRef, error)
}

type BattleVotedHandler struct {
	create  *command.CreateNotificationHandler
	battles BattleLookup
}

func NewBattleVotedHandler(create *command.CreateNotificationHandler, battles BattleLookup) *BattleVotedHandler {
	return &BattleVotedHandler{create: create, battles: battles}
}

func (h *BattleVotedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	var body struct {
		BattleID string `json:"battleId"`
		UserID   string `json:"userId"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("battle voted payload: %w", err)
	}
	battleID, err := uuid.Parse(body.BattleID)
	if err != nil {
		return nil
	}
	voterID, err := uuid.Parse(body.UserID)
	if err != nil {
		return nil
	}
	ref, err := h.battles.PublicBattleRef(ctx, battleID)
	if errors.Is(err, battlescontract.ErrNotFound) {
		return nil // deleted or hidden since the vote
	}
	if err != nil {
		return fmt.Errorf("voted battle: %w", err)
	}
	return h.create.Handle(ctx, command.CreateInput{
		RecipientID: ref.AuthorID,
		ActorID:     voterID,
		TypeName:    domain.TypeBattleVote,
		BattleID:    &ref.ID,
		Subject:     ref.Question,
		Votes:       ref.VotesCount,
	})
}
