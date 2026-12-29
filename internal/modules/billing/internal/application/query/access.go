package query

import (
	"context"

	"github.com/google/uuid"

	"review-api/internal/modules/billing/internal/application/ports"
)

type AccessHandler struct {
	payments ports.Payments
}

func NewAccessHandler(payments ports.Payments) *AccessHandler {
	return &AccessHandler{payments: payments}
}

func (h *AccessHandler) Handle(ctx context.Context, userID uuid.UUID) (ports.Access, error) {
	return h.payments.Access(ctx, userID)
}
