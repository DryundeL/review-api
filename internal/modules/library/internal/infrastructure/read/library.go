package read

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

// workSelectSQL reads the work; the total follows domain.UnitFor and is NULL for other types.
const workSelectSQL = `mo.id, mo.type::text, mo.title, COALESCE(mo.original_title, ''), COALESCE(mo.poster_url, ''),
	(CASE
		WHEN mo.type IN ('series', 'dorama', 'anime_series', 'cartoon_series') THEN mo.info->>'episodes'
		WHEN mo.type IN ('manga', 'manhwa', 'manhua', 'comic', 'light_novel') THEN mo.info->>'chapters'
		WHEN mo.type = 'book' THEN mo.info->>'pages'
	END)::int`

const stateSelectSQL = `c.status, c.progress, c.rating, c.started_at, c.completed_at, c.updated_at`

func (r *Repository) Entry(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*ports.Entry, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	const q = `
		SELECT ` + workSelectSQL + `, c.user_id IS NOT NULL, COALESCE(c.status, ''), c.progress, c.rating,
			c.started_at, c.completed_at, COALESCE(c.updated_at, NOW())
		FROM catalog_items mo
		LEFT JOIN user_completions c
			ON c.user_id = $1 AND c.reviewable_type = mo.type AND c.reviewable_id = mo.id
		WHERE mo.type = $2 AND mo.id = $3`
	var (
		e       ports.Entry
		tracked bool
	)
	err := r.pool.QueryRow(ctx, q, userID, media.Type, media.ID).Scan(
		&e.Media.ID, &e.Media.Type, &e.Media.Title, &e.Media.OriginalTitle, &e.Media.PosterURL, &e.ProgressTotal, &tracked,
		&e.State.Status, &e.State.Progress, &e.State.Rating, &e.State.StartedAt, &e.State.CompletedAt, &e.State.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, contract.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("library entry: %w", err)
	}
	if !tracked {
		return nil, nil
	}
	return &e, nil
}

func (r *Repository) Library(ctx context.Context, userID uuid.UUID, f ports.Filter) (ports.Page, error) {
	if r == nil || r.pool == nil {
		return ports.Page{}, contract.ErrInvalid
	}
	page := ports.Page{Items: []ports.Entry{}}
	const countQ = `
		SELECT COUNT(*) FILTER (WHERE status = 'planned'), COUNT(*) FILTER (WHERE status = 'in_progress'),
			COUNT(*) FILTER (WHERE status = 'completed'), COUNT(*) FILTER (WHERE status = 'dropped'),
			COUNT(*) FILTER (WHERE $3 = '' OR status = $3)
		FROM user_completions
		WHERE user_id = $1 AND ($2 = '' OR reviewable_type = $2)`
	if err := r.pool.QueryRow(ctx, countQ, userID, f.Type, string(f.Status)).Scan(
		&page.Counts.Planned, &page.Counts.InProgress, &page.Counts.Completed, &page.Counts.Dropped, &page.Total); err != nil {
		return ports.Page{}, fmt.Errorf("count library: %w", err)
	}
	if int64(f.Offset) >= page.Total {
		return page, nil
	}
	order := `c.updated_at DESC`
	if f.Status == domain.StatusCompleted {
		order = `c.completed_at DESC`
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+workSelectSQL+`, `+stateSelectSQL+`
		FROM user_completions c
		INNER JOIN catalog_items mo ON mo.type = c.reviewable_type AND mo.id = c.reviewable_id
		WHERE c.user_id = $1 AND ($2 = '' OR c.reviewable_type = $2) AND ($3 = '' OR c.status = $3)
		ORDER BY `+order+`, c.reviewable_id DESC
		LIMIT $4 OFFSET $5`, userID, f.Type, string(f.Status), f.Limit, f.Offset)
	if err != nil {
		return ports.Page{}, fmt.Errorf("list library: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e ports.Entry
		if err := rows.Scan(
			&e.Media.ID, &e.Media.Type, &e.Media.Title, &e.Media.OriginalTitle, &e.Media.PosterURL, &e.ProgressTotal,
			&e.State.Status, &e.State.Progress, &e.State.Rating, &e.State.StartedAt, &e.State.CompletedAt, &e.State.UpdatedAt,
		); err != nil {
			return ports.Page{}, fmt.Errorf("scan library entry: %w", err)
		}
		page.Items = append(page.Items, e)
	}
	if err := rows.Err(); err != nil {
		return ports.Page{}, fmt.Errorf("list library: %w", err)
	}
	return page, nil
}
