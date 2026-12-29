package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

type fakeUsers map[int64]uuid.UUID

func (f fakeUsers) UserID(_ context.Context, telegramID int64) (uuid.UUID, error) {
	id, ok := f[telegramID]
	if !ok {
		return uuid.Nil, contract.ErrNotFound
	}
	return id, nil
}

type fakePayments struct {
	ports.Payments
	paidUntil, starsUntil *time.Time
	owner                 uuid.UUID
	err                   error
}

func (f fakePayments) Access(context.Context, uuid.UUID) (ports.Access, error) {
	return ports.Access{Active: f.paidUntil != nil, PaidUntil: f.paidUntil, StarsUntil: f.starsUntil}, f.err
}

func (f fakePayments) SubscriptionOwner(context.Context, uuid.UUID) (uuid.UUID, bool, error) {
	return f.owner, f.owner != uuid.Nil, f.err
}

func TestCheckStarsPayment(t *testing.T) {
	t.Parallel()
	const telegramID = 42
	payer := uuid.New()
	valid := contract.StarsPreCheckout{
		TelegramID: telegramID, Currency: "XTR", Payload: domain.NewPayload(uuid.New()),
	}
	with := func(change func(*contract.StarsPreCheckout)) contract.StarsPreCheckout {
		q := valid
		change(&q)
		return q
	}
	left := func(d time.Duration) *time.Time { return new(time.Now().Add(d)) }
	dbDown := errors.New("db down")

	for name, tc := range map[string]struct {
		query    contract.StarsPreCheckout
		payments fakePayments
		want     error
	}{
		"first purchase":     {valid, fakePayments{}, nil},
		"another payload":    {with(func(q *contract.StarsPreCheckout) { q.Payload = "gift:1" }), fakePayments{}, contract.ErrForeignInvoice},
		"another currency":   {with(func(q *contract.StarsPreCheckout) { q.Currency = "RUB" }), fakePayments{}, contract.ErrForeignInvoice},
		"unknown payer":      {with(func(q *contract.StarsPreCheckout) { q.TelegramID = 1 }), fakePayments{}, contract.ErrNotFound},
		"exactly 3 days":     {valid, fakePayments{paidUntil: left(72 * time.Hour)}, nil},
		"3 days and 1 min":   {valid, fakePayments{paidUntil: left(72*time.Hour + time.Minute)}, contract.ErrAlreadyActive},
		"renewal by owner":   {valid, fakePayments{owner: payer, paidUntil: left(time.Hour)}, nil},
		"link used by other": {valid, fakePayments{owner: uuid.New()}, contract.ErrLinkUsed},
		"storage error":      {valid, fakePayments{err: dbDown}, dbDown},
	} {
		h := NewCheckStarsPaymentHandler(fakeUsers{telegramID: payer}, tc.payments)
		if err := h.Handle(context.Background(), tc.query); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}
