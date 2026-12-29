package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/transaction"
)

const (
	starsPageSize = 100
	cardWindow    = 3 * 24 * time.Hour
)

type SyncPaymentsHandler struct {
	stars       ports.StarsGateway
	cards       ports.CardGateway
	users       ports.Users
	payments    ports.Payments
	recordStars *RecordStarsPaymentHandler
	syncCard    *SyncCardPaymentHandler
}

// NewSyncPaymentsHandler takes nil cards when card payments are off.
func NewSyncPaymentsHandler(stars ports.StarsGateway, cards ports.CardGateway, users ports.Users, payments ports.Payments, tx transaction.Manager) *SyncPaymentsHandler {
	return &SyncPaymentsHandler{
		stars: stars, cards: cards, users: users, payments: payments,
		recordStars: NewRecordStarsPaymentHandler(users, payments, tx),
		syncCard:    NewSyncCardPaymentHandler(cards, payments, tx),
	}
}

// Handle stores payments and refunds the providers know and we missed. One provider or payment
// failing does not stop the others.
func (h *SyncPaymentsHandler) Handle(ctx context.Context) error {
	return errors.Join(h.syncStars(ctx), h.syncCards(ctx))
}

func (h *SyncPaymentsHandler) syncStars(ctx context.Context) error {
	// A refund comes later in the history than its payment, so nothing is stored before the end is read.
	// shortcut: reads the whole history daily, keep an offset when it passes 10,000
	var history []contract.StarTransaction
	for offset := 0; ; offset += starsPageSize {
		found, read, err := h.stars.StarTransactions(ctx, offset, starsPageSize)
		if err != nil {
			return fmt.Errorf("read stars transactions: %w", err)
		}
		history = append(history, found...)
		if read < starsPageSize {
			break
		}
	}
	// A refund has the id of its payment.
	refunded := map[string]bool{}
	for _, t := range history {
		if t.Refund {
			refunded[t.ChargeID] = true
		}
	}
	failed := 0
	for _, t := range history {
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		switch {
		case t.Refund:
			at := t.PaidAt
			if at.IsZero() {
				at = time.Now()
			}
			err = h.payments.MarkRefunded(ctx, contract.ProviderStars, t.ChargeID, at)
			if errors.Is(err, contract.ErrNotFound) {
				err = nil
			}
		case !refunded[t.ChargeID]:
			err = h.restoreStars(ctx, t.StarsPayment)
		}
		if err != nil {
			slog.ErrorContext(ctx, "stars payment not synced", "payment_id", t.ChargeID, "error", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d stars payments not synced", failed)
	}
	return nil
}

func (h *SyncPaymentsHandler) restoreStars(ctx context.Context, p contract.StarsPayment) error {
	subscriptionID, ok := domain.ParsePayload(p.Payload)
	if !ok {
		return nil
	}
	_, err := h.payments.Find(ctx, contract.ProviderStars, p.ChargeID)
	if !errors.Is(err, contract.ErrNotFound) {
		return err
	}
	userID, err := h.users.UserID(ctx, p.TelegramID)
	if errors.Is(err, contract.ErrNotFound) {
		slog.ErrorContext(ctx, "stars payment of an unknown payer", "payment_id", p.ChargeID)
		return nil
	}
	if err != nil {
		return err
	}
	owner, used, err := h.payments.SubscriptionOwner(ctx, subscriptionID)
	if err != nil {
		return err
	}
	if _, err := h.recordStars.Handle(ctx, p); err != nil {
		return err
	}
	if used && owner != userID {
		// Stored all the same, as the bot does: the payer gets the subscription and it can be refunded.
		slog.ErrorContext(ctx, "stars payment through a link of another payer", "payment_id", p.ChargeID, "user_id", userID)
	}
	return nil
}

// syncCards repeats every recent payment, not only the missing ones: a refund that came
// during the first notification is found this way.
func (h *SyncPaymentsHandler) syncCards(ctx context.Context) error {
	if h.cards == nil {
		return nil
	}
	ids, err := h.cards.Succeeded(ctx, time.Now().Add(-cardWindow))
	if err != nil {
		return fmt.Errorf("list card payments: %w", err)
	}
	failed := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A payment that is not finished yet is left to its notification and to the next check.
		if err := h.syncCard.Handle(ctx, id); err != nil && !errors.Is(err, contract.ErrPaymentPending) {
			slog.ErrorContext(ctx, "card payment not synced", "payment_id", id, "error", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d card payments not synced", failed)
	}
	return nil
}
