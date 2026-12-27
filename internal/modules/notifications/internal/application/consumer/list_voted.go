package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	listscontract "review-api/internal/modules/lists/contract"
	"review-api/internal/modules/notifications/internal/application/command"
	"review-api/internal/modules/notifications/internal/domain"
)

type ResultLookup interface {
	PublicResultRef(ctx context.Context, id uuid.UUID) (listscontract.ResultRef, error)
}

type ListVotedHandler struct {
	create  *command.CreateNotificationHandler
	results ResultLookup
}

func NewListVotedHandler(create *command.CreateNotificationHandler, results ResultLookup) *ListVotedHandler {
	return &ListVotedHandler{create: create, results: results}
}

func (h *ListVotedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	var body struct {
		ResultID string `json:"resultId"`
		UserID   string `json:"userId"`
		IsLike   string `json:"isLike"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("list voted payload: %w", err)
	}
	if body.IsLike != "true" {
		return nil
	}
	resultID, err := uuid.Parse(body.ResultID)
	if err != nil {
		return nil
	}
	actorID, err := uuid.Parse(body.UserID)
	if err != nil {
		return nil
	}
	ref, err := h.results.PublicResultRef(ctx, resultID)
	if errors.Is(err, listscontract.ErrNotFound) {
		return nil // unpublished, deleted or hidden since the vote
	}
	if err != nil {
		return fmt.Errorf("voted list result: %w", err)
	}
	return h.create.Handle(ctx, command.CreateInput{
		RecipientID: ref.AuthorID,
		ActorID:     actorID,
		TypeName:    domain.TypeListLike,
		ResultID:    &ref.ID,
		Subject:     ref.Title,
	})
}
