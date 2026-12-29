package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"review-api/internal/modules/reviews/internal/domain"
)

// UltimateLookup tells whether a user has a paid subscription.
type UltimateLookup interface {
	IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error)
}

// bodyLimit returns the text limit of an author; a nil lookup means the ordinary one.
func bodyLimit(ctx context.Context, ultimate UltimateLookup, authorID uuid.UUID) (int, error) {
	if ultimate == nil {
		return domain.MaxBodyLen, nil
	}
	active, err := ultimate.IsUltimate(ctx, authorID)
	if err != nil {
		return 0, fmt.Errorf("body limit: %w", err)
	}
	if active {
		return domain.MaxUltimateBodyLen, nil
	}
	return domain.MaxBodyLen, nil
}
