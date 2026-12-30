package query

import (
	"context"

	"github.com/google/uuid"

	"review-api/internal/modules/lists/contract"
	"review-api/internal/modules/lists/internal/application/ports"
	"review-api/internal/modules/lists/internal/domain"
)

// Rating is one board made of the public tops of a template.
type Rating struct {
	Tops    int
	Entries []domain.Entry
}

type RatingHandler struct {
	templates *GetTemplateHandler
	repo      ports.RatingReader
}

func NewRatingHandler(templates *GetTemplateHandler, repo ports.RatingReader) *RatingHandler {
	return &RatingHandler{templates: templates, repo: repo}
}

// Handle returns the rating to whoever may open the template and whether the viewer is its author.
// contract.ErrNotFound when the template has no rating.
func (h *RatingHandler) Handle(ctx context.Context, templateID, viewerID uuid.UUID) (Rating, bool, error) {
	if h == nil || h.repo == nil {
		return Rating{}, false, contract.ErrInvalid
	}
	tpl, isOwner, err := h.templates.Handle(ctx, templateID, viewerID)
	if err != nil {
		return Rating{}, false, err
	}
	if !tpl.HasRating {
		return Rating{}, false, contract.ErrNotFound
	}
	// shortcut: counted on every request, cache for a minute if a template gets thousands of views an hour
	tops, scores, err := h.repo.RatingScores(ctx, templateID)
	if err != nil {
		return Rating{}, false, err
	}
	return Rating{Tops: tops, Entries: domain.Rating(tpl.Template, scores)}, isOwner, nil
}
