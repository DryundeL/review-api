package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/platform/transaction"
)

type VoteHandler struct {
	repo      ports.Writer
	publisher ports.Publisher
	tx        transaction.Manager
}

func NewVoteHandler(repo ports.Writer, publisher ports.Publisher, tx transaction.Manager) *VoteHandler {
	return &VoteHandler{repo: repo, publisher: publisher, tx: tx}
}

// Handle sets or moves the user's only vote; a repeated vote changes nothing.
func (h *VoteHandler) Handle(ctx context.Context, battleID, userID, optionID uuid.UUID) error {
	if h == nil || h.repo == nil || h.publisher == nil || h.tx == nil || userID == uuid.Nil {
		return contract.ErrInvalid
	}
	if optionID == uuid.Nil {
		return contract.Field("optionId", contract.ReasonRequired)
	}
	err := h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		authorID, err := h.repo.LockOpen(txCtx, battleID)
		if err != nil {
			return err
		}
		first, err := h.repo.SetVote(txCtx, battleID, userID, optionID)
		if err != nil || !first {
			return err
		}
		return h.publisher.Publish(txCtx, contract.EventVoted, battleID.String(), map[string]string{
			"battleId": battleID.String(), "authorId": authorID.String(), "userId": userID.String(),
		})
	})
	if err != nil {
		return fmt.Errorf("vote in battle: %w", err)
	}
	return nil
}

type DeleteHandler struct {
	repo ports.Writer
}

func NewDeleteHandler(repo ports.Writer) *DeleteHandler {
	return &DeleteHandler{repo: repo}
}

func (h *DeleteHandler) Handle(ctx context.Context, id, authorID uuid.UUID) error {
	if h == nil || h.repo == nil || authorID == uuid.Nil {
		return contract.ErrInvalid
	}
	return h.repo.SoftDelete(ctx, id, authorID)
}
