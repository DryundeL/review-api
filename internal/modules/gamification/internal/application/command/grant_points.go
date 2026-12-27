package command

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/gamification/contract"
	"review-api/internal/modules/gamification/internal/application/ports"
	"review-api/internal/platform/transaction"
)

type GrantPointsHandler struct {
	repo    ports.WalletWriter
	advance *AdvanceMetricHandler
	tx      transaction.Manager
}

func NewGrantPointsHandler(repo ports.WalletWriter, tx transaction.Manager) *GrantPointsHandler {
	return &GrantPointsHandler{repo: repo, tx: tx}
}

func (h *GrantPointsHandler) SetAdvance(advance *AdvanceMetricHandler) {
	if h != nil {
		h.advance = advance
	}
}

func (h *GrantPointsHandler) Handle(ctx context.Context, userID uuid.UUID, amount int, reason, sourceKey string) error {
	return h.HandleDaily(ctx, userID, amount, reason, sourceKey, 0)
}

// HandleDaily grants points unless the user already got perDay grants with this reason in the
// last 24 hours; 0 means no limit. A grant over the limit is skipped, not postponed.
func (h *GrantPointsHandler) HandleDaily(
	ctx context.Context, userID uuid.UUID, amount int, reason, sourceKey string, perDay int,
) error {
	if h == nil || h.repo == nil || h.tx == nil {
		return contract.ErrInvalid
	}
	if userID == uuid.Nil || amount < 1 || reason == "" || sourceKey == "" {
		return contract.ErrInvalid
	}
	var applied bool
	err := h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		if perDay > 0 {
			n, err := h.repo.CountGrantsSince(txCtx, userID, reason, time.Now().Add(-24*time.Hour))
			if err != nil {
				return err
			}
			if n >= perDay {
				return nil
			}
		}
		ok, err := h.repo.GrantPoints(txCtx, userID, amount, reason, sourceKey)
		if err != nil {
			return err
		}
		applied = ok
		return nil
	})
	if err != nil {
		return fmt.Errorf("grant points: %w", err)
	}
	if applied && reason != ReasonAchievement && h.advance != nil {
		if _, _, err := h.advance.Handle(ctx, userID, "points_earned", amount, "ach:pts:"+sourceKey); err != nil {
			return fmt.Errorf("grant points advance: %w", err)
		}
	}
	return nil
}
