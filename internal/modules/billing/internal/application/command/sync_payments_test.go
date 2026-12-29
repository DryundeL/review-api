package command

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
)

// syncWorld keeps stored payments in order; pages are the answers of Telegram.
type syncWorld struct {
	ports.Payments
	ports.StarsGateway
	ports.CardGateway
	pages     []starsPage
	offsets   []int
	starsErr  error
	stored    []string
	cardIDs   []string
	cardSince time.Time
	cardErr   error
	badCard   string
	pending   string // a card payment YooKassa still shows as pending
	asked     []string
	refundAt  time.Time
}

type starsPage struct {
	found []contract.StarTransaction
	read  int
}

func (w *syncWorld) StarTransactions(_ context.Context, offset, limit int) ([]contract.StarTransaction, int, error) {
	w.offsets = append(w.offsets, offset)
	page := len(w.offsets) - 1
	if limit != 100 || page >= len(w.pages) {
		return nil, 0, w.starsErr
	}
	return w.pages[page].found, w.pages[page].read, nil
}

func (w *syncWorld) Succeeded(_ context.Context, since time.Time) ([]string, error) {
	w.cardSince = since
	return w.cardIDs, w.cardErr
}

func (w *syncWorld) Payment(_ context.Context, id string) (ports.CardPayment, error) {
	w.asked = append(w.asked, id)
	if id == w.badCard {
		return ports.CardPayment{}, errors.New("api down")
	}
	if id == w.pending {
		return ports.CardPayment{ID: id, Status: "pending"}, nil
	}
	return ports.CardPayment{ID: id, Status: "canceled"}, nil
}

func (w *syncWorld) Find(_ context.Context, _, id string) (domain.Payment, error) {
	if slices.Contains(w.stored, id) {
		return domain.Payment{ID: id, ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	return domain.Payment{}, contract.ErrNotFound
}

func (w *syncWorld) SubscriptionOwner(context.Context, uuid.UUID) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}

func (w *syncWorld) LockUser(context.Context, uuid.UUID) error { return nil }

func (w *syncWorld) Insert(_ context.Context, p domain.Payment) (bool, error) {
	if p.ID == "poison" {
		return false, errors.New("constraint")
	}
	w.stored = append(w.stored, p.ID)
	return true, nil
}

func (w *syncWorld) FirstCharge(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "", nil
}

func (w *syncWorld) MarkRefunded(_ context.Context, _, _ string, at time.Time) error {
	w.refundAt = at
	return contract.ErrNotFound
}

func (w *syncWorld) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (w *syncWorld) sync(cards ports.CardGateway) error {
	users := fakeUsers{42: uuid.New()}
	return NewSyncPaymentsHandler(w, cards, users, w, w).Handle(context.Background())
}

func starTransaction(id string, refund bool) contract.StarTransaction {
	return contract.StarTransaction{Refund: refund, StarsPayment: contract.StarsPayment{
		ChargeID: id, Currency: "XTR", Payload: domain.NewPayload(uuid.New()), TelegramID: 42, Amount: 50,
		PaidAt: time.Now(), ExpiresAt: time.Now().Add(contract.Period),
	}}
}

func TestSyncStarsPages(t *testing.T) {
	t.Parallel()
	// A page without payments of ours is not the last one, and a refund comes pages after its payment.
	w := &syncWorld{pages: []starsPage{
		{found: []contract.StarTransaction{starTransaction("c1", false), starTransaction("c2", false)}, read: 100},
		{read: 100},
		{found: []contract.StarTransaction{starTransaction("c1", true), starTransaction("c3", false)}, read: 99},
	}}
	if err := w.sync(nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.offsets, []int{0, 100, 200}) || !slices.Equal(w.stored, []string{"c2", "c3"}) {
		t.Fatalf("offsets = %v, stored = %v", w.offsets, w.stored)
	}
}

func TestSyncRefundWithoutDate(t *testing.T) {
	t.Parallel()
	refund := starTransaction("c1", true)
	refund.PaidAt = time.Time{}
	w := &syncWorld{pages: []starsPage{{found: []contract.StarTransaction{refund}, read: 1}}}
	if err := w.sync(nil); err != nil {
		t.Fatal(err)
	}
	if age := time.Since(w.refundAt); age < 0 || age > time.Minute {
		t.Fatalf("refunded at %v, want now", w.refundAt)
	}
}

func TestSyncStoresNothingFromHalfOfTheHistory(t *testing.T) {
	t.Parallel()
	down := errors.New("telegram down")
	w := &syncWorld{
		pages:    []starsPage{{found: []contract.StarTransaction{starTransaction("c1", false)}, read: 100}},
		starsErr: down, cardIDs: []string{testPaymentID},
	}
	if err := w.sync(w); !errors.Is(err, down) {
		t.Fatalf("err = %v", err)
	}
	if len(w.stored) != 0 {
		t.Fatalf("stored = %v", w.stored)
	}
	if !slices.Equal(w.asked, w.cardIDs) {
		t.Fatalf("card payments asked = %v, want them checked without Telegram", w.asked)
	}
}

func TestSyncSkipsAPendingCardPayment(t *testing.T) {
	t.Parallel()
	ids := []string{testPaymentID, testPaymentID[:35] + "0"}
	w := &syncWorld{pages: []starsPage{{}}, cardIDs: ids, pending: ids[0]}
	if err := w.sync(w); err != nil {
		t.Fatalf("err = %v, want nil: the next check finds it", err)
	}
	if !slices.Equal(w.asked, ids) {
		t.Fatalf("asked = %v, want %v", w.asked, ids)
	}
}

func TestSyncGoesOnAfterAFailure(t *testing.T) {
	t.Parallel()
	ids := make([]string, 3)
	for i := range ids {
		ids[i] = fmt.Sprintf("%s%d", testPaymentID[:35], i)
	}
	w := &syncWorld{
		pages: []starsPage{{read: 2, found: []contract.StarTransaction{
			starTransaction("poison", false), starTransaction("c2", false),
		}}},
		cardIDs: ids, badCard: ids[0],
	}
	err := w.sync(w)
	if err == nil || !strings.Contains(err.Error(), "stars") || !strings.Contains(err.Error(), "card") {
		t.Fatalf("err = %v, want both failures", err)
	}
	if !slices.Equal(w.stored, []string{"c2"}) || !slices.Equal(w.asked, ids) {
		t.Fatalf("stored = %v, asked = %v", w.stored, w.asked)
	}
	if age := time.Since(w.cardSince); age < 72*time.Hour || age > 73*time.Hour {
		t.Fatalf("card payments since %v ago", age)
	}
}
