package command

import (
	"context"
	"time"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

type CheckStarsPaymentHandler struct {
	users    ports.Users
	payments ports.Payments
}

func NewCheckStarsPaymentHandler(users ports.Users, payments ports.Payments) *CheckStarsPaymentHandler {
	return &CheckStarsPaymentHandler{users: users, payments: payments}
}

// Handle decides whether Telegram may take the money; nil approves. It is laxer than the rule
// for creating a link, because an old link may still be opened and a renewal may ask as well.
func (h *CheckStarsPaymentHandler) Handle(ctx context.Context, q contract.StarsPreCheckout) error {
	subscriptionID, ok := domain.ParsePayload(q.Payload)
	if !ok || q.Currency != contract.CurrencyStars {
		return contract.ErrForeignInvoice
	}
	userID, err := h.users.UserID(ctx, q.TelegramID)
	if err != nil {
		return err
	}
	owner, paid, err := h.payments.SubscriptionOwner(ctx, subscriptionID)
	if err != nil {
		return err
	}
	if paid && owner != userID {
		return contract.ErrLinkUsed
	}
	access, err := h.payments.Access(ctx, userID)
	if err != nil {
		return err
	}
	if !domain.CanPrepay(access.PaidUntil, time.Now()) {
		return contract.ErrAlreadyActive
	}
	return nil
}
