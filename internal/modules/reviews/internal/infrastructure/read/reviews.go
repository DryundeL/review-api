package read

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
)

const maxListLimit = 50

// spoilersExistSQL is true when the public body has a ||...|| pair.
const spoilersExistSQL = `(r.body ~ '\|\|.*\|\|') AS has_spoilers`

const mediaObjectSelectSQL = `mo.id, mo.title, COALESCE(mo.original_title, ''), mo.type, mo.poster_url`

// catalogJoinSQL resolves the polymorphic reference through the catalog_items view.
const catalogJoinSQL = `INNER JOIN catalog_items mo ON mo.type = r.reviewable_type AND mo.id = r.reviewable_id`

// commentsCountSQL is the denormalized counter; a draft (incl. one unpublished by reports
// with comments kept) shows 0, since its comments are not readable.
const commentsCountSQL = `(CASE WHEN r.status = 'published' THEN r.comments_count ELSE 0 END)::bigint AS comments_count`

const unpublishedChangesSQL = `(r.published_revision IS NOT NULL AND r.published_revision <> r.revision) AS has_unpublished_changes`

// ReviewRepository reads reviews with counters (no aggregate hydration).
type ReviewRepository struct {
	pool *pgxpool.Pool
}

func NewReviewRepository(pool *pgxpool.Pool) *ReviewRepository {
	return &ReviewRepository{pool: pool}
}

func (r *ReviewRepository) Get(ctx context.Context, id, viewerID uuid.UUID) (ports.Review, error) {
	if r == nil || r.pool == nil || id == uuid.Nil {
		return ports.Review{}, contract.ErrNotFound
	}
	const query = `
		SELECT r.id, r.author_id, COALESCE(u.username, ''), COALESCE(user_photo(u), ''),
			($2 <> '00000000-0000-0000-0000-000000000000'::uuid
				AND EXISTS (
					SELECT 1 FROM follows f
					WHERE f.follower_id = $2 AND f.followee_id = r.author_id
				)
			) AS is_following,
			COALESCE(ac.avatar_frame, ''), COALESCE(ac.backdrop, ''), COALESCE(ac.nameplate, ''), COALESCE(ac.badge, ''),
			` + mediaObjectSelectSQL + `, r.title, r.rating, r.status, r.body,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND v.is_like) AS likes_count,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND NOT v.is_like) AS dislikes_count,
			r.views_count, ` + commentsCountSQL + `,
			(SELECT v.is_like FROM review_votes v WHERE v.review_id = r.id AND v.user_id = $2) AS viewer_is_like
		FROM reviews r
		` + catalogJoinSQL + `
		INNER JOIN users u ON u.id = r.author_id
		LEFT JOIN author_cosmetics ac ON ac.user_id = r.author_id
		WHERE r.id = $1
	`
	item, err := scanReview(r.pool.QueryRow(ctx, query, id, viewerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.Review{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.Review{}, fmt.Errorf("get review: %w", err)
	}
	item.HasSpoilers = hasSpoilerMarkup(item.Body)
	return item, nil
}

func (r *ReviewRepository) ListByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID, limit int) ([]ports.Review, error) {
	if !catalogcontract.IsType(media.Type) {
		return nil, contract.FieldError{Field: "mediaObjectType"}
	}
	if media.ID == uuid.Nil {
		return nil, contract.FieldError{Field: "mediaObjectId"}
	}
	return r.listByMedia(ctx, media, viewerID, limit, false)
}

func (r *ReviewRepository) TopByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID) ([]ports.Review, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	if !catalogcontract.IsType(media.Type) || media.ID == uuid.Nil {
		return nil, contract.ErrNotFound
	}
	var exists bool
	const existsSQL = `SELECT EXISTS (SELECT 1 FROM catalog_items WHERE type = $1 AND id = $2)`
	if err := r.pool.QueryRow(ctx, existsSQL, media.Type, media.ID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check media object: %w", err)
	}
	if !exists {
		return nil, contract.ErrNotFound
	}
	return r.listByMedia(ctx, media, viewerID, 5, true)
}

func (r *ReviewRepository) listByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID, limit int, top bool) ([]ports.Review, error) {
	order := "r.created_at DESC"
	if top {
		order = "r.likes_count DESC, r.created_at DESC, r.id DESC"
	}
	return r.list(ctx, `
		SELECT r.id, r.author_id, COALESCE(u.username, ''), COALESCE(user_photo(u), ''),
			COALESCE(ac.avatar_frame, ''), COALESCE(ac.backdrop, ''), COALESCE(ac.nameplate, ''), COALESCE(ac.badge, ''),
			`+mediaObjectSelectSQL+`, r.title, r.rating, r.status,
			`+spoilersExistSQL+`, (FALSE) AS has_unpublished_changes,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND v.is_like) AS likes_count,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND NOT v.is_like) AS dislikes_count,
			r.views_count, `+commentsCountSQL+`,
			(SELECT v.is_like FROM review_votes v WHERE v.review_id = r.id AND v.user_id = $2) AS viewer_is_like
		FROM reviews r
		`+catalogJoinSQL+`
		INNER JOIN users u ON u.id = r.author_id
		LEFT JOIN author_cosmetics ac ON ac.user_id = r.author_id
		WHERE r.reviewable_type = $4 AND r.reviewable_id = $1 AND r.status = 'published'
		ORDER BY `+order+`
		LIMIT $3
	`, media.ID, viewerID, limit, media.Type)
}

