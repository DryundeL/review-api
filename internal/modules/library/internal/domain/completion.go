package domain

import (
	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
)

// Completion records that a user has read, watched or played a work.
type Completion struct {
	UserID uuid.UUID
	Media  catalogcontract.Key
}

func NewCompletion(userID uuid.UUID, media catalogcontract.Key) (Completion, error) {
	if userID == uuid.Nil {
		return Completion{}, contract.FieldError{Field: "userId"}
	}
	if !catalogcontract.IsType(media.Type) {
		return Completion{}, contract.FieldError{Field: "mediaObjectType"}
	}
	if media.ID == uuid.Nil {
		return Completion{}, contract.FieldError{Field: "mediaObjectId"}
	}
	return Completion{UserID: userID, Media: media}, nil
}
