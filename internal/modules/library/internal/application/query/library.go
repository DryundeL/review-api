package query

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

type EntryHandler struct {
	repo    ports.Reader
	ratings ports.RatingReader
}

func NewEntryHandler(repo ports.Reader, ratings ports.RatingReader) *EntryHandler {
	return &EntryHandler{repo: repo, ratings: ratings}
}

// Handle returns the user's entry for the work, or nil.
func (h *EntryHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*ports.Entry, error) {
	if h == nil || h.repo == nil || h.ratings == nil {
		return nil, contract.ErrInvalid
	}
	if _, err := domain.NewCompletion(userID, media); err != nil {
		return nil, err
	}
	entry, err := h.repo.Entry(ctx, userID, media)
	if err != nil || entry == nil {
		return nil, err
	}
	items := []ports.Entry{*entry}
	if err := attachReviews(ctx, h.ratings, userID, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

type LibraryHandler struct {
	repo    ports.Reader
	ratings ports.RatingReader
}

func NewLibraryHandler(repo ports.Reader, ratings ports.RatingReader) *LibraryHandler {
	return &LibraryHandler{repo: repo, ratings: ratings}
}

func (h *LibraryHandler) Handle(ctx context.Context, userID uuid.UUID, filter ports.Filter) (ports.Page, error) {
	if h == nil || h.repo == nil || h.ratings == nil {
		return ports.Page{}, contract.ErrInvalid
	}
	if userID == uuid.Nil {
		return ports.Page{}, contract.FieldError{Field: "id"}
	}
	if filter.Type != "" && !catalogcontract.IsType(filter.Type) {
		return ports.Page{}, contract.FieldError{Field: "type"}
	}
	if filter.Status != "" {
		if _, err := domain.ParseStatus(string(filter.Status)); err != nil {
			return ports.Page{}, err
		}
	}
	limit, err := pageLimit(filter.Limit, filter.Offset)
	if err != nil {
		return ports.Page{}, err
	}
	filter.Limit = limit
	page, err := h.repo.Library(ctx, userID, filter)
	if err != nil {
		return ports.Page{}, err
	}
	if err := attachReviews(ctx, h.ratings, userID, page.Items); err != nil {
		return ports.Page{}, err
	}
	return page, nil
}

// attachReviews fills Review in place with one lookup for all items.
func attachReviews(ctx context.Context, ratings ports.RatingReader, userID uuid.UUID, items []ports.Entry) error {
	if len(items) == 0 {
		return nil
	}
	keys := make([]catalogcontract.Key, len(items))
	for i, item := range items {
		keys[i] = catalogcontract.Key{Type: item.Media.Type, ID: item.Media.ID}
	}
	found, err := ratings.UserMediaRatings(ctx, userID, keys)
	if err != nil {
		return fmt.Errorf("library review ratings: %w", err)
	}
	for i, key := range keys {
		if rating, ok := found[key]; ok {
			items[i].Review = &rating
		}
	}
	return nil
}
