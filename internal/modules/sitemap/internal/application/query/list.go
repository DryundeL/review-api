package query

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	catalog "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/sitemap/internal/application/ports"
)

var ErrInvalid = errors.New("invalid sitemap request")

const (
	defaultLimit = 500
	maxLimit     = 1000
)

type Request struct {
	Entity string
	After  uuid.UUID
	Limit  int
}

type Item struct {
	ID        uuid.UUID `json:"id"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Page struct {
	Items      []Item `json:"items"`
	NextCursor string `json:"nextCursor"`
}

type MediaRequest struct {
	After catalog.Key // zero value: first page
	Limit int
}

type MediaItem struct {
	Type      string     `json:"type"`
	ID        uuid.UUID  `json:"id"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type MediaPage struct {
	Items      []MediaItem `json:"items"`
	NextCursor string      `json:"nextCursor"`
}

func ParseRequest(entity, limit, cursor string) (Request, error) {
	n, err := parseLimit(limit)
	if err != nil {
		return Request{}, err
	}
	req := Request{Entity: entity, Limit: n}
	if cursor != "" {
		id, err := uuid.Parse(cursor)
		if err != nil || id == uuid.Nil {
			return Request{}, ErrInvalid
		}
		req.After = id
	}
	if !valid(req) {
		return Request{}, ErrInvalid
	}
	return req, nil
}

// ParseMediaRequest accepts the cursor "<type>:<uuid>" that MediaPage.NextCursor produces.
func ParseMediaRequest(limit, cursor string) (MediaRequest, error) {
	n, err := parseLimit(limit)
	if err != nil {
		return MediaRequest{}, err
	}
	req := MediaRequest{Limit: n}
	if cursor != "" {
		typeCode, id, ok := strings.Cut(cursor, ":")
		if !ok {
			return MediaRequest{}, ErrInvalid
		}
		key, err := catalog.ParseKey(typeCode, id)
		if err != nil || key.Type != typeCode {
			return MediaRequest{}, ErrInvalid
		}
		req.After = key
	}
	if !validLimit(req.Limit) {
		return MediaRequest{}, ErrInvalid
	}
	return req, nil
}

func parseLimit(limit string) (int, error) {
	if limit == "" {
		return defaultLimit, nil
	}
	n, err := strconv.Atoi(limit)
	if err != nil {
		return 0, ErrInvalid
	}
	return n, nil
}

func validLimit(n int) bool { return n >= 1 && n <= maxLimit }

func valid(req Request) bool {
	switch req.Entity {
	case "reviews", "authors", "list-results":
		return validLimit(req.Limit)
	}
	return false
}

func validMedia(req MediaRequest) bool {
	return validLimit(req.Limit) && (req.After.IsZero() || (catalog.IsType(req.After.Type) && req.After.ID != uuid.Nil))
}

// lastmod normalizes timestamps for <lastmod>: UTC, whole seconds.
func lastmod(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

type ListHandler struct{ repo ports.Reader }

func NewListHandler(repo ports.Reader) *ListHandler { return &ListHandler{repo: repo} }

func (h *ListHandler) Handle(ctx context.Context, req Request) (Page, error) {
	if !valid(req) {
		return Page{}, ErrInvalid
	}
	entries, err := h.repo.List(ctx, req.Entity, req.After, req.Limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: make([]Item, 0, min(len(entries), req.Limit))}
	if len(entries) > req.Limit {
		entries = entries[:req.Limit]
		page.NextCursor = entries[len(entries)-1].ID.String()
	}
	for _, e := range entries {
		page.Items = append(page.Items, Item{ID: e.ID, UpdatedAt: lastmod(e.UpdatedAt)})
	}
	return page, nil
}

func (h *ListHandler) HandleMedia(ctx context.Context, req MediaRequest) (MediaPage, error) {
	if !validMedia(req) {
		return MediaPage{}, ErrInvalid
	}
	entries, err := h.repo.ListMedia(ctx, req.After, req.Limit+1)
	if err != nil {
		return MediaPage{}, err
	}
	page := MediaPage{Items: make([]MediaItem, 0, min(len(entries), req.Limit))}
	if len(entries) > req.Limit {
		entries = entries[:req.Limit]
		last := entries[len(entries)-1].Key
		page.NextCursor = last.Type + ":" + last.ID.String()
	}
	for _, e := range entries {
		item := MediaItem{Type: e.Key.Type, ID: e.Key.ID}
		if e.UpdatedAt != nil {
			at := lastmod(*e.UpdatedAt)
			item.UpdatedAt = &at
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}
