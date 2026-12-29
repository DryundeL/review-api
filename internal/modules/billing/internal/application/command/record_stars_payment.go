package command

import (
	"context"
	"log/slog"
	"time"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/transaction"
)

type RecordStarsPaymentHandler struct {
	users    ports.Users
	payments ports.Payments
	tx       transaction.Manager
}

func NewRecordStarsPaymentHandler(users ports.Users, payments ports.Payments, tx transaction.Manager) *RecordStarsPaymentHandler {
	return &RecordStarsPaymentHandler{users: users, payments: payments, tx: tx}
}

// Handle stores a payment Telegram has already taken, so it does not repeat the pre-checkout rules.
// A repeated delivery returns the same receipt.
func (h *RecordStarsPaymentHandler) Handle(ctx context.Context, p contract.StarsPayment) (contract.StarsReceipt, error) {
	subscriptionID, ok := domain.ParsePayload(p.Payload)
	if !ok || p.Currency != contract.CurrencyStars {
		return contract.StarsReceipt{}, contract.ErrForeignInvoice
	}
	if p.ChargeID == "" || p.Amount <= 0 || p.PaidAt.IsZero() {
		return contract.StarsReceipt{}, contract.ErrInvalid
	}
	userID, err := h.users.UserID(ctx, p.TelegramID)
	if err != nil {
		return contract.StarsReceipt{}, err
	}
	expiresAt := p.ExpiresAt
	expirationMissing := !expiresAt.After(p.PaidAt)
	if expirationMissing {
		expiresAt = p.PaidAt.Add(contract.Period)
	}

	var receipt contract.StarsReceipt
	var inserted bool
	err = h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := h.payments.LockUser(ctx, userID); err != nil {
			return err
		}
		inserted, err = h.payments.Insert(ctx, domain.Payment{
			Provider: contract.ProviderStars, ID: p.ChargeID, SubscriptionID: &subscriptionID,
			UserID: userID, TelegramID: &p.TelegramID, Amount: p.Amount, Currency: p.Currency,
			PaidAt: p.PaidAt, ExpiresAt: expiresAt,
		})
		if err != nil {
			return err
		}
		access, err := h.payments.Access(ctx, userID)
		if err != nil || access.PaidUntil == nil {
			return err
		}
		first, err := h.payments.FirstCharge(ctx, userID, subscriptionID)
		if err != nil {
			return err
		}
		receipt = contract.StarsReceipt{First: first == p.ChargeID, PaidUntil: *access.PaidUntil}
		return nil
	})
	if err != nil {
		return contract.StarsReceipt{}, err
	}
	if inserted && expirationMissing {
		slog.ErrorContext(ctx, "stars payment without expiration, 30 days given", "payment_id", p.ChargeID, "user_id", userID)
	}
	return receipt, nil
}

type RecordStarsRefundHandler struct {
	payments ports.Payments
}

func NewRecordStarsRefundHandler(payments ports.Payments) *RecordStarsRefundHandler {
	return &RecordStarsRefundHandler{payments: payments}
}

func (h *RecordStarsRefundHandler) Handle(ctx context.Context, chargeID string) error {
	return h.payments.MarkRefunded(ctx, contract.ProviderStars, chargeID, time.Now())
}
