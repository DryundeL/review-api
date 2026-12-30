package battleshttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/command"
	"review-api/internal/modules/battles/internal/application/query"
)

// UserResolver maps the Telegram identity to the internal user id.
type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

// ReportLimiter counts report attempts per user. A false result means the limit is reached.
type ReportLimiter interface {
	Allow(ctx context.Context, userID uuid.UUID) (bool, error)
}

type Deps struct {
	Create        *command.CreateHandler
	Vote          *command.VoteHandler
	Delete        *command.DeleteHandler
	Reports       *command.ReportHandler
	Moderation    *command.ModerationHandler
	Battles       *query.BattleHandler
	ReportQueue   *query.ReportQueueHandler
	Users         UserResolver
	ReportLimiter ReportLimiter
}

type Handler struct {
	d Deps
}

func NewHandler(d Deps) *Handler {
	return &Handler{d: d}
}

func (h *Handler) Create(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	var body createBody
	if err := bind(c, &body); err != nil {
		return err
	}
	options, err := body.options()
	if err != nil {
		return mapError(err)
	}
	id, err := h.d.Create.Handle(c.Request().Context(), userID, body.Question, options, body.DurationDays)
	if err != nil {
		return mapError(err)
	}
	return h.respond(c, http.StatusCreated, id, userID)
}

func (h *Handler) Get(c echo.Context) error {
	userID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	id, err := pathID(c)
	if err != nil {
		return err
	}
	return h.respond(c, http.StatusOK, id, userID)
}

func (h *Handler) Vote(c echo.Context) error {
	userID, id, err := h.userAndID(c)
	if err != nil {
		return err
	}
	var body voteBody
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.d.Vote.Handle(c.Request().Context(), id, userID, body.OptionID); err != nil {
		return mapError(err)
	}
	return h.respond(c, http.StatusOK, id, userID)
}

func (h *Handler) Delete(c echo.Context) error {
	userID, id, err := h.userAndID(c)
	if err != nil {
		return err
	}
	if err := h.d.Delete.Handle(c.Request().Context(), id, userID); err != nil {
		return mapError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Handler) List(c echo.Context) error { return h.list(c, uuid.Nil) }

// ListProfile runs after profileAccess, which already returned 404 for a closed or missing profile.
func (h *Handler) ListProfile(c echo.Context) error {
	authorID, err := pathID(c)
	if err != nil {
		return err
	}
	return h.list(c, authorID)
}

func (h *Handler) list(c echo.Context, authorID uuid.UUID) error {
	userID, err := h.optionalUser(c)
	if err != nil {
		return err
	}
	limit, err := parseLimit(c)
	if err != nil {
		return err
	}
	page, err := h.d.Battles.List(c.Request().Context(), authorID, userID, c.QueryParam("cursor"), limit)
	if err != nil {
		return mapError(err)
	}
	viewerDependent(c)
	return c.JSON(http.StatusOK, pageResponse(page))
}

func (h *Handler) Report(c echo.Context) error {
	userID, id, err := h.userAndID(c)
	if err != nil {
		return err
	}
	var body reportBody
	if err := bind(c, &body); err != nil {
		return err
	}
	if err := h.allowReport(c, userID); err != nil {
		return err
	}
	rep, err := h.d.Reports.Handle(c.Request().Context(), id, userID, body.ReasonCode)
	if err != nil {
		return mapError(err)
	}
	noStore(c)
	return c.JSON(http.StatusCreated, reportResponse(rep))
}

func (h *Handler) ReportQueue(c echo.Context) error {
	limit, err := parseLimit(c)
	if err != nil {
		return err
	}
	page, err := h.d.ReportQueue.Handle(c.Request().Context(), c.QueryParam("cursor"), limit)
	if err != nil {
		return mapError(err)
	}
	noStore(c)
	return c.JSON(http.StatusOK, reportPageResponse(page))
}

func (h *Handler) ResolveReport(c echo.Context) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	rep, err := h.d.Moderation.Resolve(c.Request().Context(), id)
	if err != nil {
		return mapError(err)
	}
	noStore(c)
	return c.JSON(http.StatusOK, reportResponse(rep))
}

func (h *Handler) Hide(c echo.Context) error { return h.setHidden(c, true) }

func (h *Handler) Unhide(c echo.Context) error { return h.setHidden(c, false) }

