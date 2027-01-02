package write

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/notifications/contract"
	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
	"review-api/internal/platform/transaction"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) EnsureDefaults(ctx context.Context, userID uuid.UUID) error {
	if r == nil || r.pool == nil || userID == uuid.Nil {
		return nil
	}
	const query = `
		INSERT INTO user_notification_settings (user_id)
		VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING
	`
	if err := r.exec(ctx, query, userID); err != nil {
		return fmt.Errorf("ensure notification defaults: %w", err)
	}
	return nil
}

// enabledSQL is the switch of type t.name in the settings row s; no row means the defaults.
const enabledSQL = `CASE t.name
		WHEN 'like' THEN COALESCE(s.like_enabled, TRUE)
		WHEN 'list_like' THEN COALESCE(s.list_like_enabled, TRUE)
		WHEN 'battle_vote' THEN COALESCE(s.battle_vote_enabled, TRUE)
		WHEN 'comment' THEN COALESCE(s.comment_enabled, TRUE)
		WHEN 'comment_reply' THEN COALESCE(s.comment_reply_enabled, TRUE)
		WHEN 'follow' THEN COALESCE(s.follow_enabled, TRUE)
		WHEN 'follow_request' THEN COALESCE(s.follow_request_enabled, TRUE)
		WHEN 'follow_approved' THEN COALESCE(s.follow_approved_enabled, TRUE)
		WHEN 'achievement' THEN COALESCE(s.achievement_enabled, TRUE)
		ELSE FALSE
	END`

func (r *Repository) List(ctx context.Context, userID uuid.UUID) ([]ports.PrefItem, error) {
	const query = `
		SELECT t.name, t.title, t.text, COALESCE(t.title_en, ''), COALESCE(t.text_en, ''), ` + enabledSQL + `
		FROM notification_types t
		LEFT JOIN user_notification_settings s ON s.user_id = $1
		ORDER BY t.name
	`
	rows, err := r.query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list notification settings: %w", err)
	}
	defer rows.Close()

	out := make([]ports.PrefItem, 0, len(domain.Types))
	for rows.Next() {
		var item ports.PrefItem
		if err := rows.Scan(&item.Name, &item.Title, &item.Text, &item.TitleEn, &item.TextEn, &item.Enabled); err != nil {
			return nil, fmt.Errorf("list notification settings: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list notification settings: %w", err)
	}
	return out, nil
}

func (r *Repository) Patch(ctx context.Context, userID uuid.UUID, enabled map[string]bool) error {
	const query = `
		UPDATE user_notification_settings
		SET like_enabled = COALESCE($2, like_enabled),
		    list_like_enabled = COALESCE($3, list_like_enabled),
		    battle_vote_enabled = COALESCE($4, battle_vote_enabled),
		    comment_enabled = COALESCE($5, comment_enabled),
		    comment_reply_enabled = COALESCE($6, comment_reply_enabled),
		    follow_enabled = COALESCE($7, follow_enabled),
		    follow_request_enabled = COALESCE($8, follow_request_enabled),
		    follow_approved_enabled = COALESCE($9, follow_approved_enabled),
		    achievement_enabled = COALESCE($10, achievement_enabled)
		WHERE user_id = $1
	`
	value := func(name string) *bool {
		if v, ok := enabled[name]; ok {
			return &v
		}
		return nil
	}
	if err := r.exec(ctx, query, userID,
		value(domain.TypeLike), value(domain.TypeListLike), value(domain.TypeBattleVote),
		value(domain.TypeComment), value(domain.TypeCommentReply),
		value(domain.TypeFollow), value(domain.TypeFollowRequest), value(domain.TypeFollowApproved),
		value(domain.TypeAchievement),
	); err != nil {
		return fmt.Errorf("patch notification settings: %w", err)
	}
	return nil
}

func (r *Repository) TypeEnabled(ctx context.Context, userID uuid.UUID, name string) (bool, error) {
	const query = `
		SELECT ` + enabledSQL + `
		FROM notification_types t
		LEFT JOIN user_notification_settings s ON s.user_id = $1
		WHERE t.name = $2
	`
	var enabled bool
	err := r.queryRow(ctx, query, userID, name).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("type enabled: %w", err)
	}
	return enabled, nil
}

