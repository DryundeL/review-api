package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/domain"
)

// StarsGateway is the Telegram Bot API.
type StarsGateway interface {
	CreateInvoiceLink(ctx context.Context, invoice contract.StarsInvoice) (string, error)
	// RefundStars returns contract.ErrAlreadyRefunded for a charge refunded before.
	RefundStars(ctx context.Context, telegramID int64, chargeID string) error
	CancelStarsRenewal(ctx context.Context, telegramID int64, chargeID string) error
	// StarTransactions returns payments and refunds from one page of the bot's history, oldest first.
	// read is the size of the page with everything else: less than limit means the last page.
	StarTransactions(ctx context.Context, offset, limit int) (found []contract.StarTransaction, read int, err error)
}

// CardPayment is a payment as YooKassa reports it.
type CardPayment struct {
	ID, Status, Currency string    // Status is YooKassa's: pending, waiting_for_capture, succeeded, canceled
	Amount, Refunded     int       // kopecks
	UserID               uuid.UUID // from metadata.user_id; uuid.Nil when absent
	PaidAt               time.Time // captured_at
}

// CardGateway is the YooKassa API.
type CardGateway interface {
	// Create starts a payment for one period and returns the page where the user pays.
	Create(ctx context.Context, userID uuid.UUID) (confirmationURL string, err error)
	// Payment returns contract.ErrNotFound for an unknown id.
	Payment(ctx context.Context, id string) (CardPayment, error)
	// Refund returns everything not refunded yet; the status is pending, succeeded or canceled.
	Refund(ctx context.Context, payment CardPayment) (status string, err error)
	// Succeeded returns the ids of payments captured since then, the earliest created first.
	Succeeded(ctx context.Context, since time.Time) ([]string, error)
}

// Access is the current subscription; it is empty without one. In the extra day after the
// paid period Active is true and PaidUntil is in the past.
type Access struct {
	Active                bool
	Provider              string
	PaidUntil, StarsUntil *time.Time
}

type Payments interface {
	Access(ctx context.Context, userID uuid.UUID) (Access, error)
	// LastPaidUntil is the end of the last period that is not refunded, however long ago it was; nil without one.
	LastPaidUntil(ctx context.Context, userID uuid.UUID) (*time.Time, error)
	SubscriptionOwner(ctx context.Context, subscriptionID uuid.UUID) (uuid.UUID, bool, error)
	// LockUser serializes the payments of one user until the transaction ends; contract.ErrNotFound if there is none.
	LockUser(ctx context.Context, userID uuid.UUID) error
	// Insert reports false when the payment is already stored.
	Insert(ctx context.Context, payment domain.Payment) (bool, error)
	Find(ctx context.Context, provider, paymentID string) (domain.Payment, error)
	// FirstCharge returns the charge that started the latest uninterrupted run of the subscription
	// id for this user. Telegram knows the current subscription by it.
	FirstCharge(ctx context.Context, userID, subscriptionID uuid.UUID) (string, error)
	// MarkRefunded keeps an earlier refund time.
	MarkRefunded(ctx context.Context, provider, paymentID string, at time.Time) error
}

type Users interface {
	// UserID returns contract.ErrNotFound for an unknown Telegram id.
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

type LinkLimiter interface {
	Allow(ctx context.Context, userID uuid.UUID) (bool, error)
}
