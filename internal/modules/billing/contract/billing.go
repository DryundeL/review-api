// Package contract holds the types and errors of paid subscriptions shared with the bot and the app.
package contract

import (
	"errors"
	"time"
)

const (
	ProviderStars    = "stars"
	ProviderYooKassa = "yookassa"

	CurrencyStars = "XTR"
	PriceStars    = 50

	CurrencyRUB = "RUB"
	PriceCard   = 9900 // kopecks

	// Period is the only subscription period Telegram accepts.
	Period = 30 * 24 * time.Hour
)

var (
	ErrInvalid  = errors.New("invalid")
	ErrNotFound = errors.New("not found")
	// ErrAlreadyActive: too many paid days are left to buy again.
	ErrAlreadyActive = errors.New("already active")
	// ErrForeignInvoice: the payment is not for an invoice of this module.
	ErrForeignInvoice = errors.New("foreign invoice")
	// ErrLinkUsed: another person already paid with this link.
	ErrLinkUsed        = errors.New("link already used")
	ErrAlreadyRefunded = errors.New("already refunded")
	// ErrRefundCanceled: YooKassa refused the refund and answers the same for a day.
	ErrRefundCanceled = errors.New("refund canceled")
	// ErrPaymentPending: YooKassa does not show the payment as finished yet.
	ErrPaymentPending = errors.New("payment is not finished")
	ErrLimited        = errors.New("too many payment links")
	ErrUnavailable    = errors.New("payment unavailable")
)

type StarsInvoice struct {
	Title, Description, Payload string
	Price                       int
	Period                      time.Duration
}

type StarsPreCheckout struct {
	TelegramID        int64
	Currency, Payload string
}

type StarsPayment struct {
	ChargeID, Currency, Payload string
	TelegramID                  int64
	Amount                      int
	PaidAt                      time.Time // zero when Telegram sent no date
	ExpiresAt                   time.Time // zero when Telegram sent no expiration
}

// StarsReceipt is about the recorded payment itself, not the user's other payments. It is empty
// when the payment gives no access: it was refunded or its period is over.
type StarsReceipt struct {
	// First: the payment starts a subscription and does not renew one. Paying through an old
	// link after a break starts a new subscription with the same id.
	First     bool
	PaidUntil time.Time
}

type StarTransaction struct {
	StarsPayment
	Refund bool
}