func (h *Handler) setHidden(c echo.Context, hidden bool) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	if err := h.d.Moderation.SetHidden(c.Request().Context(), id, hidden); err != nil {
		return mapError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

// respond returns the battle as the viewer sees it after the command, if any.
func (h *Handler) respond(c echo.Context, status int, id, viewerID uuid.UUID) error {
	v, err := h.d.Battles.Get(c.Request().Context(), id, viewerID)
	if err != nil {
		return mapError(err)
	}
	viewerDependent(c)
	return c.JSON(status, battleResponse(v))
}

func (h *Handler) requireUser(c echo.Context) (uuid.UUID, error) {
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil || h.d.Users == nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	userID, err := h.d.Users.UserID(c.Request().Context(), id.TelegramID)
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	return userID, nil
}

// optionalUser is uuid.Nil for guests. A present but unknown identity is 401, as in lists.
func (h *Handler) optionalUser(c echo.Context) (uuid.UUID, error) {
	if _, err := authcontract.IdentityFromContext(c.Request().Context()); err != nil {
		return uuid.Nil, nil
	}
	return h.requireUser(c)
}

func (h *Handler) userAndID(c echo.Context) (userID, id uuid.UUID, err error) {
	if userID, err = h.requireUser(c); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	id, err = pathID(c)
	return userID, id, err
}

// allowReport fails open on limiter errors: the global per-IP limit still applies.
func (h *Handler) allowReport(c echo.Context, userID uuid.UUID) error {
	if h.d.ReportLimiter == nil {
		return nil
	}
	ok, err := h.d.ReportLimiter.Allow(c.Request().Context(), userID)
	if err != nil {
		slog.WarnContext(c.Request().Context(), "battles report limiter unavailable", "error", err)
		return nil
	}
	if !ok {
		return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many reports")
	}
	return nil
}

// pathID parses the path UUID; a malformed one is the same 404 as a missing object.
func pathID(c echo.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, notFound()
	}
	return id, nil
}

func bind(c echo.Context, dst any) error {
	if err := c.Bind(dst); err != nil {
		// Keep the 413 from the body limit instead of masking it as 400.
		if he, ok := errors.AsType[*echo.HTTPError](err); ok && he.Code == http.StatusRequestEntityTooLarge {
			return httperr.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body is too large")
		}
		return httperr.New(http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
	}
	return nil
}

// parseLimit leaves range checks to the query handlers; non-numbers are a field error too.
func parseLimit(c echo.Context) (int, error) {
	raw := c.QueryParam("limit")
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, mapError(contract.Field("limit", contract.ReasonInvalid))
	}
	return n, nil
}

func noStore(c echo.Context) {
	c.Response().Header().Set("Cache-Control", "no-store")
}

// viewerDependent keeps a voter's results out of caches shared with guests.
func viewerDependent(c echo.Context) {
	c.Response().Header().Add("Vary", echo.HeaderAuthorization)
	if c.Request().Header.Get(echo.HeaderAuthorization) != "" {
		noStore(c)
	}
}

func notFound() error {
	return httperr.New(http.StatusNotFound, "NOT_FOUND", "not found")
}

func mapError(err error) error {
	if field, ok := errors.AsType[contract.FieldError](err); ok {
		details := map[string]any{"field": field.Field, "reason": field.Reason}
		if field.Index >= 0 {
			details["index"] = field.Index
		}
		return &httperr.Error{
			Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: "invalid input", Details: details,
		}
	}
	switch {
	case errors.Is(err, contract.ErrNotFound):
		return notFound()
	case errors.Is(err, contract.ErrAlreadyReported):
		return httperr.New(http.StatusConflict, "ALREADY_REPORTED", "already reported")
	case errors.Is(err, contract.ErrEnded):
		return httperr.New(http.StatusConflict, "BATTLE_ENDED", "the battle has ended")
	case errors.Is(err, contract.ErrConflict):
		return httperr.New(http.StatusConflict, "CONFLICT", "not allowed in the current state")
	case errors.Is(err, contract.ErrForbidden):
		return httperr.New(http.StatusForbidden, "FORBIDDEN", "forbidden")
	case errors.Is(err, contract.ErrQuotaExceeded):
		return httperr.New(http.StatusTooManyRequests, "QUOTA_EXCEEDED", "daily limit of battles reached")
	case errors.Is(err, contract.ErrInvalid):
		return httperr.New(http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid input")
	default:
		return err
	}
}
