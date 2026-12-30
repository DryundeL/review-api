package write

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"review-api/internal/modules/users/contract"
)

func (r *Repository) LockAvatar(ctx context.Context, userID uuid.UUID) (uuid.UUID, error) {
	var id uuid.NullUUID
	err := r.queryRow(ctx, `SELECT avatar_image_id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, contract.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock avatar: %w", err)
	}
	return id.UUID, nil
}

func (r *Repository) SetAvatar(ctx context.Context, userID, imageID uuid.UUID) error {
	id := uuid.NullUUID{UUID: imageID, Valid: imageID != uuid.Nil}
	if err := r.exec(ctx, `UPDATE users SET avatar_image_id = $2, updated_at = NOW() WHERE id = $1`, userID, id); err != nil {
		return fmt.Errorf("set avatar: %w", err)
	}
	return nil
}
