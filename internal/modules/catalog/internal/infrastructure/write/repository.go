package write

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/domain"
	"review-api/internal/modules/catalog/internal/infrastructure"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Save(ctx context.Context, item domain.MediaObject) error {
	table, ok := infrastructure.Table(item.Type)
	if !ok {
		return contract.FieldError{Field: "type", Index: -1}
	}
	// table comes from the constant map above, never from input.
	insert := fmt.Sprintf(`
		INSERT INTO %s (
			id, title, original_title, info, genres, countries, poster_url,
			external_source, external_id, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		)
	`, table)
	var original, poster any
	if item.OriginalTitle != "" {
		original = item.OriginalTitle
	}
	if item.PosterURL != "" {
		poster = item.PosterURL
	}
	var source, externalID any
	if item.ExternalSource != "" {
		source = item.ExternalSource
		externalID = item.ExternalID
	}
	var createdBy any
	if item.CreatedBy != nil {
		createdBy = *item.CreatedBy
	}
	if err := r.exec(ctx, insert,
		item.ID, item.Title, original, item.Info, nonNil(item.Genres), nonNil(item.Countries), poster,
		source, externalID, createdBy,
	); err != nil {
		return mapWriteError(err)
	}
	return nil
}

// LockAdder makes the titles one person adds wait for each other until the transaction ends.
func (r *Repository) LockAdder(ctx context.Context, userID uuid.UUID) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('catalog.add:' || $1::text, 0))`, userID)
	return err
}

func (r *Repository) AddedToday(ctx context.Context, userID uuid.UUID) (int, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return 0, contract.ErrInvalid
	}
	var count int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM catalog_items
		WHERE created_by = $1 AND created_at > now() - interval '24 hours'
	`, userID).Scan(&count)
	return count, err
}

// DeleteAdded relies on the triggers of the catalog tables: they keep titles with reviews,
// clean the libraries and take the links out of tier lists and battles.
func (r *Repository) DeleteAdded(ctx context.Context, key contract.Key, force bool) error {
	table, ok := infrastructure.Table(key.Type)
	if !ok {
		return contract.ErrNotFound
	}
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	var reviews, libraries int
	// table comes from the constant map, never from input.
	err := tx.QueryRow(ctx, fmt.Sprintf(`
		SELECT
			(SELECT count(*) FROM reviews WHERE reviewable_type = $2 AND reviewable_id = $1),
			(SELECT count(*) FROM user_completions WHERE reviewable_type = $2 AND reviewable_id = $1)
		FROM %s
		WHERE id = $1 AND created_by IS NOT NULL
		FOR UPDATE
	`, table), key.ID, key.Type).Scan(&reviews, &libraries)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read added media object: %w", err)
	}
	if reviews > 0 {
		return contract.InUseError{By: contract.UsedByReviews, Count: reviews}
	}
	if libraries > 0 && !force {
		return contract.InUseError{By: contract.UsedByLibraries, Count: libraries}
	}
	_, err = tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id = $1`, table), key.ID)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23503" {
		// A review was started after the count.
		return contract.InUseError{By: contract.UsedByReviews, Count: 1}
	}
	if err != nil {
		return fmt.Errorf("delete media object: %w", err)
	}
	return nil
}

// nonNil keeps an empty list from being written as NULL into a NOT NULL array column.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (r *Repository) exec(ctx context.Context, sql string, args ...any) error {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	}
	if r == nil || r.pool == nil {
		return contract.ErrInvalid
	}
	_, err := r.pool.Exec(ctx, sql, args...)
	return err
}

func mapWriteError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		return contract.FieldError{Field: "type", Index: -1}
	case "23505":
		return contract.FieldError{Field: "external", Index: -1}
	case "23514":
		return contract.FieldError{Field: "body", Index: -1}
	default:
		return fmt.Errorf("save media object: %w", err)
	}
}
