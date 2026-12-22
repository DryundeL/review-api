package read

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	catalog "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/sitemap/internal/application/ports"
	"review-api/internal/modules/sitemap/internal/application/query"
)

// Repository is a read-only projection across the catalog, reviews and profiles.
type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// publishedAtSQL is when the public version of review r last changed. published_at is NULL
// only for rows written outside the editor; updated_at is the closest substitute.
const publishedAtSQL = `COALESCE(r.published_at, r.updated_at)`

// Only authors with a published review are listed: an empty profile is a thin page.
// users.updated_at moves on every login, so a profile takes the date of its latest
// published review. The lateral subquery walks reviews_author_created_idx per user.
const (
	reviewsSQL = `SELECT r.id, ` + publishedAtSQL + ` FROM reviews r
		WHERE r.status = 'published' AND r.id > $1 ORDER BY r.id LIMIT $2`
	authorsSQL = `SELECT u.id, p.updated_at
		FROM users u
		LEFT JOIN user_settings s ON s.user_id = u.id
		JOIN LATERAL (
			SELECT max(` + publishedAtSQL + `) AS updated_at FROM reviews r
			WHERE r.author_id = u.id AND r.status = 'published'
		) p ON p.updated_at IS NOT NULL
		WHERE NOT COALESCE(s.is_profile_private, FALSE) AND u.id > $1
		ORDER BY u.id LIMIT $2`
	// Public tops: the same filter as the public feed (list_results_public_idx), moderation
	// of the template included. updated_at moves only on the author's edits and deletion,
	// not on votes, views or comments.
	listResultsSQL = `SELECT r.id, r.updated_at
		FROM list_results r
		JOIN list_templates t ON t.id = r.template_id
		WHERE r.status = 'published' AND r.visibility = 'public' AND r.deleted_at IS NULL
			AND r.moderation_hidden_at IS NULL AND t.moderation_hidden_at IS NULL
			AND r.id > $1
		ORDER BY r.id LIMIT $2`
	// Works whose page the frontend opens for indexing: with a published review or with a
	// description. The date is the latest published review, NULL without one: the catalog
	// keeps no edit time. The separate type condition repeats part of the key comparison so
	// that the planner skips the tables of the types already passed.
	mediaSQL = `SELECT c.type, c.id, (
			SELECT max(` + publishedAtSQL + `) FROM reviews r
			WHERE r.reviewable_type = c.type AND r.reviewable_id = c.id AND r.status = 'published'
		)
		FROM catalog_items c
		WHERE c.type COLLATE "C" >= $1 AND (c.type COLLATE "C", c.id) > ($1, $2)
			AND (c.info->>'description' ~ '\S' OR EXISTS (
				SELECT 1 FROM reviews r
				WHERE r.reviewable_type = c.type AND r.reviewable_id = c.id AND r.status = 'published'
			))
		ORDER BY c.type COLLATE "C", c.id
		LIMIT $3`
)

func (r *Repository) List(ctx context.Context, entity string, after uuid.UUID, limit int) ([]ports.Entry, error) {
	var sql string
	switch entity {
	case "reviews":
		sql = reviewsSQL
	case "authors":
		sql = authorsSQL
	case "list-results":
		sql = listResultsSQL
	default:
		return nil, query.ErrInvalid
	}
	if limit < 1 || limit > 1001 {
		return nil, query.ErrInvalid
	}
	rows, err := r.pool.Query(ctx, sql, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list sitemap %s: %w", entity, err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.Entry, error) {
		var e ports.Entry
		err := row.Scan(&e.ID, &e.UpdatedAt)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("list sitemap %s: %w", entity, err)
	}
	return entries, nil
}

func (r *Repository) ListMedia(ctx context.Context, after catalog.Key, limit int) ([]ports.MediaEntry, error) {
	if limit < 1 || limit > 1001 {
		return nil, query.ErrInvalid
	}
	// The zero key ("", nil UUID) sorts before every real (type, id) pair.
	rows, err := r.pool.Query(ctx, mediaSQL, after.Type, after.ID, limit)
	if err != nil {
		return nil, fmt.Errorf("list sitemap media: %w", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.MediaEntry, error) {
		var e ports.MediaEntry
		err := row.Scan(&e.Key.Type, &e.Key.ID, &e.UpdatedAt)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("list sitemap media: %w", err)
	}
	return entries, nil
}
