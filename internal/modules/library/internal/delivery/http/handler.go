package libraryhttp

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

type Marker interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (time.Time, error)
}

type Unmarker interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) error
}

type StatusReader interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*time.Time, error)
}

type Lister interface {
	Handle(ctx context.Context, userID uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error)
}

type HandlerDeps struct {
	Mark   Marker
	Unmark Unmarker
	Status StatusReader
	List   Lister

	Change  Changer
	Remove  Remover
	Entry   EntryReader
	Library LibraryReader

	Users UserResolver
}

type Handler struct {
	deps HandlerDeps
}

func NewHandler(deps HandlerDeps) *Handler {
	return &Handler{deps: deps}
}

func (h *Handler) Mark(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	at, err := h.deps.Mark.Handle(c.Request().Context(), userID, media)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, statusJSON{Completed: true, CompletedAt: &at})
}

func (h *Handler) Unmark(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	if err := h.deps.Unmark.Handle(c.Request().Context(), userID, media); err != nil {
		return mapError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Handler) Status(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	at, err := h.deps.Status.Handle(c.Request().Context(), userID, media)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, statusJSON{Completed: at != nil, CompletedAt: at})
}

// ProfileCompletions is the completions tab of any profile; ProfileAccess runs before it.
func (h *Handler) ProfileCompletions(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	subjectID, err := uuid.Parse(c.Param("id"))
	if err != nil || subjectID == uuid.Nil {
		return mapError(contract.FieldError{Field: "id"})
	}
	return h.list(c, subjectID)
}

func (h *Handler) MyCompletions(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	return h.list(c, userID)
}

func (h *Handler) list(c echo.Context, userID uuid.UUID) error {
	limit, offset, err := parsePage(c)
	if err != nil {
		return mapError(err)
	}
	items, total, err := h.deps.List.Handle(c.Request().Context(), userID, c.QueryParam("type"), limit, offset)
	if err != nil {
		return mapError(err)
	}
	out := listJSON{Items: make([]itemJSON, 0, len(items)), Total: total}
	for _, item := range items {
		out.Items = append(out.Items, itemJSON{
			MediaObject: toMediaJSON(item.Media),
			CompletedAt: item.CompletedAt,
		})
	}
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) callerAndWork(c echo.Context) (uuid.UUID, catalogcontract.Key, error) {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.requireUser(c)
	if err != nil {
		return uuid.Nil, catalogcontract.Key{}, err
	}
	media, err := catalogcontract.ParseKey(c.Param("type"), c.Param("id"))
	if err != nil {
		var field catalogcontract.FieldError
		name := "mediaObjectId"
		if errors.As(err, &field) {
			name = field.Field
		}
		return uuid.Nil, catalogcontract.Key{}, mapError(contract.FieldError{Field: name})
	}
	return userID, media, nil
}

func (h *Handler) requireUser(c echo.Context) (uuid.UUID, error) {
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil || h.deps.Users == nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	userID, err := h.deps.Users.UserID(c.Request().Context(), id.TelegramID)
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	return userID, nil
}

// parsePage rejects malformed numbers; range limits are applied by the query handler.
func parsePage(c echo.Context) (limit, offset int, err error) {
	if raw := c.QueryParam("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 {
			return 0, 0, contract.FieldError{Field: "limit"}
		}
	}
	if raw := c.QueryParam("offset"); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 {
			return 0, 0, contract.FieldError{Field: "offset"}
		}
	}
	return limit, offset, nil
}

type statusJSON struct {
	Completed   bool       `json:"completed"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

type mediaJSON struct {
	ID            string `json:"id"`
	Type          string `json:"type"`
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	PosterURL     string `json:"posterUrl,omitempty"`
}

func toMediaJSON(m catalogcontract.MediaObjectRef) mediaJSON {
	return mediaJSON{ID: m.ID.String(), Type: m.Type, Title: m.Title, OriginalTitle: m.OriginalTitle, PosterURL: m.PosterURL}
}

type itemJSON struct {
	MediaObject mediaJSON `json:"mediaObject"`
	CompletedAt time.Time `json:"completedAt"`
}

type listJSON struct {
	Items []itemJSON `json:"items"`
	Total int64      `json:"total"`
}

func mapError(err error) error {
	var field contract.FieldError
	switch {
	case errors.As(err, &field):
		return &httperr.Error{
			Status:  http.StatusUnprocessableEntity,
			Code:    "VALIDATION_ERROR",
			Message: "invalid library entry",
			Details: map[string]string{"field": field.Field},
		}
	case errors.Is(err, contract.ErrNotFound):
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "not found")
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid library entry")
	default:
		return err
	}
}
