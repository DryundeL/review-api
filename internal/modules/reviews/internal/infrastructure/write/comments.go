package write

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

func (r *ReviewRepository) CreateComment(ctx context.Context, item domain.Comment) error {
	// The lock serializes creation with unpublishing and deleting the review. It is taken
	// in the mode the comments_count UPDATE below needs: a FOR SHARE lock upgraded later would
	// deadlock two comments created on the same review at once.
	if _, ok := transaction.TxFromContext(ctx); !ok {
		return contract.ErrInvalid
	}
	var status string
	err := r.queryRow(ctx, `SELECT status FROM reviews WHERE id=$1 FOR NO KEY UPDATE`, item.ReviewID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != domain.StatusPublished {
		return contract.ErrNotFound
	}
	if item.ParentID != nil {
		var exists bool
		err := r.queryRow(ctx, `SELECT EXISTS(SELECT 1 FROM review_comments WHERE review_id=$1 AND id=$2)`, item.ReviewID, item.ParentID).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return contract.ErrNotFound
		}
	}
	if err := r.exec(ctx, `INSERT INTO review_comments(id,review_id,author_id,parent_id,body,created_at) VALUES($1,$2,$3,$4,$5,$6)`, item.ID, item.ReviewID, item.AuthorID, item.ParentID, item.Body, item.CreatedAt); err != nil {
		return mapReviewWriteError(err)
	}
	return mapReviewWriteError(r.exec(ctx, `UPDATE reviews SET comments_count = comments_count + 1 WHERE id=$1`, item.ReviewID))
}

// LockCommentForEdit locks a comment of a published review for update. The review is
// share-locked, as in CreateComment, so the edit is ordered with unpublishing and deleting it.
func (r *ReviewRepository) LockCommentForEdit(ctx context.Context, reviewID, commentID uuid.UUID) (domain.Comment, error) {
	if _, ok := transaction.TxFromContext(ctx); !ok {
		return domain.Comment{}, contract.ErrInvalid
	}
	var status string
	err := r.queryRow(ctx, `SELECT status FROM reviews WHERE id=$1 FOR SHARE`, reviewID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != domain.StatusPublished) {
		return domain.Comment{}, contract.ErrNotFound
	}
	if err != nil {
		return domain.Comment{}, err
	}
	var c domain.Comment
	err = r.queryRow(ctx, `SELECT id,review_id,author_id,parent_id,body,created_at,edited_at
        FROM review_comments WHERE review_id=$1 AND id=$2 FOR UPDATE`, reviewID, commentID).
		Scan(&c.ID, &c.ReviewID, &c.AuthorID, &c.ParentID, &c.Body, &c.CreatedAt, &c.EditedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Comment{}, contract.ErrNotFound
	}
	return c, err
}

func (r *ReviewRepository) UpdateCommentBody(ctx context.Context, item domain.Comment) error {
	if _, ok := transaction.TxFromContext(ctx); !ok {
		return contract.ErrInvalid
	}
	tag, err := r.execTag(ctx, `UPDATE review_comments SET body=$3, edited_at=$4 WHERE review_id=$1 AND id=$2`,
		item.ReviewID, item.ID, item.Body, item.EditedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}
