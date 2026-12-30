package read

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"review-api/internal/modules/lists/internal/domain"
)

// hasRatingSQL: the template (t = list_templates) shows the common rating of its tops.
const hasRatingSQL = `(t.status = 'published' AND t.format <> 'collection'
	AND EXISTS (SELECT 1 FROM ultimate_users s WHERE s.user_id = t.author_id))`

// RatingScores averages the newest public tops of a template, one per person. Every top is measured
// within the version it was made from. In a numbered list the items a person left out share the
// middle of the places that remain; with tiers a top says nothing about them.
func (r *Repository) RatingScores(ctx context.Context, templateID uuid.UUID) (int, []domain.ItemScore, error) {
	// sizes is MATERIALIZED: otherwise the items are counted again for each of 100,000 rows.
	const q = `
		WITH people AS (
			SELECT DISTINCT ON (r.author_id) r.id, r.version_id, r.first_published_at
			FROM list_results r
			WHERE r.template_id = $1 AND r.status = 'published' AND r.visibility = 'public'
				AND r.deleted_at IS NULL AND r.moderation_hidden_at IS NULL
			ORDER BY r.author_id, r.first_published_at DESC, r.id DESC
		), tops AS MATERIALIZED (
			SELECT id, version_id FROM people ORDER BY first_published_at DESC, id DESC LIMIT $2
		), sizes AS MATERIALIZED (
			SELECT v.version_id,
				(SELECT COUNT(*) FROM list_template_version_items i WHERE i.version_id = v.version_id) AS items,
				(SELECT COUNT(*) FROM list_template_version_tiers x WHERE x.version_id = v.version_id) AS tiers
			FROM (SELECT DISTINCT version_id FROM tops) v
		), placed AS (
			SELECT t.id, COUNT(e.item_id) AS n
			FROM tops t LEFT JOIN list_result_entries e ON e.result_id = t.id GROUP BY t.id
		)
		SELECT (SELECT COUNT(*) FROM tops)::int, vi.item_id, COUNT(e.item_id)::int,
			AVG(CASE
				WHEN s.tiers > 0 THEN vt.position::float8 / GREATEST(s.tiers - 1, 1)
				WHEN e.item_id IS NULL THEN ((p.n + 1 + s.items)::float8 / 2 - 1) / GREATEST(s.items - 1, 1)
				ELSE (e.position - 1)::float8 / GREATEST(s.items - 1, 1) END)
		FROM tops t
		JOIN sizes s USING (version_id)
		JOIN placed p ON p.id = t.id
		JOIN list_template_version_items vi ON vi.version_id = t.version_id
		LEFT JOIN list_result_entries e ON e.result_id = t.id AND e.item_id = vi.item_id
		LEFT JOIN list_template_version_tiers vt ON vt.version_id = t.version_id AND vt.tier_id = e.tier_id
		GROUP BY vi.item_id`
	rows, err := r.pool.Query(ctx, q, templateID, domain.MaxRatingTops)
	if err != nil {
		return 0, nil, fmt.Errorf("read list rating: %w", err)
	}
	var tops int
	scores, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ItemScore, error) {
		var (
			s     domain.ItemScore
			score *float64 // NULL for an item nobody put into a tier
		)
		if err := row.Scan(&tops, &s.ItemID, &s.People, &score); err != nil {
			return s, err
		}
		if score != nil {
			s.Score = *score
		}
		return s, nil
	})
	if err != nil {
		return 0, nil, fmt.Errorf("read list rating: %w", err)
	}
	return tops, scores, nil
}