// MediaRating averages published ratings of a work; served by the (reviewable_type, reviewable_id) index.
func (r *ReviewRepository) MediaRating(ctx context.Context, media catalogcontract.Key) (contract.MediaRating, error) {
	if r == nil || r.pool == nil {
		return contract.MediaRating{}, contract.ErrInvalid
	}
	const query = `
		SELECT ROUND(AVG(r.rating)::numeric, 1)::float8, COUNT(r.rating)
		FROM reviews r
		WHERE r.reviewable_type = $1 AND r.reviewable_id = $2 AND r.status = 'published'
	`
	var out contract.MediaRating
	if err := r.pool.QueryRow(ctx, query, media.Type, media.ID).Scan(&out.Average, &out.Count); err != nil {
		return contract.MediaRating{}, fmt.Errorf("media rating: %w", err)
	}
	return out, nil
}

// UserMediaRatings returns the user's published ratings of the given works; the others are absent.
func (r *ReviewRepository) UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]contract.UserRating, error) {
	out := make(map[catalogcontract.Key]contract.UserRating, len(media))
	if len(media) == 0 {
		return out, nil
	}
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	types, ids := make([]string, len(media)), make([]uuid.UUID, len(media))
	for i, key := range media {
		types[i], ids[i] = key.Type, key.ID
	}
	const query = `
		SELECT r.reviewable_type, r.reviewable_id, r.id, r.rating
		FROM reviews r
		INNER JOIN unnest($2::text[], $3::uuid[]) AS k(type, id)
			ON k.type = r.reviewable_type AND k.id = r.reviewable_id
		WHERE r.author_id = $1 AND r.status = 'published'
	`
	rows, err := r.pool.Query(ctx, query, userID, types, ids)
	if err != nil {
		return nil, fmt.Errorf("user media ratings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key catalogcontract.Key
		var rating contract.UserRating
		if err := rows.Scan(&key.Type, &key.ID, &rating.ReviewID, &rating.Rating); err != nil {
			return nil, fmt.Errorf("scan user media rating: %w", err)
		}
		out[key] = rating
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("user media ratings: %w", err)
	}
	return out, nil
}

func (r *ReviewRepository) ListByAuthor(ctx context.Context, authorID, viewerID uuid.UUID, publishedOnly bool, limit int) ([]ports.Review, error) {
	if authorID == uuid.Nil {
		return nil, contract.FieldError{Field: "authorId"}
	}
	// Public lists show the published version; the author's own list shows the working one.
	statusFilter := " AND r.status = 'published'"
	content := `r.title, r.rating, r.status, ` + spoilersExistSQL + `, (FALSE) AS has_unpublished_changes`
	if !publishedOnly {
		statusFilter = ""
		content = `r.draft_title, r.draft_rating, r.status,
			(r.draft_body ~ '\|\|.*\|\|') AS has_spoilers,
			` + unpublishedChangesSQL
	}
	return r.list(ctx, `
		SELECT r.id, r.author_id, COALESCE(u.username, ''), COALESCE(user_photo(u), ''),
			COALESCE(ac.avatar_frame, ''), COALESCE(ac.backdrop, ''), COALESCE(ac.nameplate, ''), COALESCE(ac.badge, ''),
			`+mediaObjectSelectSQL+`, `+content+`,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND v.is_like) AS likes_count,
			(SELECT COUNT(*) FROM review_votes v WHERE v.review_id = r.id AND NOT v.is_like) AS dislikes_count,
			r.views_count, `+commentsCountSQL+`,
			(SELECT v.is_like FROM review_votes v WHERE v.review_id = r.id AND v.user_id = $2) AS viewer_is_like
		FROM reviews r
		`+catalogJoinSQL+`
		INNER JOIN users u ON u.id = r.author_id
		LEFT JOIN author_cosmetics ac ON ac.user_id = r.author_id
		WHERE r.author_id = $1`+statusFilter+`
		ORDER BY r.created_at DESC
		LIMIT $3
	`, authorID, viewerID, limit)
}

// list runs query with $1=filterID, $2=viewerID, $3=limit and any extra filter args from $4 on.
func (r *ReviewRepository) list(ctx context.Context, query string, filterID, viewerID uuid.UUID, limit int, extra ...any) ([]ports.Review, error) {
	if r == nil || r.pool == nil {
		return nil, contract.ErrInvalid
	}
	if limit <= 0 || limit > maxListLimit {
		limit = 20
	}
	args := append([]any{filterID, viewerID, limit}, extra...)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list reviews: %w", err)
	}
	defer rows.Close()
	out := make([]ports.Review, 0)
	for rows.Next() {
		item, err := scanListReview(rows)
		if err != nil {
			return nil, fmt.Errorf("scan review: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list reviews: %w", err)
	}
	return out, nil
}

func scanReview(row pgx.Row) (ports.Review, error) {
	var item ports.Review
	var poster *string
	err := row.Scan(
		&item.ID, &item.AuthorID, &item.Author.Username, &item.Author.PhotoURL, &item.Author.IsFollowing,
		&item.Author.AvatarFrame, &item.Author.Backdrop, &item.Author.Nameplate, &item.Author.Badge,
		&item.MediaObject.ID, &item.MediaObject.Title, &item.MediaObject.OriginalTitle, &item.MediaObject.Type, &poster,
		&item.Title, &item.Rating, &item.Status, &item.Body,
		&item.LikesCount, &item.DislikesCount, &item.ViewsCount, &item.CommentsCount,
		&item.ViewerIsLike,
	)
	if err != nil {
		return ports.Review{}, err
	}
	item.Author.ID = item.AuthorID
	if poster != nil {
		item.MediaObject.PosterURL = *poster
	}
	return item, nil
}

func scanListReview(row pgx.Row) (ports.Review, error) {
	var item ports.Review
	var poster *string
	err := row.Scan(
		&item.ID, &item.AuthorID, &item.Author.Username, &item.Author.PhotoURL,
		&item.Author.AvatarFrame, &item.Author.Backdrop, &item.Author.Nameplate, &item.Author.Badge,
		&item.MediaObject.ID, &item.MediaObject.Title, &item.MediaObject.OriginalTitle, &item.MediaObject.Type, &poster,
		&item.Title, &item.Rating, &item.Status,
		&item.HasSpoilers, &item.HasUnpublishedChanges,
		&item.LikesCount, &item.DislikesCount, &item.ViewsCount, &item.CommentsCount,
		&item.ViewerIsLike,
	)
	if err != nil {
		return ports.Review{}, err
	}
	item.Author.ID = item.AuthorID
	if poster != nil {
		item.MediaObject.PosterURL = *poster
	}
	return item, nil
}

// hasSpoilerMarkup is true when body contains at least one ||...|| pair.
func hasSpoilerMarkup(body string) bool {
	i := strings.Index(body, "||")
	if i < 0 {
		return false
	}
	return strings.Contains(body[i+2:], "||")
}

// Editor returns the working version; only the author can see it.
func (r *ReviewRepository) Editor(ctx context.Context, id, authorID uuid.UUID) (ports.EditorReview, error) {
	return r.editor(ctx, `r.id = $1 AND r.author_id = $2`, id, authorID)
}

func (r *ReviewRepository) EditorByMedia(ctx context.Context, authorID uuid.UUID, media catalogcontract.Key) (ports.EditorReview, error) {
	if !catalogcontract.IsType(media.Type) {
		return ports.EditorReview{}, contract.ErrNotFound
	}
	return r.editor(ctx, `r.reviewable_type = $3 AND r.reviewable_id = $1 AND r.author_id = $2`, media.ID, authorID, media.Type)
}

// editor runs the lookup with $1=filterID, $2=authorID and any extra filter args from $3 on.
func (r *ReviewRepository) editor(ctx context.Context, where string, filterID, authorID uuid.UUID, extra ...any) (ports.EditorReview, error) {
	if r == nil || r.pool == nil || filterID == uuid.Nil || authorID == uuid.Nil {
		return ports.EditorReview{}, contract.ErrNotFound
	}
	query := `
		SELECT r.id, ` + mediaObjectSelectSQL + `, r.status, r.draft_title, r.draft_rating, r.draft_body,
			r.revision, ` + unpublishedChangesSQL + `, r.published_at
		FROM reviews r
		` + catalogJoinSQL + `
		WHERE ` + where
	var item ports.EditorReview
	var poster *string
	args := append([]any{filterID, authorID}, extra...)
	err := r.pool.QueryRow(ctx, query, args...).Scan(
		&item.ID, &item.MediaObject.ID, &item.MediaObject.Title, &item.MediaObject.OriginalTitle, &item.MediaObject.Type, &poster,
		&item.Status, &item.Title, &item.Rating, &item.Body,
		&item.Revision, &item.HasUnpublishedChanges, &item.PublishedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.EditorReview{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.EditorReview{}, fmt.Errorf("get editor review: %w", err)
	}
	if poster != nil {
		item.MediaObject.PosterURL = *poster
	}
	return item, nil
}
