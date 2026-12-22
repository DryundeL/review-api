package write

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Load(ctx context.Context, key domain.Completion) (*domain.State, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return nil, contract.ErrInvalid
	}
	const q = `
		SELECT status, progress, rating, started_at, completed_at, updated_at
		FROM user_completions
		WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3
		FOR UPDATE`
	var s domain.State
	err := tx.QueryRow(ctx, q, key.UserID, key.Media.Type, key.Media.ID).
		Scan(&s.Status, &s.Progress, &s.Rating, &s.StartedAt, &s.CompletedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load library entry: %w", err)
	}
	return &s, nil
}

// Insert writes completed_at explicitly: its default exists only for the previous binary.
// On conflict the no-op update locks the existing row, so a following Load is sure to find it;
// DO NOTHING would let a parallel request remove the row in between. xmax is 0 only for a new row.
func (r *Repository) Insert(ctx context.Context, key domain.Completion, s domain.State) (bool, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return false, contract.ErrInvalid
	}
	const q = `
		INSERT INTO user_completions (user_id, reviewable_type, reviewable_id,
			status, progress, rating, started_at, completed_at, updated_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		ON CONFLICT (user_id, reviewable_type, reviewable_id)
		DO UPDATE SET created_at = user_completions.created_at
		RETURNING xmax = 0`
	var inserted bool
	err := tx.QueryRow(ctx, q, key.UserID, key.Media.Type, key.Media.ID,
		s.Status, s.Progress, s.Rating, s.StartedAt, s.CompletedAt, s.UpdatedAt).Scan(&inserted)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		// Unknown work (catalog check trigger) or a user deleted meanwhile.
		return false, contract.ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("insert library entry: %w", err)
	}
	return inserted, nil
}

func (r *Repository) Update(ctx context.Context, key domain.Completion, s domain.State) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	const q = `
		UPDATE user_completions
		SET status = $4, progress = $5, rating = $6, started_at = $7, completed_at = $8, updated_at = $9
		WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3`
	if _, err := tx.Exec(ctx, q, key.UserID, key.Media.Type, key.Media.ID,
		s.Status, s.Progress, s.Rating, s.StartedAt, s.CompletedAt, s.UpdatedAt); err != nil {
		return fmt.Errorf("update library entry: %w", err)
	}
	return nil
}

func (r *Repository) LastEvent(ctx context.Context, key domain.Completion) (*domain.Event, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return nil, contract.ErrInvalid
	}
	const q = `
		SELECT id, from_status, from_progress, from_rating, from_started_at, from_completed_at,
			COALESCE(from_updated_at, occurred_at), to_status, to_progress, to_rating, source, occurred_at
		FROM library_events
		WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3
		ORDER BY id DESC
		LIMIT 1`
	var (
		e          domain.Event
		fromStatus *domain.Status
		from       domain.State
	)
	err := tx.QueryRow(ctx, q, key.UserID, key.Media.Type, key.Media.ID).Scan(&e.ID,
		&fromStatus, &from.Progress, &from.Rating, &from.StartedAt, &from.CompletedAt, &from.UpdatedAt, &e.To.Status, &e.To.Progress, &e.To.Rating, &e.Source, &e.OccurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("last library event: %w", err)
	}
	if fromStatus != nil {
		from.Status = *fromStatus
		e.From = &from
	}
	return &e, nil
}

func (r *Repository) SaveEvent(ctx context.Context, key domain.Completion, action domain.EventAction, e domain.Event) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	var err error
	switch action {
	case domain.EventInsert:
		var (
			fromStatus  *domain.Status
			fromUpdated *time.Time
			from        domain.State
		)
		if e.From != nil {
			from = *e.From
			fromStatus, fromUpdated = &from.Status, &from.UpdatedAt
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO library_events (user_id, reviewable_type, reviewable_id,
				from_status, from_progress, from_rating, to_status, to_progress, to_rating, source, occurred_at,
				from_started_at, from_completed_at, from_updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			key.UserID, key.Media.Type, key.Media.ID, fromStatus, from.Progress, from.Rating,
			e.To.Status, e.To.Progress, e.To.Rating, e.Source, e.OccurredAt,
			from.StartedAt, from.CompletedAt, fromUpdated)
	case domain.EventUpdate:
		_, err = tx.Exec(ctx, `UPDATE library_events SET to_status = $2, to_progress = $3, to_rating = $4 WHERE id = $1`,
			e.ID, e.To.Status, e.To.Progress, e.To.Rating)
	case domain.EventDelete:
		_, err = tx.Exec(ctx, `DELETE FROM library_events WHERE id = $1`, e.ID)
	default:
		return contract.ErrInvalid
	}
	if err != nil {
		return fmt.Errorf("save library event: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, key domain.Completion) error {
	return r.delete(ctx, key, "")
}

func (r *Repository) DeleteCompleted(ctx context.Context, key domain.Completion) error {
	return r.delete(ctx, key, domain.StatusCompleted)
}

// delete removes the entry; history goes with it by cascade. An empty status matches any.
func (r *Repository) delete(ctx context.Context, key domain.Completion, status domain.Status) error {
	if r == nil || r.pool == nil {
		return contract.ErrInvalid
	}
	const q = `
		DELETE FROM user_completions
		WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3 AND ($4 = '' OR status = $4)`
	if _, err := r.pool.Exec(ctx, q, key.UserID, key.Media.Type, key.Media.ID, string(status)); err != nil {
		return fmt.Errorf("delete library entry: %w", err)
	}
	return nil
}
