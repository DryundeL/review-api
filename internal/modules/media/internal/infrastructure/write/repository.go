package write

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/media/contract"
	"review-api/internal/modules/media/internal/application/ports"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Insert(ctx context.Context, item ports.ImageRecord) error {
	if r == nil || r.pool == nil {
		return contract.ErrInvalid
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO media_images (id, owner_id, storage_key, content_type, size_bytes, width, height, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		item.ID, item.OwnerID, item.StorageKey, item.ContentType, item.SizeBytes, item.Width, item.Height, item.CreatedAt)
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23514") {
		return contract.ErrInvalid
	}
	return fmt.Errorf("insert image: %w", err)
}

func (r *Repository) LockUnattached(ctx context.Context, cutoff time.Time, limit int) ([]ports.ImageRecord, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok || limit < 1 {
		return nil, contract.ErrInvalid
	}
	rows, err := tx.Query(ctx, `
		SELECT id, owner_id, storage_key, content_type, size_bytes, width, height, created_at
		FROM media_images m
		WHERE attached_at IS NULL AND COALESCE(released_at, created_at) < $1
			-- One user may put the same upload in several places, and only one of them released it.
			AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = m.owner_id AND u.avatar_image_id = m.id)
			AND NOT EXISTS (SELECT 1 FROM list_template_items i WHERE i.image_id = m.id)
			AND NOT EXISTS (SELECT 1 FROM list_template_versions v
				JOIN list_template_version_items i ON i.version_id = v.id
				WHERE v.author_id = m.owner_id AND i.image_url LIKE '%/' || m.storage_key)
			AND NOT EXISTS (SELECT 1 FROM battle_options o WHERE o.image_id = m.id)
			AND NOT EXISTS (SELECT 1 FROM reviews r WHERE r.author_id = m.owner_id
				AND (r.body LIKE '%' || m.id || '%' OR r.draft_body LIKE '%' || m.id || '%'))
		ORDER BY created_at
		LIMIT $2
		FOR UPDATE OF m SKIP LOCKED`, cutoff, limit)
	if err != nil {
		return nil, fmt.Errorf("lock unattached images: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanImage)
	if err != nil {
		return nil, fmt.Errorf("scan unattached images: %w", err)
	}
	return items, nil
}

func (r *Repository) DeleteByIDs(ctx context.Context, ids []uuid.UUID) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	if len(ids) == 0 {
		return nil
	}
	// attached_at IS NULL guards against deleting a row that was attached after it was read.
	if _, err := tx.Exec(ctx, `DELETE FROM media_images WHERE id = ANY($1) AND attached_at IS NULL`, ids); err != nil {
		return fmt.Errorf("delete images: %w", err)
	}
	return nil
}

func (r *Repository) Attach(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) ([]ports.ImageRecord, error) {
	const query = `
		UPDATE media_images SET attached_at = COALESCE(attached_at, NOW()), released_at = NULL
		WHERE owner_id = $1 AND id = ANY($2) AND removed_at IS NULL
		RETURNING id, owner_id, storage_key, content_type, size_bytes, width, height, created_at`
	var (
		rows pgx.Rows
		err  error
	)
	if tx, ok := transaction.TxFromContext(ctx); ok {
		rows, err = tx.Query(ctx, query, ownerID, ids)
	} else if r != nil && r.pool != nil {
		rows, err = r.pool.Query(ctx, query, ownerID, ids)
	} else {
		return nil, contract.ErrInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("attach images: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanImage)
	if err != nil {
		return nil, fmt.Errorf("attach images: %w", err)
	}
	return items, nil
}

func (r *Repository) Release(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error {
	// An image already released from another place counts its day again from this removal.
	const query = `
		UPDATE media_images SET attached_at = NULL, released_at = NOW()
		WHERE owner_id = $1 AND id = ANY($2)`
	var err error
	if tx, ok := transaction.TxFromContext(ctx); ok {
		_, err = tx.Exec(ctx, query, ownerID, ids)
	} else if r != nil && r.pool != nil {
		_, err = r.pool.Exec(ctx, query, ownerID, ids)
	} else {
		return contract.ErrInvalid
	}
	if err != nil {
		return fmt.Errorf("release images: %w", err)
	}
	return nil
}

func (r *Repository) MarkRemoved(ctx context.Context, id uuid.UUID) (string, error) {
	const query = `
		UPDATE media_images SET removed_at = COALESCE(removed_at, NOW())
		WHERE id = $1 RETURNING storage_key`
	var row pgx.Row
	if tx, ok := transaction.TxFromContext(ctx); ok {
		row = tx.QueryRow(ctx, query, id)
	} else if r != nil && r.pool != nil {
		row = r.pool.QueryRow(ctx, query, id)
	} else {
		return "", contract.ErrInvalid
	}
	var key string
	if err := row.Scan(&key); errors.Is(err, pgx.ErrNoRows) {
		return "", contract.ErrNotFound
	} else if err != nil {
		return "", fmt.Errorf("mark image removed: %w", err)
	}
	return key, nil
}

func scanImage(row pgx.CollectableRow) (ports.ImageRecord, error) {
	var it ports.ImageRecord
	err := row.Scan(&it.ID, &it.OwnerID, &it.StorageKey, &it.ContentType, &it.SizeBytes, &it.Width, &it.Height, &it.CreatedAt)
	return it, err
}
