package read

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/modules/battles/internal/domain"
	catalogcontract "review-api/internal/modules/catalog/contract"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// selectBattle takes the viewer as $1. Options come in the same statement, so the total and
// the votes per option belong to one snapshot.
const selectBattle = `
	SELECT b.id, b.author_id, COALESCE(u.username, ''), COALESCE(user_photo(u), ''), b.question, b.votes_count::bigint,
		COALESCE(ac.avatar_frame, ''), COALESCE(ac.nameplate, ''), COALESCE(ac.badge, ''),
		b.moderation_hidden_at IS NOT NULL, b.created_at, b.ends_at, COALESCE(b.ends_at <= NOW(), FALSE),
		(SELECT v.option_id FROM battle_votes v WHERE v.battle_id = b.id AND v.user_id = $1),
		(SELECT jsonb_agg(jsonb_build_object('id', o.id, 'title', o.title, 'imageUrl', o.image_url,
				'type', o.media_object_type, 'workId', o.media_object_id, 'votes', o.votes_count) ORDER BY o.position)
			FROM battle_options o WHERE o.battle_id = b.id)
	FROM battles b
	JOIN users u ON u.id = b.author_id
	LEFT JOIN author_cosmetics ac ON ac.user_id = b.author_id
	WHERE b.deleted_at IS NULL`

func (r *Repository) Battle(ctx context.Context, id, viewerID uuid.UUID) (ports.BattleView, error) {
	rows, err := r.pool.Query(ctx, selectBattle+` AND b.id = $2 AND (b.moderation_hidden_at IS NULL OR b.author_id = $1)`, viewerID, id)
	if err != nil {
		return ports.BattleView{}, fmt.Errorf("read battle: %w", err)
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanBattle(viewerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.BattleView{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.BattleView{}, fmt.Errorf("read battle: %w", err)
	}
	return v, nil
}

// PublicRef reads a battle that everyone can open.
func (r *Repository) PublicRef(ctx context.Context, id uuid.UUID) (contract.BattleRef, error) {
	const q = `
		SELECT id, author_id, question, votes_count
		FROM battles
		WHERE id = $1 AND deleted_at IS NULL AND moderation_hidden_at IS NULL`
	var ref contract.BattleRef
	err := r.pool.QueryRow(ctx, q, id).Scan(&ref.ID, &ref.AuthorID, &ref.Question, &ref.VotesCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.BattleRef{}, contract.ErrNotFound
	}
	if err != nil {
		return contract.BattleRef{}, fmt.Errorf("read battle ref: %w", err)
	}
	return ref, nil
}

func (r *Repository) List(ctx context.Context, q ports.ListQuery) ([]ports.BattleView, error) {
	args := []any{q.ViewerID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	sql := selectBattle
	if q.AuthorID == uuid.Nil {
		sql += ` AND b.moderation_hidden_at IS NULL`
	} else {
		sql += ` AND (b.moderation_hidden_at IS NULL OR b.author_id = $1) AND b.author_id = ` + arg(q.AuthorID)
	}
	if q.After != nil {
		sql += ` AND (b.created_at, b.id) < (` + arg(q.After.T) + `, ` + arg(q.After.ID) + `)`
	}
	sql += ` ORDER BY b.created_at DESC, b.id DESC LIMIT ` + arg(q.Limit)
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list battles: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanBattle(q.ViewerID))
	if err != nil {
		return nil, fmt.Errorf("list battles: %w", err)
	}
	return items, nil
}

type optionRow struct {
	ID       uuid.UUID  `json:"id"`
	Title    string     `json:"title"`
	ImageURL string     `json:"imageUrl"`
	Type     *string    `json:"type"`
	WorkID   *uuid.UUID `json:"workId"`
	Votes    int64      `json:"votes"`
}

// scanBattle drops votes per option unless the battle has ended or the viewer is the author or has voted.
// The feed module applies the same rule in its own query.
func scanBattle(viewerID uuid.UUID) pgx.RowToFunc[ports.BattleView] {
	return func(row pgx.CollectableRow) (ports.BattleView, error) {
		var v ports.BattleView
		var raw []byte
		if err := row.Scan(&v.ID, &v.Author.ID, &v.Author.Username, &v.Author.PhotoURL, &v.Question, &v.VotesCount,
			&v.Author.AvatarFrame, &v.Author.Nameplate, &v.Author.Badge,
			&v.Hidden, &v.CreatedAt, &v.EndsAt, &v.Ended, &v.ViewerOptionID, &raw); err != nil {
			return v, err
		}
		var options []optionRow
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &options); err != nil {
				return v, fmt.Errorf("decode battle options: %w", err)
			}
		}
		showVotes := v.Ended || v.ViewerOptionID != nil || v.Author.ID == viewerID
		v.Options = make([]ports.OptionView, 0, len(options))
		for _, o := range options {
			view := ports.OptionView{Option: domain.Option{ID: o.ID, Title: o.Title, ImageURL: o.ImageURL}}
			if o.Type != nil && o.WorkID != nil {
				view.MediaObject = &catalogcontract.Key{Type: *o.Type, ID: *o.WorkID}
			}
			if showVotes {
				view.VotesCount = &o.Votes
			}
			v.Options = append(v.Options, view)
		}
		return v, nil
	}
}

// OpenReports is the moderation queue, oldest first; it uses battle_reports_open_idx.
func (r *Repository) OpenReports(ctx context.Context, after *ports.PageCursor, limit int) ([]ports.ReportCard, error) {
	var (
		afterT  any
		afterID uuid.UUID
	)
	if after != nil {
		afterT, afterID = after.T, after.ID
	}
	rows, err := r.pool.Query(ctx, `
		SELECT rp.id, rp.battle_id, rp.reporter_id, rp.reason_code, rp.status, rp.created_at,
			b.question, b.author_id, b.moderation_hidden_at IS NOT NULL, b.deleted_at IS NOT NULL
		FROM battle_reports rp
		JOIN battles b ON b.id = rp.battle_id
		WHERE rp.status = 'open' AND ($1::timestamptz IS NULL OR (rp.created_at, rp.id) > ($1, $2))
		ORDER BY rp.created_at, rp.id
		LIMIT $3`, afterT, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list battle reports: %w", err)
	}
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.ReportCard, error) {
		var c ports.ReportCard
		err := row.Scan(&c.ID, &c.BattleID, &c.ReporterID, &c.ReasonCode, &c.Status, &c.CreatedAt,
			&c.Question, &c.AuthorID, &c.Hidden, &c.Deleted)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("list battle reports: %w", err)
	}
	return cards, nil
}
