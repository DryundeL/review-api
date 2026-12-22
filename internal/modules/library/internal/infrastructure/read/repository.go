package read

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// List reads titles through the catalog_items view; an empty typeCode disables the type filter.
func (r *Repository) List(ctx context.Context, userID uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error) {
	if r == nil || r.pool == nil {
		return nil, 0, contract.ErrInvalid
	}
	const countQ = `
		SELECT COUNT(*) FROM user_completions
		WHERE user_id = $1 AND status = 'completed' AND ($2 = '' OR reviewable_type = $2)`
	var total int64
	if err := r.pool.QueryRow(ctx, countQ, userID, typeCode).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count completions: %w", err)
	}
	if total == 0 {
		return []ports.Item{}, 0, nil
	}
	const listQ = `
		SELECT mo.id, mo.type::text, mo.title, COALESCE(mo.original_title, ''), COALESCE(mo.poster_url, ''), c.completed_at
		FROM user_completions c
		INNER JOIN catalog_items mo ON mo.type = c.reviewable_type AND mo.id = c.reviewable_id
		WHERE c.user_id = $1 AND c.status = 'completed' AND ($2 = '' OR c.reviewable_type = $2)
		ORDER BY c.completed_at DESC, c.reviewable_id DESC
		LIMIT $3 OFFSET $4`
	rows, err := r.pool.Query(ctx, listQ, userID, typeCode, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list completions: %w", err)
	}
	defer rows.Close()
	out := make([]ports.Item, 0, limit)
	for rows.Next() {
		var item ports.Item
		if err := rows.Scan(
			&item.Media.ID, &item.Media.Type, &item.Media.Title, &item.Media.OriginalTitle, &item.Media.PosterURL, &item.CompletedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan completion: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list completions: %w", err)
	}
	return out, total, nil
}

func (r *Repository) Status(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	const q = `
		SELECT completed_at FROM user_completions
		WHERE user_id = $1 AND reviewable_type = $2 AND reviewable_id = $3 AND status = 'completed'`
	var at time.Time
	err := r.pool.QueryRow(ctx, q, userID, media.Type, media.ID).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("completion status: %w", err)
	}
	return &at, nil
}
