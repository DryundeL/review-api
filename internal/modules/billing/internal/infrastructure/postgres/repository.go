package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) UserID(ctx context.Context, telegramID int64) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.queryRow(ctx, `SELECT id FROM users WHERE telegram_id = $1`, telegramID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, contract.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find payer: %w", err)
	}
	return id, nil
}

func (r *Repository) LockUser(ctx context.Context, userID uuid.UUID) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return errors.New("lock user: no transaction")
	}
	var locked int
	err := tx.QueryRow(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	return nil
}

// Access leaves the question who is active to the view ultimate_users.
func (r *Repository) Access(ctx context.Context, userID uuid.UUID) (ports.Access, error) {
	access := ports.Access{Active: true}
	err := r.queryRow(ctx, `
		SELECT p.provider, p.expires_at, (
			SELECT MAX(s.expires_at) FROM ultimate_payments s
			WHERE s.user_id = $1 AND s.provider = 'stars' AND s.refunded_at IS NULL)
		FROM ultimate_payments p
		WHERE p.user_id = $1 AND p.refunded_at IS NULL
			AND EXISTS (SELECT 1 FROM ultimate_users u WHERE u.user_id = $1)
		ORDER BY p.expires_at DESC, p.paid_at DESC
		LIMIT 1`, userID).Scan(&access.Provider, &access.PaidUntil, &access.StarsUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.Access{}, nil
	}
	if err != nil {
		return ports.Access{}, fmt.Errorf("read ultimate access: %w", err)
	}
	return access, nil
}

func (r *Repository) LastPaidUntil(ctx context.Context, userID uuid.UUID) (*time.Time, error) {
	var until *time.Time
	err := r.queryRow(ctx, `SELECT MAX(expires_at) FROM ultimate_payments
		WHERE user_id = $1 AND refunded_at IS NULL`, userID).Scan(&until)
	if err != nil {
		return nil, fmt.Errorf("read last paid period: %w", err)
	}
	return until, nil
}

func (r *Repository) SubscriptionOwner(ctx context.Context, subscriptionID uuid.UUID) (uuid.UUID, bool, error) {
	var owner uuid.UUID
	err := r.queryRow(ctx, `SELECT user_id FROM ultimate_payments WHERE subscription_id = $1
		ORDER BY paid_at, payment_id LIMIT 1`, subscriptionID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find subscription owner: %w", err)
	}
	return owner, true, nil
}

func (r *Repository) Insert(ctx context.Context, p domain.Payment) (bool, error) {
	tag, err := r.exec(ctx, `
		INSERT INTO ultimate_payments (provider, payment_id, subscription_id, user_id, telegram_id, amount, currency, paid_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (provider, payment_id) DO NOTHING`,
		p.Provider, p.ID, p.SubscriptionID, p.UserID, p.TelegramID, p.Amount, p.Currency, p.PaidAt, p.ExpiresAt)
	if err != nil {
		return false, fmt.Errorf("insert ultimate payment: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *Repository) Find(ctx context.Context, provider, paymentID string) (domain.Payment, error) {
	var p domain.Payment
	err := r.queryRow(ctx, `
		SELECT provider, payment_id, subscription_id, user_id, telegram_id, amount, currency, paid_at, expires_at, refunded_at
		FROM ultimate_payments WHERE provider = $1 AND payment_id = $2`, provider, paymentID,
	).Scan(&p.Provider, &p.ID, &p.SubscriptionID, &p.UserID, &p.TelegramID, &p.Amount, &p.Currency,
		&p.PaidAt, &p.ExpiresAt, &p.RefundedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Payment{}, contract.ErrNotFound
	}
	if err != nil {
		return domain.Payment{}, fmt.Errorf("find ultimate payment: %w", err)
	}
	return p, nil
}

func (r *Repository) FirstCharge(ctx context.Context, userID, subscriptionID uuid.UUID) (string, error) {
	var charge string
	// A charge starts a run when no earlier one reaches it, the grace day included. Refunded ones count.
	err := r.queryRow(ctx, `
		SELECT p.payment_id FROM ultimate_payments p
		WHERE p.subscription_id = $2 AND p.user_id = $1 AND NOT EXISTS (
			SELECT 1 FROM ultimate_payments e
			WHERE e.subscription_id = $2 AND e.user_id = $1
				AND (e.paid_at, e.payment_id) < (p.paid_at, p.payment_id)
				AND e.expires_at > p.paid_at - interval '1 day')
		ORDER BY p.paid_at DESC, p.payment_id DESC
		LIMIT 1`, userID, subscriptionID).Scan(&charge)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", contract.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("find first charge: %w", err)
	}
	return charge, nil
}

func (r *Repository) MarkRefunded(ctx context.Context, provider, paymentID string, at time.Time) error {
	tag, err := r.exec(ctx, `UPDATE ultimate_payments SET refunded_at = COALESCE(refunded_at, $3)
		WHERE provider = $1 AND payment_id = $2`, provider, paymentID, at)
	if err != nil {
		return fmt.Errorf("mark payment refunded: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *Repository) exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Exec(ctx, sql, args...)
	}
	return r.pool.Exec(ctx, sql, args...)
}

func (r *Repository) queryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}
