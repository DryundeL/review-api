package query

import (
	"context"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

const (
	defaultLimit = 20
	maxLimit     = 50
	maxOffset    = 10_000
)

type ListHandler struct {
	repo ports.Reader
}

func NewListHandler(repo ports.Reader) *ListHandler {
	return &ListHandler{repo: repo}
}

// Handle lists a user's completions; typeCode "" means every type.
func (h *ListHandler) Handle(ctx context.Context, userID uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error) {
	if h == nil || h.repo == nil {
		return nil, 0, contract.ErrInvalid
	}
	if userID == uuid.Nil {
		return nil, 0, contract.FieldError{Field: "id"}
	}
	if typeCode != "" && !catalogcontract.IsType(typeCode) {
		return nil, 0, contract.FieldError{Field: "type"}
	}
	limit, err := pageLimit(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return h.repo.List(ctx, userID, typeCode, limit, offset)
}

// pageLimit applies the default and maximum page size and rejects offsets out of range.
func pageLimit(limit, offset int) (int, error) {
	if offset < 0 || offset > maxOffset {
		return 0, contract.FieldError{Field: "offset"}
	}
	switch {
	case limit < 1:
		return defaultLimit, nil
	case limit > maxLimit:
		return maxLimit, nil
	default:
		return limit, nil
	}
}

type StatusHandler struct {
	repo ports.Reader
}

func NewStatusHandler(repo ports.Reader) *StatusHandler {
	return &StatusHandler{repo: repo}
}

// Handle returns when the user completed the work, or nil.
func (h *StatusHandler) Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error) {
	if h == nil || h.repo == nil {
		return nil, contract.ErrInvalid
	}
	if _, err := domain.NewCompletion(userID, media); err != nil {
		return nil, err
	}
	return h.repo.Status(ctx, userID, media)
}
