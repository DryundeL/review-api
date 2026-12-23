package read

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/browse/internal/application/ports"
)

// Repository is a read-only projection across the catalog and reviews.
type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const (
	// A work is listed under the same rule as in the sitemap and in the noindex of its page.
	// created_at is the same for a whole import batch, so the release year sets the order.
	listedSQL = `SELECT c.type, c.id, c.genres
		FROM catalog_items c
		WHERE c.info->>'description' ~ '\S' OR EXISTS (
			SELECT 1 FROM reviews r
			WHERE r.reviewable_type = c.type AND r.reviewable_id = c.id AND r.status = 'published'
		)
		ORDER BY (c.info->>'releaseYear')::int DESC NULLS LAST, c.title, c.id`
	worksSQL = `SELECT c.type, c.id, c.title, COALESCE(c.original_title, ''), COALESCE(c.poster_url, ''),
			(c.info->>'releaseYear')::int, (
				SELECT ROUND(AVG(r.rating)::numeric, 1)::float8 FROM reviews r
				WHERE r.reviewable_type = c.type AND r.reviewable_id = c.id AND r.status = 'published'
			)
		FROM catalog_items c
		WHERE c.type = $1 AND c.id = ANY($2::uuid[])
		ORDER BY array_position($2::uuid[], c.id)`
)

func (r *Repository) Listed(ctx context.Context) ([]ports.Listed, error) {
	rows, err := r.pool.Query(ctx, listedSQL)
	if err != nil {
		return nil, fmt.Errorf("list catalog works: %w", err)
	}
	works, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ports.Listed])
	if err != nil {
		return nil, fmt.Errorf("list catalog works: %w", err)
	}
	return works, nil
}

func (r *Repository) Works(ctx context.Context, typeCode string, ids []uuid.UUID) ([]ports.Work, error) {
	rows, err := r.pool.Query(ctx, worksSQL, typeCode, ids)
	if err != nil {
		return nil, fmt.Errorf("get catalog works: %w", err)
	}
	works, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.Work, error) {
		var w ports.Work
		err := row.Scan(&w.Type, &w.ID, &w.Title, &w.OriginalTitle, &w.PosterURL, &w.ReleaseYear, &w.Average)
		return w, err
	})
	if err != nil {
		return nil, fmt.Errorf("get catalog works: %w", err)
	}
	return works, nil
}
