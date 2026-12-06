package query

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
)

type GetMediaObjectHandler struct {
	repo ports.Reader
}

func NewGetMediaObjectHandler(repo ports.Reader) *GetMediaObjectHandler {
	return &GetMediaObjectHandler{repo: repo}
}

func (h *GetMediaObjectHandler) Handle(ctx context.Context, key contract.Key) (ports.MediaObject, error) {
	if h == nil || h.repo == nil || key.ID == uuid.Nil || !contract.IsType(key.Type) {
		return ports.MediaObject{}, contract.ErrNotFound
	}
	return h.repo.Get(ctx, key)
}

// GetMediaObjectDetailHandler adds the rating summary to a work for its detail page.
type GetMediaObjectDetailHandler struct {
	get     *GetMediaObjectHandler
	ratings ports.Ratings
}

func NewGetMediaObjectDetailHandler(get *GetMediaObjectHandler, ratings ports.Ratings) *GetMediaObjectDetailHandler {
	return &GetMediaObjectDetailHandler{get: get, ratings: ratings}
}

func (h *GetMediaObjectDetailHandler) Handle(ctx context.Context, key contract.Key) (ports.MediaObjectDetail, error) {
	if h == nil || h.get == nil || h.ratings == nil {
		return ports.MediaObjectDetail{}, contract.ErrInvalid
	}
	item, err := h.get.Handle(ctx, key)
	if err != nil {
		return ports.MediaObjectDetail{}, err
	}
	rating, err := h.ratings.MediaRating(ctx, contract.Key{Type: item.Type, ID: item.ID})
	if err != nil {
		return ports.MediaObjectDetail{}, err
	}
	return ports.MediaObjectDetail{MediaObject: item, Rating: rating}, nil
}

type SearchMediaObjectsHandler struct {
	repo ports.Reader
}

func NewSearchMediaObjectsHandler(repo ports.Reader) *SearchMediaObjectsHandler {
	return &SearchMediaObjectsHandler{repo: repo}
}

func (h *SearchMediaObjectsHandler) Handle(ctx context.Context, query, typeCode string, limit int) ([]ports.MediaObject, error) {
	if h == nil || h.repo == nil {
		return nil, contract.ErrInvalid
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 100 {
		return nil, contract.FieldError{Field: "q", Index: -1}
	}
	typeCode = strings.TrimSpace(typeCode)
	if typeCode != "" && !contract.IsType(typeCode) {
		return nil, contract.FieldError{Field: "type", Index: -1}
	}
	if limit <= 0 || limit > 50 {
		return nil, contract.FieldError{Field: "limit", Index: -1}
	}
	return h.repo.Search(ctx, query, typeCode, limit)
}
