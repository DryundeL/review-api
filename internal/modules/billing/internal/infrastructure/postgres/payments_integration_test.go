package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/modules/billing/internal/infrastructure/postgres"
	"review-api/internal/platform/transaction"
)

func starsPayment(charge string, telegramID int64, subscription uuid.UUID, paidAt time.Time) contract.StarsPayment {
	return contract.StarsPayment{
		ChargeID: charge, Currency: "XTR", Payload: domain.NewPayload(subscription), TelegramID: telegramID,
		Amount: contract.PriceStars, PaidAt: paidAt, ExpiresAt: paidAt.Add(contract.Period),
	}
}

func TestRecordStarsPayment(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	refund := command.NewRecordStarsRefundHandler(repo)
	user := d.user(1)
	subscription := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)

	if access, err := repo.Access(d.ctx, user); err != nil || access.Active || access.PaidUntil != nil {
		t.Fatalf("before: access = %+v, %v", access, err)
	}
	first := starsPayment("c1", 1, subscription, now.Add(-29*24*time.Hour))
	receipt, err := record.Handle(d.ctx, first)
	if err != nil || !receipt.First || !receipt.PaidUntil.Equal(first.ExpiresAt) {
		t.Fatalf("first: receipt = %+v, %v", receipt, err)
	}
	again, err := record.Handle(d.ctx, first)
	if err != nil || !again.First || !again.PaidUntil.Equal(receipt.PaidUntil) {
		t.Fatalf("repeated: receipt = %+v, %v", again, err)
	}
	if n := d.count(`SELECT COUNT(*) FROM ultimate_payments`); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	stored, err := repo.Find(d.ctx, contract.ProviderStars, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.UserID != user || stored.SubscriptionID == nil || *stored.SubscriptionID != subscription ||
		stored.TelegramID == nil || *stored.TelegramID != 1 || stored.Amount != 50 || stored.Currency != "XTR" ||
		!stored.PaidAt.Equal(first.PaidAt) || !stored.ExpiresAt.Equal(first.ExpiresAt) || stored.RefundedAt != nil {
		t.Fatalf("stored = %+v", stored)
	}

	renewal := starsPayment("c2", 1, subscription, now)
	receipt, err = record.Handle(d.ctx, renewal)
	if err != nil || receipt.First || !receipt.PaidUntil.Equal(renewal.ExpiresAt) {
		t.Fatalf("renewal: receipt = %+v, %v", receipt, err)
	}
	if charge, err := repo.FirstCharge(d.ctx, user, subscription); err != nil || charge != "c1" {
		t.Fatalf("first charge = %q, %v", charge, err)
	}
	if owner, ok, err := repo.SubscriptionOwner(d.ctx, subscription); err != nil || !ok || owner != user {
		t.Fatalf("owner = %v, %v, %v", owner, ok, err)
	}
	if _, ok, err := repo.SubscriptionOwner(d.ctx, uuid.New()); err != nil || ok {
		t.Fatalf("unknown subscription: %v, %v", ok, err)
	}
	access, err := repo.Access(d.ctx, user)
	if err != nil || !access.Active || access.Provider != contract.ProviderStars ||
		!access.PaidUntil.Equal(renewal.ExpiresAt) || !access.StarsUntil.Equal(renewal.ExpiresAt) {
		t.Fatalf("renewed: access = %+v, %v", access, err)
	}

	for _, charge := range []string{"c1", "c2"} {
		if err := refund.Handle(d.ctx, charge); err != nil {
			t.Fatal(err)
		}
	}
	if access, err := repo.Access(d.ctx, user); err != nil || access.Active || access.PaidUntil != nil {
		t.Fatalf("refunded: access = %+v, %v", access, err)
	}
	if receipt, err := record.Handle(d.ctx, renewal); err != nil || receipt != (contract.StarsReceipt{}) {
		t.Fatalf("delivered again after a refund: receipt = %+v, %v", receipt, err)
	}
	stored, err = repo.Find(d.ctx, contract.ProviderStars, "c2")
	if err != nil || stored.RefundedAt == nil {
		t.Fatalf("refunded: stored = %+v, %v", stored, err)
	}
	if err := repo.MarkRefunded(d.ctx, contract.ProviderStars, "c2", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if later, err := repo.Find(d.ctx, contract.ProviderStars, "c2"); err != nil || !later.RefundedAt.Equal(*stored.RefundedAt) {
		t.Fatalf("second refund moved refunded_at: %+v, %v", later, err)
	}
	if err := refund.Handle(d.ctx, "unknown"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("unknown refund = %v", err)
	}
}

// A lapsed subscription can be bought again through its old link, so one id may hold several runs.
func TestFirstChargeOfRun(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	now := time.Now().Truncate(time.Second)
	const day = 24 * time.Hour
	type step struct {
		charge      string
		paidAgo     time.Duration
		first       bool
		firstCharge string
	}
	for i, tc := range []struct {
		name string
		// before is stored without looking at the receipt: its period is over.
		before []step
		steps  []step
		refund string
	}{
		{name: "first payment", steps: []step{{"a1", 0, true, "a1"}}},
		{name: "renewal on time", steps: []step{{"b1", 29 * day, true, "b1"}, {"b2", 0, false, "b1"}}},
		{name: "renewal inside the grace day", before: []step{{charge: "c1", paidAgo: 30*day + 23*time.Hour}},
			steps: []step{{"c2", 0, false, "c1"}}},
		{name: "after the grace day", before: []step{{charge: "d1", paidAgo: 31 * day}},
			steps: []step{{"d2", 0, true, "d2"}}},
		{name: "old link 10 days after the end, then a renewal",
			before: []step{{charge: "e1", paidAgo: 99 * day}, {charge: "e2", paidAgo: 69 * day}},
			steps:  []step{{"e3", 29 * day, true, "e3"}, {"e4", 0, false, "e3"}}},
		{name: "refunded charge stays in the run", before: []step{{charge: "f1", paidAgo: 30 * day}}, refund: "f1",
			steps: []step{{"f2", 0, false, "f1"}}},
	} {
		telegramID := int64(i + 1)
		user := d.user(i + 1)
		subscription := uuid.New()
		for _, s := range tc.before {
			if _, err := record.Handle(d.ctx, starsPayment(s.charge, telegramID, subscription, now.Add(-s.paidAgo))); err != nil {
				t.Fatalf("%s: %s: %v", tc.name, s.charge, err)
			}
		}
		if tc.refund != "" {
			if err := repo.MarkRefunded(d.ctx, contract.ProviderStars, tc.refund, now); err != nil {
				t.Fatal(err)
			}
		}
		for _, s := range tc.steps {
			p := starsPayment(s.charge, telegramID, subscription, now.Add(-s.paidAgo))
			for range 2 {
				receipt, err := record.Handle(d.ctx, p)
				if err != nil || receipt.First != s.first || !receipt.PaidUntil.Equal(p.ExpiresAt) {
					t.Errorf("%s: %s: receipt = %+v, %v", tc.name, s.charge, receipt, err)
				}
			}
			if charge, err := repo.FirstCharge(d.ctx, user, subscription); err != nil || charge != s.firstCharge {
				t.Errorf("%s: after %s: first charge = %q, %v", tc.name, s.charge, charge, err)
			}
		}
		// Deliveries of earlier charges answer as before, whatever came after them.
		for _, s := range tc.steps {
			p := starsPayment(s.charge, telegramID, subscription, now.Add(-s.paidAgo))
			receipt, err := record.Handle(d.ctx, p)
			if err != nil || receipt.First != s.first || !receipt.PaidUntil.Equal(p.ExpiresAt) {
				t.Errorf("%s: %s again: receipt = %+v, %v", tc.name, s.charge, receipt, err)
			}
		}
	}
}

func TestReceiptIsAboutItsPayment(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	d.user(1)
	now := time.Now().Truncate(time.Second)
	refunded := starsPayment("c1", 1, uuid.New(), now.Add(-time.Hour))
	ended := starsPayment("c0", 1, uuid.New(), now.Add(-30*24*time.Hour))
	active := starsPayment("c2", 1, uuid.New(), now)
	for _, p := range []contract.StarsPayment{ended, refunded, active} {
		if _, err := record.Handle(d.ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.MarkRefunded(d.ctx, contract.ProviderStars, "c1", now); err != nil {
		t.Fatal(err)
	}
	for _, p := range []contract.StarsPayment{ended, refunded} {
		if receipt, err := record.Handle(d.ctx, p); err != nil || receipt != (contract.StarsReceipt{}) {
			t.Errorf("%s: receipt = %+v, %v, want empty", p.ChargeID, receipt, err)
		}
	}
	if receipt, err := record.Handle(d.ctx, active); err != nil || !receipt.First || !receipt.PaidUntil.Equal(active.ExpiresAt) {
		t.Errorf("active: receipt = %+v, %v", receipt, err)
	}
}

func TestRecordStarsPaymentRefusals(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	d.user(1)
	for name, tc := range map[string]struct {
		change func(*contract.StarsPayment)
		want   error
	}{
		"unknown payer": {func(p *contract.StarsPayment) { p.TelegramID = 999 }, contract.ErrNotFound},
		"payload":       {func(p *contract.StarsPayment) { p.Payload = "gift:1" }, contract.ErrForeignInvoice},
		"currency":      {func(p *contract.StarsPayment) { p.Currency = "RUB" }, contract.ErrForeignInvoice},
		"no charge":     {func(p *contract.StarsPayment) { p.ChargeID = "" }, contract.ErrInvalid},
		"no amount":     {func(p *contract.StarsPayment) { p.Amount = 0 }, contract.ErrInvalid},
		"no date":       {func(p *contract.StarsPayment) { p.PaidAt = time.Time{} }, contract.ErrInvalid},
	} {
		p := starsPayment("c1", 1, uuid.New(), time.Now())
		tc.change(&p)
		if _, err := record.Handle(d.ctx, p); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if n := d.count(`SELECT COUNT(*) FROM ultimate_payments`); n != 0 {
		t.Fatalf("rows = %d, want 0", n)
	}
	err := transaction.NewPgxManager(d.pool).WithinTransaction(d.ctx, func(ctx context.Context) error {
		return repo.LockUser(ctx, uuid.New())
	})
	if !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("lock of an unknown user = %v", err)
	}
}

func TestRecordStarsPaymentWithoutExpiration(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	user := d.user(1)

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	p := starsPayment("c1", 1, uuid.New(), time.Now().Truncate(time.Second))
	p.ExpiresAt = time.Time{}
	for range 2 {
		receipt, err := record.Handle(d.ctx, p)
		if err != nil || !receipt.PaidUntil.Equal(p.PaidAt.Add(30*24*time.Hour)) {
			t.Fatalf("receipt = %+v, %v", receipt, err)
		}
	}
	if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
		t.Fatalf("errors in the log = %d, want 1: %s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "payment_id=c1") || !strings.Contains(logs.String(), user.String()) {
		t.Fatalf("log = %s", logs.String())
	}
}

func TestRecordStarsPaymentInParallel(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	record := command.NewRecordStarsPaymentHandler(repo, repo, transaction.NewPgxManager(d.pool))
	user := d.user(1)
	now := time.Now().Truncate(time.Second)
	subscription := uuid.New()

	// Four deliveries of the first charge together with one of the renewal.
	payments := []contract.StarsPayment{starsPayment("c2", 1, subscription, now)}
	for range 4 {
		payments = append(payments, starsPayment("c1", 1, subscription, now.Add(-29*24*time.Hour)))
	}
	errs := make([]error, len(payments))
	var wg sync.WaitGroup
	for i, p := range payments {
		wg.Go(func() {
			receipt, err := record.Handle(d.ctx, p)
			if err == nil && p.ChargeID == "c1" && !receipt.First {
				err = fmt.Errorf("receipt = %+v", receipt)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if n := d.count(`SELECT COUNT(*) FROM ultimate_payments WHERE user_id = $1`, user); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	if access, err := repo.Access(d.ctx, user); err != nil || !access.PaidUntil.Equal(now.Add(contract.Period)) {
		t.Fatalf("access = %+v, %v", access, err)
	}
}

func TestAccessBorders(t *testing.T) {
	d := newTestDB(t)
	d.up(55)
	repo := postgres.NewRepository(d.pool)
	for i, tc := range []struct {
		hours int
		want  bool
	}{{1, true}, {-23, true}, {-25, false}} {
		user := d.user(i + 1)
		d.pay(user, tc.hours, false)
		access, err := repo.Access(d.ctx, user)
		if err != nil || access.Active != tc.want || (access.PaidUntil != nil) != tc.want || access.StarsUntil != nil {
			t.Errorf("%d hours: access = %+v, %v", tc.hours, access, err)
		}
		if tc.want && access.Provider != contract.ProviderYooKassa {
			t.Errorf("%d hours: provider = %q", tc.hours, access.Provider)
		}
	}
}
