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
	StarTransactions(ctx context.Context, offset, limit int) ([]contract.StarTransaction, error)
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
