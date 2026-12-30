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

// isUltimate decides on the text limit and on new photos; a nil lookup means an ordinary author.
func isUltimate(ctx context.Context, ultimate UltimateLookup, authorID uuid.UUID) (bool, error) {
	if ultimate == nil {
		return false, nil
	}
	active, err := ultimate.IsUltimate(ctx, authorID)
	if err != nil {
		return false, fmt.Errorf("ultimate lookup: %w", err)
	}
	return active, nil
}

func bodyLimit(ultimate bool) int {
	if ultimate {
		return domain.MaxUltimateBodyLen
	}
	return domain.MaxBodyLen
}
