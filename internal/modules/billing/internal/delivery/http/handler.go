package billinghttp

import (
	"errors"
	"log/slog"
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
	Access  *query.AccessHandler
	Invoice *command.CreateStarsInvoiceHandler
	// Checkout and SyncCard are nil when card payments are off.
	Checkout        *command.CheckoutHandler
	SyncCard        *command.SyncCardPaymentHandler
	Refund          *command.RefundHandler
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

// Status answers a guest with the offer alone: the prices and the support.
func (h *Handler) Status(c echo.Context) error {
	out := statusResponse{PriceStars: contract.PriceStars, SupportURL: "https://t.me/" + h.d.SupportUsername}
	if h.d.Checkout != nil {
		out.CardPrice = &priceResponse{Amount: contract.PriceCard, Currency: contract.CurrencyRUB}
	}
	if _, err := authcontract.IdentityFromContext(c.Request().Context()); err != nil {
		return c.JSON(http.StatusOK, out)
	}
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	access, err := h.d.Access.Handle(c.Request().Context(), userID)
	if err != nil {
		return err
	}
	out.Active = access.Active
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

func (h *Handler) CreateCheckout(c echo.Context) error {
	userID, err := h.requireUser(c)
	if err != nil {
		return err
	}
	link, err := h.d.Checkout.Handle(c.Request().Context(), userID)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, linkResponse{URL: link})
}

type yooKassaNotification struct {
	Event  string `json:"event"`
	Object struct {
		ID        string `json:"id"`
		PaymentID string `json:"payment_id"`
	} `json:"object"`
}

// YooKassaWebhook takes only a payment id from the body, because notifications are not signed.
// YooKassa repeats a notification until the answer is 200.
func (h *Handler) YooKassaWebhook(c echo.Context) error {
	var n yooKassaNotification
	if err := bind(c, &n); err != nil {
		return err
	}
	var paymentID string
	switch n.Event {
	case "payment.succeeded":
		paymentID = n.Object.ID
	case "refund.succeeded":
		paymentID = n.Object.PaymentID
	default:
		return c.NoContent(http.StatusOK)
	}
	ctx := c.Request().Context()
	err := h.d.SyncCard.Handle(ctx, paymentID)
	if errors.Is(err, contract.ErrInvalid) {
		return httperr.New(http.StatusBadRequest, "BAD_REQUEST", "invalid payment id")
	}
	if errors.Is(err, contract.ErrPaymentPending) {
		return mapError(contract.ErrUnavailable)
	}
	if err != nil {
		slog.ErrorContext(ctx, "card payment not synced", "payment_id", paymentID, "error", err)
		return mapError(contract.ErrUnavailable)
	}
	return c.NoContent(http.StatusOK)
}

type refundRequest struct {
	Provider  string `json:"provider"`
	PaymentID string `json:"paymentId"`
}

type refundResponse struct {
	Refunded       bool `json:"refunded"`
	RenewalStopped bool `json:"renewalStopped"`
}

func (h *Handler) CreateRefund(c echo.Context) error {
	var in refundRequest
	if err := bind(c, &in); err != nil {
		return err
	}
	result, err := h.d.Refund.Handle(c.Request().Context(), in.Provider, in.PaymentID)
	if err != nil {
		return mapError(err)
	}
	return c.JSON(http.StatusOK, refundResponse{Refunded: result.Refunded, RenewalStopped: result.RenewalStopped})
}

func bind(c echo.Context, in any) error {
	err := c.Bind(in)
	if err == nil {
		return nil
	}
	if he, ok := errors.AsType[*echo.HTTPError](err); ok && he.Code == http.StatusRequestEntityTooLarge {
		return err
	}
	return httperr.New(http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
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
	case errors.Is(err, contract.ErrNotFound):
		return httperr.New(http.StatusNotFound, "NOT_FOUND", "payment not found")
	case errors.Is(err, contract.ErrAlreadyActive):
		return httperr.New(http.StatusConflict, "ALREADY_ACTIVE", "subscription is already active")
	case errors.Is(err, contract.ErrRefundCanceled):
		return httperr.New(http.StatusConflict, "REFUND_CANCELED", "YooKassa canceled the refund, most often because "+
			"the shop has not enough money today; make it in the YooKassa account or repeat in 24 hours")
	case errors.Is(err, contract.ErrLimited):
		return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many payment links")
	case errors.Is(err, contract.ErrUnavailable):
		return httperr.New(http.StatusServiceUnavailable, "UNAVAILABLE", "try again later")
	default:
		return err
	}
}
