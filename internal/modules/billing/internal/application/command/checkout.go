package command

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

type CheckoutHandler struct {
	payments ports.Payments
	limiter  ports.LinkLimiter
	cards    ports.CardGateway
}

func NewCheckoutHandler(payments ports.Payments, limiter ports.LinkLimiter, cards ports.CardGateway) *CheckoutHandler {
	return &CheckoutHandler{payments: payments, limiter: limiter, cards: cards}
}

// Handle returns the page where the user pays for the next period by card or SBP.
func (h *CheckoutHandler) Handle(ctx context.Context, userID uuid.UUID) (string, error) {
	access, err := h.payments.Access(ctx, userID)
	if err != nil {
		return "", err
	}
	if !domain.CanBuyCard(access.PaidUntil, access.StarsUntil, time.Now()) {
		return "", contract.ErrAlreadyActive
	}
	if err := takeLink(ctx, h.limiter, userID); err != nil {
		return "", err
	}
	link, err := h.cards.Create(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "card checkout failed", "user_id", userID, "error", err)
		return "", contract.ErrUnavailable
	}
	return link, nil
}

// takeLink counts one payment link of the user, whatever the way to pay.
func takeLink(ctx context.Context, limiter ports.LinkLimiter, userID uuid.UUID) error {
	allowed, err := limiter.Allow(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "payment link limiter unavailable", "user_id", userID, "error", err)
		return contract.ErrUnavailable
	}
	if !allowed {
		return contract.ErrLimited
	}
	return nil
}
