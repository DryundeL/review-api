package query

import (
	"context"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
)

type GetReviewHandler struct {
	repo ports.ReviewReader
}

func NewGetReviewHandler(repo ports.ReviewReader) *GetReviewHandler {
	return &GetReviewHandler{repo: repo}
}

// Handle returns the published version only, even to the author; anything else is 404.
func (h *GetReviewHandler) Handle(ctx context.Context, id, viewerID uuid.UUID) (ports.Review, error) {
	if h == nil || h.repo == nil {
		return ports.Review{}, contract.ErrInvalid
	}
	item, err := h.repo.Get(ctx, id, viewerID)
	if err != nil {
		return ports.Review{}, err
	}
	if item.Status != domain.StatusPublished {
		return ports.Review{}, contract.ErrNotFound
	}
	return item, nil
}

// MediaRatingHandler returns the average published rating of a work.
type MediaRatingHandler struct {
	repo ports.RatingReader
}

func NewMediaRatingHandler(repo ports.RatingReader) *MediaRatingHandler {
	return &MediaRatingHandler{repo: repo}
}

func (h *MediaRatingHandler) Handle(ctx context.Context, media catalogcontract.Key) (contract.MediaRating, error) {
	if h == nil || h.repo == nil {
		return contract.MediaRating{}, contract.ErrInvalid
	}
	if err := domain.ValidateMedia(media); err != nil {
		return contract.MediaRating{}, err
	}
	return h.repo.MediaRating(ctx, media)
}

type ListReviewsHandler struct {
	repo ports.ReviewReader
}

func NewListReviewsHandler(repo ports.ReviewReader) *ListReviewsHandler {
	return &ListReviewsHandler{repo: repo}
}

func (h *ListReviewsHandler) Handle(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID, limit int) ([]ports.Review, error) {
	if h == nil || h.repo == nil {
		return nil, contract.ErrInvalid
	}
	if err := domain.ValidateMedia(media); err != nil {
		return nil, err
	}
	return h.repo.ListByMedia(ctx, media, viewerID, limit)
}

func (h *ListReviewsHandler) ByAuthor(ctx context.Context, authorID, viewerID uuid.UUID, publishedOnly bool, limit int) ([]ports.Review, error) {
	if h == nil || h.repo == nil {
		return nil, contract.ErrInvalid
	}
	return h.repo.ListByAuthor(ctx, authorID, viewerID, publishedOnly, limit)
}

// TopByMedia returns at most five published reviews, ranked by likes.
func (h *ListReviewsHandler) TopByMedia(ctx context.Context, media catalogcontract.Key, viewerID uuid.UUID) ([]ports.Review, error) {
	if h == nil || h.repo == nil {
		return nil, contract.ErrInvalid
	}
	if domain.ValidateMedia(media) != nil {
		return nil, contract.ErrNotFound
	}
	return h.repo.TopByMedia(ctx, media, viewerID)
}

type EditorReviewHandler struct {
	repo ports.ReviewReader
}

func NewEditorReviewHandler(repo ports.ReviewReader) *EditorReviewHandler {
	return &EditorReviewHandler{repo: repo}
}

// ByMedia finds the author's own review of a media object; 404 when there is none yet.
func (h *EditorReviewHandler) ByMedia(ctx context.Context, authorID uuid.UUID, media catalogcontract.Key) (ports.EditorReview, error) {
	if h == nil || h.repo == nil {
		return ports.EditorReview{}, contract.ErrInvalid
	}
	if err := domain.ValidateMedia(media); err != nil {
		return ports.EditorReview{}, err
	}
	return h.repo.EditorByMedia(ctx, authorID, media)
}
