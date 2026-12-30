package command

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/contract"
	"review-api/internal/modules/billing/internal/application/ports"
	"review-api/internal/modules/billing/internal/domain"
	"review-api/internal/platform/i18n"
)

const (
	invoiceTitle         = "review-hub ultimate"
	invoiceDescriptionRU = "Своя аватарка, фото в обзорах, большие битвы и тир-листы, добавление произведений по ссылке, особое оформление профиля, значок и обзоры до 50 000 символов. Продлевается каждые 30 дней, пока вы не отмените."
	invoiceDescriptionEN = "Your own avatar, photos in reviews, bigger battles and tier lists, adding titles by a link, exclusive profile cosmetics, a badge and reviews up to 50,000 characters. Renews every 30 days until cancelled."

	// linkTimeout leaves time to answer 503 within the write timeout of the HTTP server.
	linkTimeout = 10 * time.Second
)

type CreateStarsInvoiceHandler struct {
	payments ports.Payments
	limiter  ports.LinkLimiter
	stars    ports.StarsGateway
}

func NewCreateStarsInvoiceHandler(payments ports.Payments, limiter ports.LinkLimiter, stars ports.StarsGateway) *CreateStarsInvoiceHandler {
	return &CreateStarsInvoiceHandler{payments: payments, limiter: limiter, stars: stars}
}

// Handle returns a Telegram link that sells one subscription to whoever pays first.
func (h *CreateStarsInvoiceHandler) Handle(ctx context.Context, userID uuid.UUID) (string, error) {
	access, err := h.payments.Access(ctx, userID)
	if err != nil {
		return "", err
	}
	if !domain.CanBuyStars(access.PaidUntil, time.Now()) {
		return "", contract.ErrAlreadyActive
	}
	if err := takeLink(ctx, h.limiter, userID); err != nil {
		return "", err
	}
	linkCtx, cancel := context.WithTimeout(ctx, linkTimeout)
	defer cancel()
	link, err := h.stars.CreateInvoiceLink(linkCtx, contract.StarsInvoice{
		Title:       invoiceTitle,
		Description: i18n.Pick(i18n.FromContext(ctx), invoiceDescriptionRU, invoiceDescriptionEN),
		Payload:     domain.NewPayload(uuid.New()),
		Price:       contract.PriceStars,
		Period:      contract.Period,
	})
	if err == nil && !strings.HasPrefix(link, "https://t.me/") {
		err = errors.New("unexpected invoice link")
	}
	if err != nil {
		slog.ErrorContext(ctx, "stars invoice failed", "user_id", userID, "error", err)
		return "", contract.ErrUnavailable
	}
	return link, nil
}
