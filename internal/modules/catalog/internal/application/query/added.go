package query

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
)

const (
	defaultAddedPage = 20
	maxAddedPage     = 100
)

type AddedPage struct {
	Items      []ports.AddedTitle
	NextCursor string // empty on the last page
}

// AddedTitlesHandler lists the titles people added, for the owner.
type AddedTitlesHandler struct{ repo ports.AddedReader }

func NewAddedTitlesHandler(repo ports.AddedReader) *AddedTitlesHandler {
	return &AddedTitlesHandler{repo: repo}
}

func (h *AddedTitlesHandler) Handle(ctx context.Context, rawCursor string, limit int) (AddedPage, error) {
	if limit == 0 {
		limit = defaultAddedPage
	}
	if limit < 1 || limit > maxAddedPage {
		return AddedPage{}, contract.FieldError{Field: "limit", Index: -1}
	}
	after, err := parseAddedCursor(rawCursor)
	if err != nil {
		return AddedPage{}, err
	}
	items, err := h.repo.Added(ctx, after, limit+1)
	if err != nil {
		return AddedPage{}, err
	}
	page := AddedPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = last.AddedAt.UTC().Format(time.RFC3339Nano) + "_" + last.ID.String()
	}
	return page, nil
}

func parseAddedCursor(raw string) (*ports.AddedCursor, error) {
	if raw == "" {
		return nil, nil
	}
	at, id, _ := strings.Cut(raw, "_")
	parsedAt, timeErr := time.Parse(time.RFC3339Nano, at)
	parsedID, idErr := uuid.Parse(id)
	if timeErr != nil || idErr != nil {
		return nil, contract.FieldError{Field: "cursor", Index: -1}
	}
	return &ports.AddedCursor{At: parsedAt, ID: parsedID}, nil
}
