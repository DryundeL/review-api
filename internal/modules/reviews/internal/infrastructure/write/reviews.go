package write

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

// ReviewRepository persists reviews, votes, and views.
type ReviewRepository struct {
	pool *pgxpool.Pool
}

func NewReviewRepository(pool *pgxpool.Pool) *ReviewRepository {
	return &ReviewRepository{pool: pool}
}

func (r *ReviewRepository) Create(ctx context.Context, item domain.Review) (bool, error) {
	const insertReview = `
		INSERT INTO reviews (id, author_id, reviewable_type, reviewable_id, title, status, draft_title, draft_rating, draft_body, revision)
		VALUES ($1, $2, $3, $4, '', 'draft', $5, $6, $7, $8)
		ON CONFLICT (author_id, reviewable_type, reviewable_id) DO NOTHING
	`
	tag, err := r.execTag(ctx, insertReview,
		item.ID, item.AuthorID, item.MediaObject.Type, item.MediaObject.ID, item.Title, item.Rating, item.Body, item.Revision,
	)
	if err != nil {
		return false, mapReviewWriteError(err)
	}
	return tag.RowsAffected() == 1, nil
}

// SaveDraft writes only the working version; the public columns stay as they are.
func (r *ReviewRepository) SaveDraft(ctx context.Context, item domain.Review) error {
	const query = `
		UPDATE reviews
		SET draft_title = $2, draft_rating = $3, draft_body = $4, revision = $5, updated_at = NOW()
		WHERE id = $1
	`
	return r.updateOne(ctx, query, item.ID, item.Title, item.Rating, item.Body, item.Revision)
}

// Publish copies the working version to the public columns.
func (r *ReviewRepository) Publish(ctx context.Context, item domain.Review) error {
	const query = `
		UPDATE reviews
		SET title = draft_title, rating = draft_rating, body = draft_body,
			status = 'published', published_revision = revision, published_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND revision = $2
	`
	return r.updateOne(ctx, query, item.ID, item.Revision)
}

