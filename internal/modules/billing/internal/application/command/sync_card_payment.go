package command

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/transaction"
)

type SyncCardPaymentHandler struct {
	cards    ports.CardGateway
	payments ports.Payments
	tx       transaction.Manager
}

func NewSyncCardPaymentHandler(cards ports.CardGateway, payments ports.Payments, tx transaction.Manager) *SyncCardPaymentHandler {
	return &SyncCardPaymentHandler{cards: cards, payments: payments, tx: tx}
}

// Handle brings one stored payment in line with YooKassa. The id may come from anyone; every
// fact comes from the API. A payment that gives no access is not an error, repeating cannot help it;
// one that is not finished is contract.ErrPaymentPending.
func (h *SyncCardPaymentHandler) Handle(ctx context.Context, paymentID string) error {
	if !domain.IsCardPaymentID(paymentID) {
		return contract.ErrInvalid
	}
	p, err := h.cards.Payment(ctx, paymentID)
	if errors.Is(err, contract.ErrNotFound) {
		slog.WarnContext(ctx, "card payment is unknown to yookassa", "payment_id", paymentID)
		return nil
	}
	if err != nil {
		return err
	}
	if p.Status != "succeeded" {
		slog.WarnContext(ctx, "card payment is not paid", "payment_id", paymentID, "status", p.Status)
		if p.Status == "pending" || p.Status == "waiting_for_capture" {
			// The notification may be ahead of the API.
			return contract.ErrPaymentPending
		}
		return nil
	}
	if p.Currency != contract.CurrencyRUB || p.UserID == uuid.Nil {
		slog.WarnContext(ctx, "card payment is not for ultimate", "payment_id", paymentID)
		return nil
	}
	if p.Refunded >= p.Amount {
		err := h.payments.MarkRefunded(ctx, contract.ProviderYooKassa, paymentID, time.Now())
		if errors.Is(err, contract.ErrNotFound) {
			return nil
		}
		return err
	}
	if p.PaidAt.IsZero() {
		return errors.New("card payment without a capture time")
	}
	err = h.store(ctx, p)
	if errors.Is(err, contract.ErrNotFound) {
		slog.ErrorContext(ctx, "card payment of an unknown user", "payment_id", paymentID, "user_id", p.UserID)
		return nil
	}
	return err
}

func (h *SyncCardPaymentHandler) store(ctx context.Context, p ports.CardPayment) error {
	return h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		// The lock comes first: a payment handled in parallel must be visible below.
		if err := h.payments.LockUser(ctx, p.UserID); err != nil {
			return err
		}
		// Not Access: it is about now, while a payment stored late continues the period it was made in.
		paidUntil, err := h.payments.LastPaidUntil(ctx, p.UserID)
		if err != nil {
			return err
		}
		start := p.PaidAt
		if paidUntil != nil && paidUntil.After(start) {
			start = *paidUntil
		}
		_, err = h.payments.Insert(ctx, domain.Payment{
			Provider: contract.ProviderYooKassa, ID: p.ID, UserID: p.UserID, Amount: p.Amount, Currency: p.Currency,
			PaidAt: p.PaidAt, ExpiresAt: start.Add(contract.Period),
		})
		return err
	})
}
