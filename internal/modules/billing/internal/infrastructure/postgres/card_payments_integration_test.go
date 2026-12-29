package postgres_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/infrastructure/postgres"
	"review-api/internal/platform/transaction"
)

// fakeCards answers with the payments YooKassa knows.
type fakeCards struct {
	ports.CardGateway
	payments map[string]ports.CardPayment
}

func (f fakeCards) Payment(_ context.Context, id string) (ports.CardPayment, error) {
	p, ok := f.payments[id]
	if !ok {
		return ports.CardPayment{}, contract.ErrNotFound
	}
	return p, nil
}

func (f fakeCards) Succeeded(context.Context, time.Time) ([]string, error) {
	return slices.Sorted(maps.Keys(f.payments)), nil
}

func (f fakeCards) add(user uuid.UUID, paidAt time.Time) string {
	id := uuid.NewString()
	f.payments[id] = ports.CardPayment{
		ID: id, Status: "succeeded", Currency: "RUB", Amount: 9900, UserID: user, PaidAt: paidAt,
	}
	return id
}

func (f fakeCards) refund(id string, amount int) {
	p := f.payments[id]
	p.Refunded = amount
	f.payments[id] = p
}

func newCardSync(d *testDB) (fakeCards, *postgres.Repository, *command.SyncCardPaymentHandler) {
	cards := fakeCards{payments: map[string]ports.CardPayment{}}
	repo := postgres.NewRepository(d.pool)
	return cards, repo, command.NewSyncCardPaymentHandler(cards, repo, transaction.NewPgxManager(d.pool))
}

func TestSyncCardPayment(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	cards, repo, card := newCardSync(d)
	user := d.user(1)
	paidAt := time.Now().Truncate(time.Second).Add(-time.Hour)

	id := cards.add(user, paidAt)
	for range 2 {
		if err := card.Handle(d.ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if n := d.count(`SELECT COUNT(*) FROM ultimate_payments`); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	stored, err := repo.Find(d.ctx, contract.ProviderYooKassa, id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.UserID != user || stored.Amount != 9900 || stored.Currency != "RUB" || stored.SubscriptionID != nil ||
		stored.TelegramID != nil || stored.RefundedAt != nil || !stored.PaidAt.Equal(paidAt) ||
		!stored.ExpiresAt.Equal(paidAt.Add(30*24*time.Hour)) {
		t.Fatalf("stored = %+v", stored)
	}

	cards.refund(id, 5000)
	if err := card.Handle(d.ctx, id); err != nil {
		t.Fatal(err)
	}
	if same, err := repo.Find(d.ctx, contract.ProviderYooKassa, id); err != nil || same.RefundedAt != nil {
		t.Fatalf("partial refund: stored = %+v, %v", same, err)
	}
	cards.refund(id, 9900)
	if err := card.Handle(d.ctx, id); err != nil {
		t.Fatal(err)
	}
	if access, err := repo.Access(d.ctx, user); err != nil || access.Active {
		t.Fatalf("refunded: access = %+v, %v", access, err)
	}

	missed := cards.add(user, paidAt)
	cards.refund(missed, 9900)
	unknown := cards.add(uuid.New(), paidAt)
	for _, id := range []string{missed, unknown} {
		if err := card.Handle(d.ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Find(d.ctx, contract.ProviderYooKassa, id); !errors.Is(err, contract.ErrNotFound) {
			t.Fatalf("stored %+v: %v", cards.payments[id], err)
		}
	}
}

func TestCardPeriodStart(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	cards, repo, card := newCardSync(d)
	now := time.Now().Truncate(time.Second)
	for i, tc := range []struct {
		name string
		// All in hours from now: the end of the old period, the new payment, the start of its period.
		end, paidAt, wantFrom int
		refunded              bool
	}{
		{name: "days left", end: 48, wantFrom: 48},
		{name: "extra day", end: -12},
		{name: "long ago", end: -100},
		{name: "stored late", end: -26, paidAt: -72, wantFrom: -26},
		{name: "old period refunded", end: 48, refunded: true},
	} {
		user := d.user(i + 1)
		d.exec(`INSERT INTO ultimate_payments (provider, payment_id, user_id, amount, currency, paid_at, expires_at, refunded_at)
			VALUES ('yookassa', $1, $2, 9900, 'RUB', $3, $4, CASE WHEN $5 THEN now() END)`,
			uuid.NewString(), user, now.Add(-40*24*time.Hour), now.Add(time.Duration(tc.end)*time.Hour), tc.refunded)
		if err := card.Handle(d.ctx, cards.add(user, now.Add(time.Duration(tc.paidAt)*time.Hour))); err != nil {
			t.Fatal(err)
		}
		want := now.Add(time.Duration(tc.wantFrom)*time.Hour + contract.Period)
		if access, err := repo.Access(d.ctx, user); err != nil || access.PaidUntil == nil || !access.PaidUntil.Equal(want) {
			t.Errorf("%s: access = %+v, %v, want until %v", tc.name, access, err, want)
		}
	}
}

func TestCardPaymentsInParallel(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	cards, repo, card := newCardSync(d)
	now := time.Now().Truncate(time.Second)
	for i := range 10 {
		user := d.user(i + 1)
		a, b := cards.add(user, now), cards.add(user, now)
		// Each payment is delivered three times.
		ids := []string{a, b, a, b, a, b}
		errs := make([]error, len(ids))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for j, id := range ids {
			wg.Go(func() {
				<-start
				errs[j] = card.Handle(d.ctx, id)
			})
		}
		close(start)
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
		if n := d.count(`SELECT COUNT(*) FROM ultimate_payments WHERE user_id = $1`, user); n != 2 {
			t.Fatalf("rows = %d, want 2", n)
		}
		access, err := repo.Access(d.ctx, user)
		if err != nil || !access.PaidUntil.Equal(now.Add(60*24*time.Hour)) {
			t.Fatalf("access = %+v, %v, want 60 days", access, err)
		}
	}
}
