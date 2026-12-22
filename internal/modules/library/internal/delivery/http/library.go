package libraryhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/domain"
)

const maxEntryBody = 1024

type Changer interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key, change domain.Change, source domain.Source) (domain.State, error)
}

type Remover interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) error
}

type EntryReader interface {
	Handle(ctx context.Context, userID uuid.UUID, media catalogcontract.Key) (*ports.Entry, error)
}

type LibraryReader interface {
	Handle(ctx context.Context, userID uuid.UUID, filter ports.Filter) (ports.Page, error)
}

func (h *Handler) GetEntry(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	entry, err := h.deps.Entry.Handle(c.Request().Context(), userID, media)
	if err != nil {
		return mapError(err)
	}
	if entry == nil {
		return c.JSON(http.StatusOK, entryBody{})
	}
	return c.JSON(http.StatusOK, entryBody{Entry: toEntryJSON(*entry)})
}

func (h *Handler) PatchEntry(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	change, err := decodeChange(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	if _, err := h.deps.Change.Handle(ctx, userID, media, change, domain.SourceUser); err != nil {
		return mapError(err)
	}
	entry, err := h.deps.Entry.Handle(ctx, userID, media)
	if err != nil {
		return mapError(err)
	}
	if entry == nil { // removed by a parallel request
		return mapError(contract.ErrNotFound)
	}
	return c.JSON(http.StatusOK, entryBody{Entry: toEntryJSON(*entry)})
}

func (h *Handler) DeleteEntry(c echo.Context) error {
	userID, media, err := h.callerAndWork(c)
	if err != nil {
		return err
	}
	if err := h.deps.Remove.Handle(c.Request().Context(), userID, media); err != nil {
		return mapError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Handler) MyLibrary(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	return h.library(c, userID)
}

// ProfileLibrary is the library tab of any profile; ProfileAccess runs before it.
func (h *Handler) ProfileLibrary(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	subjectID, err := uuid.Parse(c.Param("id"))
	if err != nil || subjectID == uuid.Nil {
		return mapError(contract.FieldError{Field: "id"})
	}
	return h.library(c, subjectID)
}

func (h *Handler) library(c echo.Context, userID uuid.UUID) error {
	limit, offset, err := parsePage(c)
	if err != nil {
		return mapError(err)
	}
	page, err := h.deps.Library.Handle(c.Request().Context(), userID, ports.Filter{
		Status: domain.Status(c.QueryParam("status")), Type: c.QueryParam("type"), Limit: limit, Offset: offset,
	})
	if err != nil {
		return mapError(err)
	}
	out := libraryJSON{Items: make([]libraryItemJSON, 0, len(page.Items)), Total: page.Total, StatusCounts: statusCountsJSON(page.Counts)}
	for _, item := range page.Items {
		out.Items = append(out.Items, libraryItemJSON{MediaObject: toMediaJSON(item.Media), Entry: toEntryJSON(item)})
	}
	return c.JSON(http.StatusOK, out)
}

// decodeChange keeps omitted fields apart from null ones: null clears progress and rating.
func decodeChange(c echo.Context) (domain.Change, error) {
	var body struct {
		Status   json.RawMessage `json:"status"`
		Progress json.RawMessage `json:"progress"`
		Rating   json.RawMessage `json:"rating"`
	}
	badBody := httperr.New(http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response().Writer, c.Request().Body, maxEntryBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return domain.Change{}, badBody
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return domain.Change{}, badBody
	}
	var change domain.Change
	if body.Status != nil {
		var raw string // stays empty for null, which is not a status
		if err := json.Unmarshal(body.Status, &raw); err != nil {
			return domain.Change{}, mapError(contract.FieldError{Field: "status"})
		}
		status, err := domain.ParseStatus(raw)
		if err != nil {
			return domain.Change{}, mapError(err)
		}
		change.Status = &status
	}
	var err error
	if change.Progress, err = optionalInt(body.Progress, "progress"); err != nil {
		return domain.Change{}, err
	}
	if change.Rating, err = optionalInt(body.Rating, "rating"); err != nil {
		return domain.Change{}, err
	}
	return change, nil
}

func optionalInt(raw json.RawMessage, field string) (domain.OptionalInt, error) {
	if raw == nil {
		return domain.OptionalInt{}, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return domain.OptionalInt{Set: true}, nil
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return domain.OptionalInt{}, mapError(contract.FieldError{Field: field})
	}
	return domain.OptionalInt{Set: true, Value: &v}, nil
}

type entryBody struct {
	Entry *entryJSON `json:"entry"`
}

// entryJSON always carries every key; an absent value is null.
type entryJSON struct {
	Status        string     `json:"status"`
	Progress      *int       `json:"progress"`
	ProgressTotal *int       `json:"progressTotal"`
	ProgressUnit  *string    `json:"progressUnit"`
	Rating        *int       `json:"rating"`
	ReviewRating  *int       `json:"reviewRating"`
	ReviewID      *string    `json:"reviewId"`
	StartedAt     *time.Time `json:"startedAt"`
	CompletedAt   *time.Time `json:"completedAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type libraryItemJSON struct {
	MediaObject mediaJSON  `json:"mediaObject"`
	Entry       *entryJSON `json:"entry"`
}

type statusCountsJSON struct {
	Planned    int64 `json:"planned"`
	InProgress int64 `json:"inProgress"`
	Completed  int64 `json:"completed"`
	Dropped    int64 `json:"dropped"`
}

type libraryJSON struct {
	Items        []libraryItemJSON `json:"items"`
	Total        int64             `json:"total"`
	StatusCounts statusCountsJSON  `json:"statusCounts"`
}

func toEntryJSON(e ports.Entry) *entryJSON {
	out := &entryJSON{
		Status: string(e.State.Status), Progress: e.State.Progress, ProgressTotal: e.ProgressTotal, Rating: e.State.Rating,
		StartedAt: e.State.StartedAt, CompletedAt: e.State.CompletedAt, UpdatedAt: e.State.UpdatedAt,
	}
	if unit := string(domain.UnitFor(e.Media.Type)); unit != "" {
		out.ProgressUnit = &unit
	}
	if e.Review != nil {
		id := e.Review.ReviewID.String()
		out.ReviewRating, out.ReviewID = &e.Review.Rating, &id
	}
	return out
}
