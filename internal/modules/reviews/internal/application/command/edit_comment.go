package command

import (
	"context"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/platform/transaction"
)

// EditCommentHandler lets the author change the text of a comment on a published review.
type EditCommentHandler struct {
	writer ports.CommentWriter
	reader ports.CommentReader
	tx     transaction.Manager
}

func NewEditCommentHandler(writer ports.CommentWriter, reader ports.CommentReader, tx transaction.Manager) *EditCommentHandler {
	return &EditCommentHandler{writer: writer, reader: reader, tx: tx}
}

func (h *EditCommentHandler) Handle(ctx context.Context, reviewID, commentID, editorID uuid.UUID, body string) (ports.Comment, error) {
	var result ports.Comment
	err := h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		item, err := h.writer.LockCommentForEdit(ctx, reviewID, commentID)
		if err != nil {
			return err
		}
		changed, err := item.Edit(editorID, body, time.Now())
		if err != nil {
			return err
		}
		if changed {
			if err := h.writer.UpdateCommentBody(ctx, item); err != nil {
				return err
			}
		}
		result, err = h.reader.GetComment(ctx, reviewID, commentID)
		return err
	})
	return result, err
}
