package query

import (
	"context"
	"fmt"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
)

// shortcut: no paging, add a cursor when 100 reviews with complaints are not enough.
const maxReportedReviews = 100

type ReportedReviewsHandler struct {
	repo ports.ReportReader
}

func NewReportedReviewsHandler(repo ports.ReportReader) *ReportedReviewsHandler {
	return &ReportedReviewsHandler{repo: repo}
}

// Handle lists reviews with complaints, the latest complaint first.
func (h *ReportedReviewsHandler) Handle(ctx context.Context, limit int) ([]ports.ReportedReview, error) {
	if h == nil || h.repo == nil || limit < 1 {
		return nil, contract.ErrInvalid
	}
	items, err := h.repo.ReportedReviews(ctx, min(limit, maxReportedReviews))
	if err != nil {
		return nil, fmt.Errorf("reported reviews: %w", err)
	}
	return items, nil
}
