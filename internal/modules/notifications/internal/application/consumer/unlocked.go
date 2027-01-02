package consumer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/internal/application/command"
	"review-api/internal/modules/notifications/internal/domain"
)

type UnlockedHandler struct {
	create *command.CreateNotificationHandler
}

func NewUnlockedHandler(create *command.CreateNotificationHandler) *UnlockedHandler {
	return &UnlockedHandler{create: create}
}

func (h *UnlockedHandler) Handle(ctx context.Context, _ string, payload []byte) error {
	var body struct {
		UserID        string `json:"userId"`
		AchievementID string `json:"achievementId"`
		Title         string `json:"title"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("unlock granted payload: %w", err)
	}
	userID, err := uuid.Parse(body.UserID)
	if err != nil {
		return nil
	}
	achievementID, err := uuid.Parse(body.AchievementID)
	if err != nil {
		return nil
	}
	return h.create.Handle(ctx, command.CreateInput{
		RecipientID:   userID,
		TypeName:      domain.TypeAchievement,
		AchievementID: &achievementID,
		Subject:       body.Title,
	})
}
