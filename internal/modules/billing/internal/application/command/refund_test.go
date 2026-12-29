package command

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

// refundWorld is the storage and both providers; calls keeps the order of what was done.
type refundWorld struct {
	ports.Payments
	ports.StarsGateway
	ports.CardGateway
	stored             domain.Payment
	card               ports.CardPayment
	cardStatus         string
	cancelErr, markErr error
	refundErr, cardErr error
	calls              []string
	onRefund           func()
}

func (w *refundWorld) Find(_ context.Context, provider, id string) (domain.Payment, error) {
	if provider != w.stored.Provider || id != w.stored.ID {
		return domain.Payment{}, contract.ErrNotFound
	}
	return w.stored, nil
}

func (w *refundWorld) FirstCharge(_ context.Context, userID, subscriptionID uuid.UUID) (string, error) {
	if userID != w.stored.UserID || subscriptionID != *w.stored.SubscriptionID {
		return "", contract.ErrNotFound
	}
	return "first", nil
}

func (w *refundWorld) MarkRefunded(ctx context.Context, provider, id string, at time.Time) error {
	w.calls = append(w.calls, "mark "+provider+" "+id)
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("marking without a time limit")
	}
	if w.markErr == nil && w.stored.RefundedAt == nil {
		w.stored.RefundedAt = &at
	}
	return w.markErr
}

func (w *refundWorld) CancelStarsRenewal(_ context.Context, telegramID int64, chargeID string) error {
	if telegramID != 42 {
		return errors.New("another payer")
	}
	w.calls = append(w.calls, "cancel "+chargeID)
	return w.cancelErr
}

func (w *refundWorld) RefundStars(_ context.Context, telegramID int64, chargeID string) error {
	if telegramID != 42 {
		return errors.New("another payer")
	}
	w.calls = append(w.calls, "refund "+chargeID)
	if w.onRefund != nil {
		w.onRefund()
	}
	return w.refundErr
}

func (w *refundWorld) Payment(_ context.Context, id string) (ports.CardPayment, error) {
	w.calls = append(w.calls, "read "+id)
	return w.card, w.cardErr
}

func (w *refundWorld) Refund(_ context.Context, p ports.CardPayment) (string, error) {
	w.calls = append(w.calls, "refund "+p.ID)
	if w.onRefund != nil {
		w.onRefund()
	}
	return w.cardStatus, w.refundErr
}

func (w *refundWorld) check(t *testing.T, name string, want RefundResult, wantErr error, marked bool, calls ...string) {
	t.Helper()
	w.calls = nil
	got, err := NewRefundHandler(w, w, w).Handle(context.Background(), w.stored.Provider, w.stored.ID)
	if got != want || !errors.Is(err, wantErr) {
		t.Errorf("%s: %+v, %v, want %+v, %v", name, got, err, want, wantErr)
	}
	if (w.stored.RefundedAt != nil) != marked || !slices.Equal(w.calls, calls) {
		t.Errorf("%s: refunded at %v, calls %q, want %q", name, w.stored.RefundedAt, w.calls, calls)
	}
}

func starsWorld() *refundWorld {
	return &refundWorld{stored: domain.Payment{
		Provider: contract.ProviderStars, ID: "c2", UserID: uuid.New(),
		SubscriptionID: new(uuid.New()), TelegramID: new(int64(42)),
	}}
}

func TestRefundStars(t *testing.T) {
	t.Parallel()
	down := errors.New("down")
	const cancel, refund, mark = "cancel first", "refund c2", "mark stars c2"
	both, refundOnly := RefundResult{Refunded: true, RenewalStopped: true}, RefundResult{Refunded: true}

	w := starsWorld()
	w.check(t, "refund", both, nil, true, cancel, refund, mark)
	w.check(t, "repeated", both, nil, true, cancel)

	w = starsWorld()
	w.cancelErr = down
	w.check(t, "cancel failed", refundOnly, nil, true, cancel, refund, mark)
	w.check(t, "cancel failed again", refundOnly, nil, true, cancel)
	w.cancelErr = nil
	w.check(t, "cancel repeated", both, nil, true, cancel)

	w = starsWorld()
	w.refundErr = contract.ErrAlreadyRefunded
	w.check(t, "refunded in Telegram only", both, nil, true, cancel, refund, mark)

	w = starsWorld()
	w.refundErr = down
	w.check(t, "refund failed", RefundResult{}, contract.ErrUnavailable, false, cancel, refund)
	w.refundErr = nil
	w.check(t, "refund repeated", both, nil, true, cancel, refund, mark)

	w = starsWorld()
	w.markErr = down
	w.check(t, "not marked", RefundResult{}, down, false, cancel, refund, mark)
	w.markErr, w.refundErr = nil, contract.ErrAlreadyRefunded
	w.check(t, "mark repeated", both, nil, true, cancel, refund, mark)

	// Telegram told the bot about a refund made elsewhere.
	w = starsWorld()
	w.stored.RefundedAt = new(time.Now())
	w.check(t, "marked by the bot", both, nil, true, cancel)
}

// slowCancel hangs until its context ends.
type slowCancel struct{ *refundWorld }

func (s slowCancel) CancelStarsRenewal(ctx context.Context, _ int64, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

func (s slowCancel) RefundStars(ctx context.Context, telegramID int64, chargeID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.refundWorld.RefundStars(ctx, telegramID, chargeID)
}

func TestRefundStarsWhenCancelHangs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := starsWorld()
		got, err := NewRefundHandler(w, slowCancel{w}, nil).Handle(t.Context(), w.stored.Provider, w.stored.ID)
		if err != nil || got != (RefundResult{Refunded: true}) || w.stored.RefundedAt == nil {
			t.Fatalf("%+v, %v, refunded at %v", got, err, w.stored.RefundedAt)
		}
	})
}

