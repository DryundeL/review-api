package command

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

const (
	// Together they leave time to answer within the write timeout of the HTTP server, as linkTimeout does.
	cancelTimeout = 4 * time.Second
	refundTimeout = 8 * time.Second
)

// RefundResult: Refunded is false while the provider is still working on the refund.
// RenewalStopped is always false for a card, which has no renewal.
type RefundResult struct {
	Refunded, RenewalStopped bool
}

type RefundHandler struct {
	payments ports.Payments
	stars    ports.StarsGateway
	cards    ports.CardGateway
}

// NewRefundHandler takes nil cards when card payments are off.
func NewRefundHandler(payments ports.Payments, stars ports.StarsGateway, cards ports.CardGateway) *RefundHandler {
	return &RefundHandler{payments: payments, stars: stars, cards: cards}
}

// Handle returns the money of one payment and ends its access. It can be repeated after any
// failure: a payment already refunded, here or at the provider, is not refunded again.
func (h *RefundHandler) Handle(ctx context.Context, provider, paymentID string) (RefundResult, error) {
	if provider == contract.ProviderYooKassa && h.cards == nil {
		return RefundResult{}, contract.ErrNotFound
	}
	payment, err := h.payments.Find(ctx, provider, paymentID)
	if err != nil {
		return RefundResult{}, err
	}
	if provider == contract.ProviderStars {
		return h.refundStars(ctx, payment)
	}
	refunded, err := h.refundCard(ctx, payment)
	return RefundResult{Refunded: refunded}, err
}

func (h *RefundHandler) refundStars(ctx context.Context, p domain.Payment) (RefundResult, error) {
	firstCharge, err := h.payments.FirstCharge(ctx, p.UserID, *p.SubscriptionID)
	if err != nil {
		return RefundResult{}, err
	}
	// A refund alone may leave the renewal on, so even a refunded payment gets another try to stop it.
	stopped := h.stopRenewal(ctx, p, firstCharge)
	if p.RefundedAt != nil {
		return RefundResult{Refunded: true, RenewalStopped: stopped}, nil
	}
	refundCtx, cancel := context.WithTimeout(ctx, refundTimeout)
	defer cancel()
	err = h.stars.RefundStars(refundCtx, *p.TelegramID, p.ID)
	if err != nil && !errors.Is(err, contract.ErrAlreadyRefunded) {
		return RefundResult{}, refundFailed(ctx, p, err)
	}
	if err := h.payments.MarkRefunded(ctx, p.Provider, p.ID, time.Now()); err != nil {
		return RefundResult{}, err
	}
	return RefundResult{Refunded: true, RenewalStopped: stopped}, nil
}

func (h *RefundHandler) stopRenewal(ctx context.Context, p domain.Payment, firstCharge string) bool {
	ctx, cancel := context.WithTimeout(ctx, cancelTimeout)
	defer cancel()
	if err := h.stars.CancelStarsRenewal(ctx, *p.TelegramID, firstCharge); err != nil {
		slog.ErrorContext(ctx, "stars renewal not stopped", "payment_id", p.ID, "user_id", p.UserID, "error", err)
		return false
	}
	return true
}

// refundCard reports false for a pending refund: YooKassa sends a notification when it is done.
func (h *RefundHandler) refundCard(ctx context.Context, p domain.Payment) (bool, error) {
	if p.RefundedAt != nil {
		return true, nil
	}
	apiCtx, cancel := context.WithTimeout(ctx, cancelTimeout+refundTimeout)
	defer cancel()
	card, err := h.cards.Payment(apiCtx, p.ID)
	if err != nil {
		return false, refundFailed(ctx, p, err)
	}
	if card.Refunded < card.Amount {
		status, err := h.cards.Refund(apiCtx, card)
		if err != nil {
			return false, refundFailed(ctx, p, err)
		}
		switch status {
		case "succeeded":
		case "pending":
			return false, nil
		default:
			return false, refundFailed(ctx, p, errors.New("refund status "+status))
		}
	}
	if err := h.payments.MarkRefunded(ctx, p.Provider, p.ID, time.Now()); err != nil {
		return false, err
	}
	return true, nil
}

func refundFailed(ctx context.Context, p domain.Payment, err error) error {
	slog.ErrorContext(ctx, "refund failed", "payment_id", p.ID, "user_id", p.UserID, "error", err)
	return contract.ErrUnavailable
}