// Save is one statement, so the repeat check and the card cannot disagree. notification_actors and
// the card get the same time: ListInbox finds the people of a card by it.
func (r *Repository) Save(ctx context.Context, item ports.Notification, group ports.Grouping) (bool, error) {
	const query = `
		WITH first_time AS (
			INSERT INTO notification_actors (user_id, group_key, actor_id, created_at)
			SELECT $2::uuid, COALESCE(NULLIF($18::text, ''), $14::text), $15::uuid, $13::timestamptz WHERE $16::boolean
			ON CONFLICT DO NOTHING
			RETURNING 1
		)
		INSERT INTO notifications AS n (
			id, user_id, type_name, actor_id, subject, excerpt, total,
			review_id, comment_id, parent_comment_id, result_id, battle_id, created_at, group_key
		)
		SELECT $1::uuid, $2::uuid, $3::text, $4::uuid, NULLIF($5::text, ''), NULLIF($6::text, ''), $7::int,
			$8::uuid, $9::uuid, $10::uuid, $11::uuid, $12::uuid, $13::timestamptz, NULLIF($14::text, '')
		WHERE (NOT $16::boolean OR EXISTS (SELECT 1 FROM first_time))
			AND NOT EXISTS (SELECT 1 FROM notifications WHERE id = $1::uuid)
		ON CONFLICT (user_id, group_key) WHERE read_at IS NULL AND group_key IS NOT NULL DO UPDATE
		SET actor_id = EXCLUDED.actor_id,
		    subject = EXCLUDED.subject,
		    total = CASE WHEN $17::boolean THEN n.total + 1 ELSE EXCLUDED.total END,
		    created_at = EXCLUDED.created_at
		RETURNING (n.xmax = 0)
	`
	var created bool
	err := r.queryRow(ctx, query,
		item.ID, item.UserID, item.TypeName, item.ActorID, item.Subject, item.Excerpt, item.Total,
		item.ReviewID, item.CommentID, item.ParentCommentID, item.ResultID, item.BattleID, item.CreatedAt.UTC(),
		group.Key, group.ActorID, group.OncePerActor, group.CountActors, group.OnceKey,
	).Scan(&created)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("save notification: %w", err)
	}
	return created, nil
}

func (r *Repository) ListInbox(ctx context.Context, userID uuid.UUID, limit, offset int) ([]ports.Notification, error) {
	// A card of several people shows the latest ones counted up to its last event; earlier people
	// of the same group belong to cards that were already read.
	const query = `
		SELECT n.id, n.user_id, n.type_name, n.actor_id, COALESCE(n.subject, ''), COALESCE(n.excerpt, ''), n.total,
			n.review_id, n.comment_id, n.parent_comment_id, n.result_id, n.battle_id, n.read_at, n.created_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', u.id, 'username', COALESCE(u.username, ''),
					'firstName', u.first_name, 'photoUrl', COALESCE(user_photo(u), '')) ORDER BY a.created_at DESC, a.actor_id)
				FROM (
					SELECT n.actor_id, n.created_at WHERE n.total = 1 AND n.actor_id IS NOT NULL
					UNION ALL
					(SELECT na.actor_id, na.created_at
					FROM notification_actors na
					WHERE n.total > 1 AND n.actor_id IS NOT NULL
						AND na.user_id = n.user_id AND na.group_key = n.group_key AND na.created_at <= n.created_at
					ORDER BY na.created_at DESC, na.actor_id
					LIMIT LEAST(n.total, 3))
				) a
				JOIN users u ON u.id = a.actor_id
			), '[]')
		FROM notifications n
		WHERE n.user_id = $1
		ORDER BY n.created_at DESC, n.id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()

	out := make([]ports.Notification, 0, limit)
	for rows.Next() {
		var item ports.Notification
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.TypeName, &item.ActorID, &item.Subject, &item.Excerpt, &item.Total,
			&item.ReviewID, &item.CommentID, &item.ParentCommentID, &item.ResultID, &item.BattleID,
			&item.ReadAt, &item.CreatedAt, &item.Actors,
		); err != nil {
			return nil, fmt.Errorf("list notifications: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UnreadCount(ctx context.Context, userID uuid.UUID) (int64, error) {
	const query = `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`
	var n int64
	if err := r.queryRow(ctx, query, userID).Scan(&n); err != nil {
		return 0, fmt.Errorf("unread count: %w", err)
	}
	return n, nil
}

func (r *Repository) MarkRead(ctx context.Context, userID, id uuid.UUID) error {
	const query = `
		UPDATE notifications
		SET read_at = COALESCE(read_at, NOW())
		WHERE id = $1 AND user_id = $2
	`
	tag, err := r.execTag(ctx, query, id, userID)
	if err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *Repository) MarkAllRead(ctx context.Context, userID uuid.UUID) error {
	const query = `
		UPDATE notifications
		SET read_at = NOW()
		WHERE user_id = $1 AND read_at IS NULL
	`
	if err := r.exec(ctx, query, userID); err != nil {
		return fmt.Errorf("mark all read: %w", err)
	}
	return nil
}

func (r *Repository) exec(ctx context.Context, sql string, args ...any) error {
	_, err := r.execTag(ctx, sql, args...)
	return err
}

func (r *Repository) execTag(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Exec(ctx, sql, args...)
	}
	return r.pool.Exec(ctx, sql, args...)
}

func (r *Repository) query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.Query(ctx, sql, args...)
	}
	return r.pool.Query(ctx, sql, args...)
}

func (r *Repository) queryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := transaction.TxFromContext(ctx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return r.pool.QueryRow(ctx, sql, args...)
}