func TestRefundCard(t *testing.T) {
	t.Parallel()
	down := errors.New("down")
	const read, refund, mark = "read " + testPaymentID, "refund " + testPaymentID, "mark yookassa " + testPaymentID
	done := RefundResult{Refunded: true}
	world := func(refunded int, status string) *refundWorld {
		return &refundWorld{
			stored:     domain.Payment{Provider: contract.ProviderYooKassa, ID: testPaymentID, UserID: uuid.New()},
			card:       ports.CardPayment{ID: testPaymentID, Status: "succeeded", Currency: "RUB", Amount: 9900, Refunded: refunded},
			cardStatus: status,
		}
	}

	w := world(0, "succeeded")
	w.check(t, "succeeded", done, nil, true, read, refund, mark)
	w.check(t, "repeated", done, nil, true)

	world(9900, "").check(t, "refunded in full before", done, nil, true, read, mark)
	world(5000, "succeeded").check(t, "the rest of a partial refund", done, nil, true, read, refund, mark)

	w = world(0, "pending")
	w.check(t, "pending", RefundResult{}, nil, false, read, refund)
	w.card.Refunded = 9900
	w.check(t, "pending has finished", done, nil, true, read, mark)

	// YooKassa repeats a canceled answer for a day, then the same key starts a new refund.
	w = world(0, "canceled")
	w.check(t, "canceled", RefundResult{}, contract.ErrRefundCanceled, false, read, refund)
	w.check(t, "canceled, repeated", RefundResult{}, contract.ErrRefundCanceled, false, read, refund)
	w.cardStatus = "succeeded"
	w.check(t, "canceled, a day later", done, nil, true, read, refund, mark)

	world(0, "odd").check(t, "unknown status", RefundResult{}, contract.ErrUnavailable, false, read, refund)

	w = world(0, "")
	w.refundErr = down
	w.check(t, "refund failed", RefundResult{}, contract.ErrUnavailable, false, read, refund)

	// Our row exists, so a payment missing at YooKassa is not a 404 of ours.
	w = world(0, "")
	w.cardErr = contract.ErrNotFound
	w.check(t, "unknown to yookassa", RefundResult{}, contract.ErrUnavailable, false, read)

	w = world(0, "succeeded")
	w.markErr = down
	w.check(t, "not marked", RefundResult{}, down, false, read, refund, mark)
}

// An admin who closes the connection during the refund must not leave the access on.
func TestRefundIsMarkedAfterTheRequestEnds(t *testing.T) {
	t.Parallel()
	card := &refundWorld{
		stored:     domain.Payment{Provider: contract.ProviderYooKassa, ID: testPaymentID, UserID: uuid.New()},
		card:       ports.CardPayment{ID: testPaymentID, Status: "succeeded", Currency: "RUB", Amount: 9900},
		cardStatus: "succeeded",
	}
	for _, w := range []*refundWorld{starsWorld(), card} {
		ctx, cancel := context.WithCancel(t.Context())
		w.onRefund = cancel
		got, err := NewRefundHandler(w, w, w).Handle(ctx, w.stored.Provider, w.stored.ID)
		if err != nil || !got.Refunded || w.stored.RefundedAt == nil {
			t.Errorf("%s: %+v, %v, refunded at %v", w.stored.Provider, got, err, w.stored.RefundedAt)
		}
	}
}

// Not parallel: it replaces the default logger.
func TestRefundLogs(t *testing.T) {
	down := errors.New("down")
	stars := func(change func(*refundWorld)) *refundWorld {
		w := starsWorld()
		change(w)
		return w
	}
	for name, tc := range map[string]struct {
		world *refundWorld
		want  []string
	}{
		"not marked": {stars(func(w *refundWorld) { w.markErr = down }), []string{"level=ERROR", `"refunded but not marked"`}},
		"refund failed": {stars(func(w *refundWorld) { w.refundErr = down }),
			[]string{"level=ERROR", `"refund failed"`, "renewal_stopped=true"}},
		"canceled": {&refundWorld{
			stored: domain.Payment{Provider: contract.ProviderYooKassa, ID: testPaymentID, UserID: uuid.New()},
			card:   ports.CardPayment{ID: testPaymentID, Amount: 9900}, cardStatus: "canceled",
		}, []string{"level=WARN"}},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			defer slog.SetDefault(previous)
			w := tc.world
			if _, err := NewRefundHandler(w, w, w).Handle(t.Context(), w.stored.Provider, w.stored.ID); err == nil {
				t.Error("no error")
			}
			for _, want := range append(tc.want, "payment_id="+w.stored.ID, "user_id="+w.stored.UserID.String()) {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("no %s in the log: %s", want, logs.String())
				}
			}
		})
	}
}

func TestRefundUnknownPayment(t *testing.T) {
	t.Parallel()
	w := starsWorld()
	card := &refundWorld{stored: domain.Payment{Provider: contract.ProviderYooKassa, ID: testPaymentID}}
	for name, tc := range map[string]struct {
		world        *refundWorld
		cards        ports.CardGateway
		provider, id string
	}{
		"payment":       {w, w, contract.ProviderStars, "c9"},
		"provider":      {w, w, "paypal", "c2"},
		"card keys off": {card, nil, contract.ProviderYooKassa, testPaymentID},
	} {
		_, err := NewRefundHandler(tc.world, tc.world, tc.cards).Handle(context.Background(), tc.provider, tc.id)
		if !errors.Is(err, contract.ErrNotFound) || len(tc.world.calls) != 0 {
			t.Errorf("%s: err = %v, calls = %v", name, err, tc.world.calls)
		}
	}
}
