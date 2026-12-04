package write

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Update(ctx context.Context, code string, label, labelEn *string, sortOrder *int, active *bool) (domain.ReviewType, error) {
	const query = `
		UPDATE review_types
		SET label = COALESCE($2, label),
			label_en = CASE WHEN $3::text IS NULL THEN label_en ELSE NULLIF($3::text, '') END,
			sort_order = COALESCE($4, sort_order),
			is_active = COALESCE($5, is_active),
			updated_at = NOW()
		WHERE code = $1
		RETURNING code, label, COALESCE(label_en, ''), sort_order, is_active, image_url
	`
	var item domain.ReviewType
	err := r.queryRow(ctx, query, code, label, labelEn, sortOrder, active).Scan(
		&item.Code, &item.Label, &item.LabelEn, &item.SortOrder, &item.IsActive, &item.ImageURL,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReviewType{}, contract.ErrNotFound
	}
	if err != nil {
		return domain.ReviewType{}, mapWriteError(err)
	}
	return item, nil
}

func (r *Repository) queryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}

func mapWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return contract.ErrConflict
		case "23514":
			return contract.FieldError{Field: "body"}
		}
	}
	return err
}
