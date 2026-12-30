package command

import (
	"context"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/platform/transaction"
)

// DeleteAddedHandler lets the owner remove a title added by a person.
type DeleteAddedHandler struct {
	repo ports.AddedRemover
	tx   transaction.Manager
}

func NewDeleteAddedHandler(repo ports.AddedRemover, tx transaction.Manager) *DeleteAddedHandler {
	return &DeleteAddedHandler{repo: repo, tx: tx}
}

// Handle with force also removes the title from the libraries of people.
func (h *DeleteAddedHandler) Handle(ctx context.Context, key contract.Key, force bool) error {
	return h.tx.WithinTransaction(ctx, func(txCtx context.Context) error {
		return h.repo.DeleteAdded(txCtx, key, force)
	})
}
