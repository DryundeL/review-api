package query

import (
	"context"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 50
)

// Cursor kinds bind a cursor to the list it came from.
const (
	kindPublic  = "battles:public"
	kindProfile = "battles:profile"
	kindReports = "battles:reports"
)

type Page struct {
	Items      []ports.BattleView
	NextCursor string // empty on the last page
}

type BattleHandler struct {
	repo ports.Reader
}

func NewBattleHandler(repo ports.Reader) *BattleHandler {
	return &BattleHandler{repo: repo}
}

func (h *BattleHandler) Get(ctx context.Context, id, viewerID uuid.UUID) (ports.BattleView, error) {
	if h == nil || h.repo == nil {
		return ports.BattleView{}, contract.ErrInvalid
	}
	return h.repo.Battle(ctx, id, viewerID)
}

// List returns the public section, newest first, or one author's battles when authorID is set.
// Profile privacy is enforced by the caller.
func (h *BattleHandler) List(ctx context.Context, authorID, viewerID uuid.UUID, rawCursor string, limit int) (Page, error) {
	if h == nil || h.repo == nil {
		return Page{}, contract.ErrInvalid
	}
	kind := kindPublic
	if authorID != uuid.Nil {
		kind = kindProfile
	}
	limit, after, err := pageParams(rawCursor, kind, limit)
	if err != nil {
		return Page{}, err
	}
	items, err := h.repo.List(ctx, ports.ListQuery{AuthorID: authorID, ViewerID: viewerID, After: after, Limit: limit + 1})
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		if page.NextCursor, err = encodeCursor(kind, ports.PageCursor{T: last.CreatedAt, ID: last.ID}); err != nil {
			return Page{}, err
		}
	}
	return page, nil
}

type ReportPage struct {
	Items      []ports.ReportCard
	NextCursor string
}

type ReportQueueHandler struct {
	repo ports.ReportReader
}

func NewReportQueueHandler(repo ports.ReportReader) *ReportQueueHandler {
	return &ReportQueueHandler{repo: repo}
}

// Handle lists open reports for the moderator, oldest first.
func (h *ReportQueueHandler) Handle(ctx context.Context, rawCursor string, limit int) (ReportPage, error) {
	if h == nil || h.repo == nil {
		return ReportPage{}, contract.ErrInvalid
	}
	limit, after, err := pageParams(rawCursor, kindReports, limit)
	if err != nil {
		return ReportPage{}, err
	}
	cards, err := h.repo.OpenReports(ctx, after, limit+1)
	if err != nil {
		return ReportPage{}, err
	}
	page := ReportPage{Items: cards}
	if len(cards) > limit {
		page.Items = cards[:limit]
		last := page.Items[limit-1]
		if page.NextCursor, err = encodeCursor(kindReports, ports.PageCursor{T: last.CreatedAt, ID: last.ID}); err != nil {
			return ReportPage{}, err
		}
	}
	return page, nil
}
