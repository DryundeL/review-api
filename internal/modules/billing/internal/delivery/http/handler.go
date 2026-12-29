package billinghttp

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"review-api/internal/http/httperr"
	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/command"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/application/query"
)

type HandlerDeps struct {
	Access          *query.AccessHandler
	Invoice         *command.CreateStarsInvoiceHandler
	Users           ports.Users
	SupportUsername string
}

type Handler struct {
	d HandlerDeps
}

func NewHandler(deps HandlerDeps) *Handler {
	return &Handler{d: deps}
}

type statusResponse struct {
	Active     bool           `json:"active"`
	PaidUntil  *string        `json:"paidUntil"`
	PriceStars int            `json:"priceStars"`
	CardPrice  *priceResponse `json:"cardPrice"`
	Provider   *string        `json:"provider"`
	SupportURL string         `json:"supportUrl"`
}

// priceResponse has the amount in minor units: kopecks for RUB.
type priceResponse struct {
	Amount   int    `json:"amount"`
	Currency string `json:"currency"`
}

type linkResponse struct {
	URL string `json:"url"`
}

func (h *Handler) Status(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	access, err := h.d.Access.Handle(c.Request().Context(), userID)
	if err != nil {
		return err
	}
	out := statusResponse{
		Active: access.Active, PriceStars: contract.PriceStars, SupportURL: "https://t.me/" + h.d.SupportUsername,
	}
	if access.PaidUntil != nil {
		out.PaidUntil = new(access.PaidUntil.UTC().Format(time.RFC3339))
		out.Provider = &access.Provider
	}
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) CreateInvoice(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	link, err := h.d.Invoice.Handle(c.Request().Context(), userID)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, linkResponse{URL: link})
}

func (h *Handler) requireUser(c echo.Context) (uuid.UUID, error) {
	id, err := authcontract.IdentityFromContext(c.Request().Context())
	if err != nil {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	userID, err := h.d.Users.UserID(c.Request().Context(), id.TelegramID)
	if errors.Is(err, contract.ErrNotFound) {
		return uuid.Nil, httperr.Unauthorized("unauthorized")
	}
	return userID, err
}

func mapError(err error) error {
	switch {
	case errors.Is(err, contract.ErrAlreadyActive):
		return httperr.New(http.StatusConflict, "ALREADY_ACTIVE", "subscription is already active")
	case errors.Is(err, contract.ErrLimited):
		return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many payment links")
	case errors.Is(err, contract.ErrUnavailable):
		return httperr.New(http.StatusServiceUnavailable, "UNAVAILABLE", "try again later")
	default:
		return err
	}
}
