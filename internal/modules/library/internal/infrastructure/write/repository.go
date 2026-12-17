package write

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/domain"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Mark upserts without changing created_at, so a concurrent or repeated mark still returns the row.
func (r *Repository) Mark(ctx context.Context, item domain.Completion) (time.Time, error) {
	if r == nil || r.pool == nil {
		return time.Time{}, contract.ErrInvalid
	}
	const q = `
		INSERT INTO user_completions (user_id, reviewable_type, reviewable_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, reviewable_type, reviewable_id)
		DO UPDATE SET created_at = user_completions.created_at
		RETURNING created_at`
	var at time.Time
	err := r.pool.QueryRow(ctx, q, item.UserID, item.Media.Type, item.Media.ID).Scan(&at)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		// Unknown work (catalog check trigger) or a user deleted meanwhile.
		return time.Time{}, contract.ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("insert completion: %w", err)
	}
	return at, nil
}

func (r *Repository) Unmark(ctx context.Context, item domain.Completion) error {
	if r == nil || r.pool == nil {
		return contract.ErrInvalid
	}
	const q = `DELETE FROM user_completions WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3`
	if _, err := r.pool.Exec(ctx, q, item.UserID, item.Media.Type, item.Media.ID); err != nil {
		return fmt.Errorf("delete completion: %w", err)
	}
	return nil
}
