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

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/modules/battles/internal/domain"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// LockAuthor takes a transaction-scoped advisory lock keyed by the author.
func (r *Repository) LockAuthor(ctx context.Context, authorID uuid.UUID) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('battles:author:' || $1::text, 0))`, authorID); err != nil {
		return fmt.Errorf("lock battle author: %w", err)
	}
	return nil
}

func (r *Repository) CountSince(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error) {
	var n int
	err := r.queryRow(ctx, `SELECT COUNT(*)::int FROM battles WHERE author_id = $1 AND created_at > $2`, authorID, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count battles: %w", err)
	}
	return n, nil
}

// Insert needs a transaction: a battle without its options must never be visible.
func (r *Repository) Insert(ctx context.Context, b domain.Battle) error {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return contract.ErrInvalid
	}
	batch := &pgx.Batch{}
	batch.Queue(`INSERT INTO battles (id, author_id, question, created_at, ends_at) VALUES ($1, $2, $3, $4, $5)`,
		b.ID, b.AuthorID, b.Question, b.CreatedAt, b.EndsAt)
	for i, o := range b.Options {
		var workType *string
		var workID *uuid.UUID
		if o.MediaObject != nil {
			workType, workID = &o.MediaObject.Type, &o.MediaObject.ID
		}
		batch.Queue(`
			INSERT INTO battle_options (battle_id, id, position, title, image_url, image_id, media_object_type, media_object_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			b.ID, o.ID, i, o.Title, o.ImageURL, o.ImageID, workType, workID)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("insert battle: %w", err)
	}
	return nil
}

func (r *Repository) LockOpen(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	tx, ok := transaction.TxFromContext(ctx)
	if !ok {
		return uuid.Nil, contract.ErrInvalid
	}
	var authorID uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT author_id FROM battles
		WHERE id = $1 AND deleted_at IS NULL AND moderation_hidden_at IS NULL
		FOR NO KEY UPDATE`, id).Scan(&authorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, contract.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock battle: %w", err)
	}
	return authorID, nil
}

// SetVote relies on the exclusive lock of LockOpen: votes in one battle are serialized,
// so the previous vote read here cannot change before the counters are adjusted.
// The end is checked here and not in LockOpen: a clock read by the locking statement may be
// older than the wait for the lock.
func (r *Repository) SetVote(ctx context.Context, battleID, userID, optionID uuid.UUID) (bool, error) {
	var ended, known bool
	var previous *uuid.UUID
	err := r.queryRow(ctx, `
		SELECT (SELECT COALESCE(ends_at <= clock_timestamp(), FALSE) FROM battles WHERE id = $1),
			EXISTS (SELECT 1 FROM battle_options WHERE battle_id = $1 AND id = $3),
			(SELECT option_id FROM battle_votes WHERE battle_id = $1 AND user_id = $2)`,
		battleID, userID, optionID).Scan(&ended, &known, &previous)
	if err != nil {
		return false, fmt.Errorf("read battle vote: %w", err)
	}
	if ended {
		return false, contract.ErrEnded
	}
	if !known {
		return false, contract.Field("optionId", contract.ReasonInvalid)
	}
	if previous != nil && *previous == optionID {
		return false, nil
	}
	if _, err := r.exec(ctx, `
		INSERT INTO battle_votes (battle_id, user_id, option_id) VALUES ($1, $2, $3)
		ON CONFLICT (battle_id, user_id) DO UPDATE SET option_id = EXCLUDED.option_id, updated_at = NOW()`,
		battleID, userID, optionID); err != nil {
		return false, fmt.Errorf("store battle vote: %w", err)
	}
	if _, err := r.exec(ctx, `
		UPDATE battle_options SET votes_count = votes_count + CASE WHEN id = $2 THEN 1 ELSE -1 END
		WHERE battle_id = $1 AND (id = $2 OR id = $3)`, battleID, optionID, previous); err != nil {
		return false, fmt.Errorf("update battle option votes: %w", err)
	}
	if previous != nil {
		return false, nil
	}
	if _, err := r.exec(ctx, `UPDATE battles SET votes_count = votes_count + 1 WHERE id = $1`, battleID); err != nil {
		return false, fmt.Errorf("update battle votes: %w", err)
	}
	return true, nil
}

func (r *Repository) SoftDelete(ctx context.Context, id, authorID uuid.UUID) error {
	tag, err := r.exec(ctx, `UPDATE battles SET deleted_at = NOW() WHERE id = $1 AND author_id = $2 AND deleted_at IS NULL`, id, authorID)
	if err != nil {
		return fmt.Errorf("delete battle: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *Repository) InsertReport(ctx context.Context, rep ports.Report) error {
	_, err := r.exec(ctx, `
		INSERT INTO battle_reports (id, battle_id, reporter_id, reason_code, status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		rep.ID, rep.BattleID, rep.ReporterID, rep.ReasonCode, rep.Status, rep.CreatedAt)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.ConstraintName == "battle_reports_open_uidx" {
		return contract.ErrAlreadyReported
	}
	if err != nil {
		return fmt.Errorf("insert battle report: %w", err)
	}
	return nil
}

func (r *Repository) ResolveReport(ctx context.Context, id uuid.UUID) (ports.Report, error) {
	var rep ports.Report
	err := r.queryRow(ctx, `
		UPDATE battle_reports SET status = 'resolved', resolved_at = NOW()
		WHERE id = $1 AND status = 'open'
		RETURNING id, battle_id, reporter_id, reason_code, status, created_at, resolved_at`, id).
		Scan(&rep.ID, &rep.BattleID, &rep.ReporterID, &rep.ReasonCode, &rep.Status, &rep.CreatedAt, &rep.ResolvedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if err := r.queryRow(ctx, `SELECT EXISTS (SELECT 1 FROM battle_reports WHERE id = $1)`, id).Scan(&exists); err != nil {
			return ports.Report{}, fmt.Errorf("resolve battle report: %w", err)
		}
		if exists {
			return ports.Report{}, contract.ErrConflict
		}
		return ports.Report{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.Report{}, fmt.Errorf("resolve battle report: %w", err)
	}
	return rep, nil
}

func (r *Repository) SetHidden(ctx context.Context, id uuid.UUID, hidden bool) error {
	tag, err := r.exec(ctx, `
		UPDATE battles SET moderation_hidden_at = CASE WHEN $2 THEN COALESCE(moderation_hidden_at, NOW()) END
		WHERE id = $1`, id, hidden)
	if err != nil {
		return fmt.Errorf("set battle moderation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *Repository) exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Exec(ctx, sql, args...)
	}
	return r.pool.Exec(ctx, sql, args...)
}

func (r *Repository) queryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}
