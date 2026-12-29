package command

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
)

const testPaymentID = "1da5c87d-0984-50e8-a7f3-8de646dd9ec9"

// noTx fails the test when a payment that must not be stored reaches the database.
type noTx struct{ t *testing.T }

func (n noTx) WithinTransaction(context.Context, func(context.Context) error) error {
	n.t.Error("unexpected transaction")
	return nil
}

func TestSyncCardPaymentIgnores(t *testing.T) {
	t.Parallel()
	valid := ports.CardPayment{
		ID: testPaymentID, Status: "succeeded", Currency: "RUB", Amount: 9900, UserID: uuid.New(), PaidAt: time.Now(),
	}
	apiDown, errAny := errors.New("api down"), errors.New("any")
	for name, tc := range map[string]struct {
		change func(*ports.CardPayment)
		apiErr error
		want   error
	}{
		"pending":             {change: func(p *ports.CardPayment) { p.Status = "pending" }},
		"waiting for capture": {change: func(p *ports.CardPayment) { p.Status = "waiting_for_capture" }},
		"canceled":            {change: func(p *ports.CardPayment) { p.Status = "canceled" }},
		"another currency":    {change: func(p *ports.CardPayment) { p.Currency = "USD" }},
		"no user id":          {change: func(p *ports.CardPayment) { p.UserID = uuid.Nil }},
		"unknown to yookassa": {apiErr: contract.ErrNotFound},
		"api error":           {apiErr: apiDown, want: apiDown},
		"no payment time":     {change: func(p *ports.CardPayment) { p.PaidAt = time.Time{} }, want: errAny},
	} {
		cards := &fakeCards{payment: valid, err: tc.apiErr}
		if tc.change != nil {
			tc.change(&cards.payment)
		}
		h := NewSyncCardPaymentHandler(cards, fakePayments{}, noTx{t})
		err := h.Handle(context.Background(), testPaymentID)
		if !errors.Is(err, tc.want) && (tc.want != errAny || err == nil) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestSyncCardPaymentChecksID(t *testing.T) {
	t.Parallel()
	cards := &fakeCards{}
	h := NewSyncCardPaymentHandler(cards, fakePayments{}, noTx{t})
	for _, id := range []string{
		"", "1", testPaymentID + "0", testPaymentID + "\n", testPaymentID[:35], strings.ToUpper(testPaymentID),
		"../refunds/" + testPaymentID[:25], "1da5c87d-0984-50e8-a7f3-8de646dd9e/9", "1da5c87d-0984-50e8-a7f3-8de646dd9%2f",
	} {
		if err := h.Handle(context.Background(), id); !errors.Is(err, contract.ErrInvalid) {
			t.Errorf("%q: err = %v", id, err)
		}
	}
	if cards.calls != 0 {
		t.Fatalf("requests = %d, want 0", cards.calls)
	}
}
