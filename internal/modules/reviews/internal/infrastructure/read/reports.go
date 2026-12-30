package read

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
)

func (r *ReviewRepository) ReportedReviews(ctx context.Context, limit int) ([]ports.ReportedReview, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	const query = `
		SELECT r.id, r.author_id, r.title, r.status, p.reports_count, p.reasons, p.last_reported_at
		FROM (
			SELECT review_id, COUNT(*)::int AS reports_count,
				array_agg(DISTINCT reason_code) AS reasons, MAX(created_at) AS last_reported_at
			FROM review_reports
			GROUP BY review_id
			ORDER BY last_reported_at DESC, review_id
			LIMIT $1
		) p
		JOIN reviews r ON r.id = p.review_id
		ORDER BY p.last_reported_at DESC, r.id
	`
	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query reported reviews: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ports.ReportedReview])
	if err != nil {
		return nil, fmt.Errorf("scan reported reviews: %w", err)
	}
	return items, nil
}
