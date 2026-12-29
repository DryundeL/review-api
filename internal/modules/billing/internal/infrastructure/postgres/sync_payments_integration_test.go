package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/infrastructure/postgres"
	"review-api/internal/platform/transaction"
)

// starsHistory is what Telegram remembers, on one page.
type starsHistory struct {
	ports.StarsGateway
	transactions []contract.StarTransaction
}

func (h *starsHistory) StarTransactions(context.Context, int, int) ([]contract.StarTransaction, int, error) {
	return h.transactions, len(h.transactions), nil
}

func (h *starsHistory) add(p contract.StarsPayment, refund bool) {
	h.transactions = append(h.transactions, contract.StarTransaction{StarsPayment: p, Refund: refund})
}

func TestSyncPayments(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	cards, repo, _ := newCardSync(d)
	tx := transaction.NewPgxManager(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, tx)
	history := &starsHistory{}
	check := command.NewSyncPaymentsHandler(history, cards, repo, repo, tx)

	const day = 24 * time.Hour
	now := time.Now().Truncate(time.Second)
	missed, refunded, storedRefunded, lapsed, linkOwner, linkGuest, buyer :=
		d.user(1), d.user(2), d.user(3), d.user(4), d.user(5), d.user(6), d.user(7)

	subscription := uuid.New()
	history.add(starsPayment("missed1", 1, subscription, now.Add(-29*day)), false)
	history.add(starsPayment("missed2", 1, subscription, now), false)
	history.add(starsPayment("refunded", 2, uuid.New(), now), false)
	history.add(starsPayment("refunded", 2, uuid.New(), now.Add(time.Minute)), true)
	stored := starsPayment("stored", 3, uuid.New(), now.Add(-time.Hour))
	if _, err := record.Handle(d.ctx, stored); err != nil {
		t.Fatal(err)
	}
	history.add(stored, false)
	refund := stored
	refund.PaidAt, refund.Payload = now, ""
	history.add(refund, true)
	history.add(starsPayment("lapsed", 4, uuid.New(), now.Add(-40*day)), false)
	history.add(starsPayment("unknown", 999, uuid.New(), now), false)
	foreign := starsPayment("foreign", 1, uuid.New(), now)
	foreign.Payload = "gift:1"
	history.add(foreign, false)
	link := uuid.New()
	history.add(starsPayment("owner", 5, link, now.Add(-time.Minute)), false)
	history.add(starsPayment("guest", 6, link, now), false)
	card := cards.add(buyer, now)
	refundedCard := cards.add(buyer, now)
	cards.refund(refundedCard, 9900)

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for range 2 {
		if err := check.Handle(d.ctx); err != nil {
			t.Fatal(err)
		}
	}

	if n := d.count(`SELECT COUNT(*) FROM ultimate_payments`); n != 7 {
		t.Errorf("rows = %d, want 7", n)
	}
	for _, id := range []string{"refunded", "unknown", "foreign"} {
		if _, err := repo.Find(d.ctx, contract.ProviderStars, id); !errors.Is(err, contract.ErrNotFound) {
			t.Errorf("%s: find = %v, want not found", id, err)
		}
	}
	if p, err := repo.Find(d.ctx, contract.ProviderStars, "stored"); err != nil || p.RefundedAt == nil || !p.RefundedAt.Equal(now) {
		t.Errorf("stored = %+v, %v, want refunded", p, err)
	}
	if first, err := repo.FirstCharge(d.ctx, missed, subscription); err != nil || first != "missed1" {
		t.Errorf("first charge = %q, %v", first, err)
	}
	for user, want := range map[uuid.UUID]time.Time{
		missed: now.Add(contract.Period), refunded: {}, storedRefunded: {}, lapsed: {},
		linkOwner: now.Add(contract.Period - time.Minute), linkGuest: now.Add(contract.Period),
		buyer: now.Add(contract.Period),
	} {
		access, err := repo.Access(d.ctx, user)
		if err != nil || access.Active != !want.IsZero() || (access.Active && !access.PaidUntil.Equal(want)) {
			t.Errorf("user %v: access = %+v, %v, want until %v", user, access, err, want)
		}
	}
	if _, err := repo.Find(d.ctx, contract.ProviderYooKassa, card); err != nil {
		t.Errorf("card payment: %v", err)
	}

	// The unknown payer is reported by both runs, the shared link when its payment is stored.
	if n := strings.Count(logs.String(), "level=ERROR"); n != 3 {
		t.Errorf("errors in the log = %d, want 3: %s", n, logs.String())
	}
	if strings.Count(logs.String(), "payment_id=unknown") != 2 || strings.Count(logs.String(), "payment_id=guest") != 1 ||
		strings.Contains(logs.String(), "payment_id=foreign") {
		t.Errorf("log = %s", logs.String())
	}
}

// refundGateway accepts everything and keeps the charges.
type refundGateway struct {
	ports.StarsGateway
	canceled, refunded []string
}

func (g *refundGateway) CancelStarsRenewal(_ context.Context, _ int64, chargeID string) error {
	g.canceled = append(g.canceled, chargeID)
	return nil
}

func (g *refundGateway) RefundStars(_ context.Context, _ int64, chargeID string) error {
	g.refunded = append(g.refunded, chargeID)
	return nil
}

// A renewal charged while the first refund ran is a payment of its own: it stays until it is refunded too.
func TestRefundStarsWithARenewal(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	gateway := &refundGateway{}
	refund := command.NewRefundHandler(repo, gateway, nil)
	user, subscription := d.user(1), uuid.New()
	now := time.Now().Truncate(time.Second)

	pay := func(charge string, paidAt time.Time) {
		t.Helper()
		if _, err := record.Handle(d.ctx, starsPayment(charge, 1, subscription, paidAt)); err != nil {
			t.Fatal(err)
		}
	}
	run := func(charge string, active bool) {
		t.Helper()
		got, err := refund.Handle(d.ctx, contract.ProviderStars, charge)
		if err != nil || got != (command.RefundResult{Refunded: true, RenewalStopped: true}) {
			t.Fatalf("refund %s = %+v, %v", charge, got, err)
		}
		if access, err := repo.Access(d.ctx, user); err != nil || access.Active != active {
			t.Fatalf("after %s: access = %+v, %v", charge, access, err)
		}
	}
	pay("c1", now.Add(-29*24*time.Hour))
	run("c1", false)
	pay("c2", now)
	run("c1", true)
	run("c2", false)
	if got := strings.Join(gateway.canceled, " "); got != "c1 c1 c1" {
		t.Errorf("canceled = %s, want the first charge each time", got)
	}
	if got := strings.Join(gateway.refunded, " "); got != "c1 c2" {
		t.Errorf("refunded = %s", got)
	}
}