func (r *ReviewRepository) updateOne(ctx context.Context, query string, args ...any) error {
	tag, err := r.execTag(ctx, query, args...)
	if err != nil {
		return mapReviewWriteError(err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *ReviewRepository) Get(ctx context.Context, id uuid.UUID) (domain.Review, error) {
	return r.get(ctx, id, "")
}

func (r *ReviewRepository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Review, error) {
	return r.get(ctx, id, ` FOR UPDATE`)
}

// GetForCounterUpdate locks the review FOR NO KEY UPDATE: the status read here cannot change
// until the transaction ends, and the counter UPDATE that follows needs no lock upgrade.
func (r *ReviewRepository) GetForCounterUpdate(ctx context.Context, id uuid.UUID) (domain.Review, error) {
	if _, ok := transaction.TxFromContext(ctx); !ok {
		return domain.Review{}, contract.ErrInvalid
	}
	return r.get(ctx, id, ` FOR NO KEY UPDATE`)
}

// get reads a review with an optional row lock clause (a constant, never input).
func (r *ReviewRepository) get(ctx context.Context, id uuid.UUID, lock string) (domain.Review, error) {
	if id == uuid.Nil {
		return domain.Review{}, contract.ErrNotFound
	}
	query := `
		SELECT id, author_id, reviewable_type, reviewable_id, status, draft_title, draft_rating, draft_body, body,
			revision, published_revision
		FROM reviews
		WHERE id = $1
	`
	query += lock
	var item domain.Review
	err := r.queryRow(ctx, query, id).Scan(
		&item.ID, &item.AuthorID, &item.MediaObject.Type, &item.MediaObject.ID, &item.Status, &item.Title, &item.Rating, &item.Body, &item.PublicBody,
		&item.Revision, &item.PublishedRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Review{}, contract.ErrNotFound
	}
	if err != nil {
		return domain.Review{}, fmt.Errorf("get review: %w", err)
	}
	return item, nil
}

func (r *ReviewRepository) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.execTag(ctx, `DELETE FROM reviews WHERE id = $1`, id)
	if err != nil {
		return mapReviewWriteError(err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

// UpsertVote relies on the caller holding the GetForCounterUpdate lock on the review.
func (r *ReviewRepository) UpsertVote(ctx context.Context, reviewID, userID uuid.UUID, isLike bool) error {
	var prevLike bool
	err := r.queryRow(ctx, `
		SELECT is_like FROM review_votes WHERE review_id = $1 AND user_id = $2
	`, reviewID, userID).Scan(&prevLike)
	var prev *bool
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		prev = nil
	case err != nil:
		return fmt.Errorf("get vote: %w", err)
	default:
		prev = &prevLike
	}

	const upsert = `
		INSERT INTO review_votes (review_id, user_id, is_like)
		VALUES ($1, $2, $3)
		ON CONFLICT (review_id, user_id) DO UPDATE
		SET is_like = EXCLUDED.is_like, updated_at = NOW()
	`
	if err := r.exec(ctx, upsert, reviewID, userID, isLike); err != nil {
		return mapReviewWriteError(err)
	}

	delta := voteLikesDelta(prev, isLike)
	if delta == 0 {
		return nil
	}
	const bump = `
		UPDATE reviews
		SET likes_count = GREATEST(0, likes_count + $2)
		WHERE id = $1
	`
	if err := r.exec(ctx, bump, reviewID, delta); err != nil {
		return mapReviewWriteError(err)
	}
	return nil
}

func voteLikesDelta(prev *bool, isLike bool) int {
	if prev == nil {
		if isLike {
			return 1
		}
		return 0
	}
	if *prev == isLike {
		return 0
	}
	if isLike {
		return 1
	}
	return -1
}

func (r *ReviewRepository) InsertReport(ctx context.Context, report ports.Report) error {
	const query = `
		INSERT INTO review_reports (id, review_id, reporter_id, reason_code, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`
	if err := r.exec(ctx, query,
		report.ID, report.ReviewID, report.ReporterID, report.ReasonCode, report.CreatedAt,
	); err != nil {
		return mapReviewWriteError(err)
	}
	return nil
}

func (r *ReviewRepository) CountDistinctReporters(ctx context.Context, reviewID uuid.UUID) (int, error) {
	const query = `
		SELECT COUNT(*)::int
		FROM review_reports
		WHERE review_id = $1
	`
	var n int
	if err := r.queryRow(ctx, query, reviewID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count reporters: %w", err)
	}
	return n, nil
}

func (r *ReviewRepository) Unpublish(ctx context.Context, reviewID uuid.UUID) error {
	const query = `
		UPDATE reviews
		SET status = 'draft', updated_at = NOW()
		WHERE id = $1 AND status = 'published'
	`
	tag, err := r.execTag(ctx, query, reviewID)
	if err != nil {
		return mapReviewWriteError(err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *ReviewRepository) InsertGuestView(ctx context.Context, reviewID, visitorID uuid.UUID) error {
	const query = `
		WITH inserted AS (
			INSERT INTO review_guest_views (review_id, visitor_id)
			VALUES ($1, $2)
			ON CONFLICT (review_id, visitor_id) DO NOTHING
			RETURNING review_id
		)
		UPDATE reviews
		SET views_count = views_count + 1
		WHERE id IN (SELECT review_id FROM inserted)
	`
	if err := r.exec(ctx, query, reviewID, visitorID); err != nil {
		return mapReviewWriteError(err)
	}
	return nil
}

func (r *ReviewRepository) InsertView(ctx context.Context, reviewID, userID uuid.UUID) (bool, error) {
	const query = `
		INSERT INTO review_views (review_id, user_id)
		VALUES ($1, $2)
		ON CONFLICT (review_id, user_id) DO NOTHING
	`
	tag, err := r.execTag(ctx, query, reviewID, userID)
	if err != nil {
		return false, mapReviewWriteError(err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	const bump = `
		UPDATE reviews
		SET views_count = views_count + 1
		WHERE id = $1
	`
	if err := r.exec(ctx, bump, reviewID); err != nil {
		return false, mapReviewWriteError(err)
	}
	return true, nil
}

func (r *ReviewRepository) exec(ctx context.Context, sql string, args ...any) error {
	_, err := r.execTag(ctx, sql, args...)
	return err
}

func (r *ReviewRepository) execTag(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Exec(ctx, sql, args...)
	}
	if r == nil || r.pool == nil {
		return pgconn.CommandTag{}, contract.ErrInvalid
	}
	return r.pool.Exec(ctx, sql, args...)
}

func (r *ReviewRepository) queryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}

func (r *ReviewRepository) query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Query(ctx, sql, args...)
	}
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	return r.pool.Query(ctx, sql, args...)
}

func mapReviewWriteError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		switch pgErr.ConstraintName {
		case "reviews_reviewable_fkey":
			// Raised by the reference trigger: no work with this (type, id).
			return contract.FieldError{Field: "mediaObjectId"}
		case "reviews_reviewable_type_fkey":
			return contract.FieldError{Field: "mediaObjectType"}
		case "reviews_author_id_fkey", "review_votes_user_id_fkey", "review_views_user_id_fkey", "review_reports_reporter_id_fkey":
			return contract.FieldError{Field: "userId"}
		case "review_votes_review_id_fkey", "review_views_review_id_fkey", "review_guest_views_review_id_fkey", "review_reports_review_id_fkey":
			return contract.ErrNotFound
		case "review_reports_reason_code_fkey":
			return contract.FieldError{Field: "reasonCode"}
		default:
			return contract.FieldError{Field: "body"}
		}
	case "23505":
		if pgErr.ConstraintName == "review_reports_review_reporter_uidx" {
			return contract.ErrAlreadyReported
		}
		return contract.ErrConflict
	case "23514":
		return contract.FieldError{Field: "body"}
	default:
		return err
	}
}
