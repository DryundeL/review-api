package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/internal/application/command"
	"review-api/internal/modules/notifications/internal/domain"
)

type FollowedHandler struct {
	create *command.CreateNotificationHandler
}

func NewFollowedHandler(create *command.CreateNotificationHandler) *FollowedHandler {
	return &FollowedHandler{create: create}
}

func (h *FollowedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	var body struct {
		FollowerID string `json:"followerId"`
		FolloweeID string `json:"followeeId"`
		// Set when the owner of a private profile approved a request.
		Approved       string `json:"approved"`
		NotificationID string `json:"notificationId"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("followed payload: %w", err)
	}
	followerID, err := uuid.Parse(body.FollowerID)
	if err != nil {
		return nil
	}
	followeeID, err := uuid.Parse(body.FolloweeID)
	if err != nil {
		return nil
	}
	if body.Approved == "true" {
		// The owner has just pressed the button; the news is for the requester.
		id, err := uuid.Parse(body.NotificationID)
		if err != nil || id == uuid.Nil {
			return nil
		}
		return h.create.Handle(ctx, command.CreateInput{
			NotificationID: id,
			RecipientID:    followerID,
			ActorID:        followeeID,
			TypeName:       domain.TypeFollowApproved,
		})
	}
	return h.create.Handle(ctx, command.CreateInput{
		RecipientID: followeeID,
		ActorID:     followerID,
		TypeName:    domain.TypeFollow,
	})
}
