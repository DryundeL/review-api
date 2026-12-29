package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
)

type fakeCards struct {
	ports.CardGateway
	link    string
	payment ports.CardPayment
	err     error
	user    uuid.UUID
	calls   int
}

func (f *fakeCards) Create(_ context.Context, userID uuid.UUID) (string, error) {
	f.calls++
	f.user = userID
	return f.link, f.err
}

func (f *fakeCards) Payment(context.Context, string) (ports.CardPayment, error) {
	f.calls++
	return f.payment, f.err
}

type fakeLimiter struct {
	allowed bool
	err     error
}

func (f fakeLimiter) Allow(context.Context, uuid.UUID) (bool, error) { return f.allowed, f.err }

func TestCheckout(t *testing.T) {
	t.Parallel()
	const link = "https://yoomoney.ru/checkout"
	left := func(d time.Duration) *time.Time { return new(time.Now().Add(d)) }
	down := errors.New("down")
	open := fakeLimiter{allowed: true}

	for name, tc := range map[string]struct {
		payments fakePayments
		limiter  fakeLimiter
		apiErr   error
		want     error
		calls    int
	}{
		"first purchase":       {fakePayments{}, open, nil, nil, 1},
		"exactly 3 days":       {fakePayments{paidUntil: left(72 * time.Hour)}, open, nil, nil, 1},
		"3 days and 1 min":     {fakePayments{paidUntil: left(72*time.Hour + time.Minute)}, open, nil, contract.ErrAlreadyActive, 0},
		"stars, 1 minute left": {fakePayments{paidUntil: left(time.Minute), starsUntil: left(time.Minute)}, open, nil, contract.ErrAlreadyActive, 0},
		"stars in the extra day": {fakePayments{paidUntil: left(-time.Minute), starsUntil: left(-time.Minute)},
			open, nil, nil, 1},
		"storage error":   {fakePayments{err: down}, open, nil, down, 0},
		"limited":         {fakePayments{}, fakeLimiter{}, nil, contract.ErrLimited, 0},
		"limiter down":    {fakePayments{}, fakeLimiter{err: down}, nil, contract.ErrUnavailable, 0},
		"yookassa failed": {fakePayments{}, open, down, contract.ErrUnavailable, 1},
	} {
		cards := &fakeCards{link: link, err: tc.apiErr}
		user := uuid.New()
		got, err := NewCheckoutHandler(tc.payments, tc.limiter, cards).Handle(context.Background(), user)
		if !errors.Is(err, tc.want) || cards.calls != tc.calls {
			t.Errorf("%s: err = %v, want %v; calls = %d", name, err, tc.want, cards.calls)
		}
		if err == nil && (got != link || cards.user != user) {
			t.Errorf("%s: link = %q for %v", name, got, cards.user)
		}
	}
}
