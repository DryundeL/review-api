package command

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	mediacontract "review-api/internal/modules/media/contract"
	"review-api/internal/modules/users/contract"
	"review-api/internal/modules/users/internal/application/ports"
	"review-api/internal/platform/transaction"
)

const (
	maxAvatarSide  = 512
	maxAvatarBytes = 100 * 1024
)

// ImageStore owns uploaded files (media).
type ImageStore interface {
	AttachImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) ([]mediacontract.ImageRef, error)
	ReleaseImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error
}

// UltimateLookup tells whether a user has a paid subscription (billing).
type UltimateLookup interface {
	IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error)
}

// AvatarHandler sets and removes the custom avatar.
type AvatarHandler struct {
	repo     ports.AvatarRepository
	tx       transaction.Manager
	images   ImageStore
	ultimate UltimateLookup
}

func NewAvatarHandler(repo ports.AvatarRepository, tx transaction.Manager) *AvatarHandler {
	return &AvatarHandler{repo: repo, tx: tx}
}

// SetSources wires the modules that are created after users.
func (h *AvatarHandler) SetSources(images ImageStore, ultimate UltimateLookup) {
	h.images, h.ultimate = images, ultimate
}

// Set makes an uploaded image the avatar. Only a subscriber may do it.
func (h *AvatarHandler) Set(ctx context.Context, userID, imageID uuid.UUID) error {
	if h == nil || h.images == nil || h.ultimate == nil {
		return contract.ErrInvalid
	}
	active, err := h.ultimate.IsUltimate(ctx, userID)
	if err != nil {
		return fmt.Errorf("set avatar: %w", err)
	}
	if !active {
		return contract.ErrUltimateRequired
	}
	if imageID == uuid.Nil {
		return contract.FieldError{Field: "imageId", Reason: "invalid"}
	}
	return h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		previous, err := h.repo.LockAvatar(ctx, userID)
		if err != nil {
			return err
		}
		refs, err := h.images.AttachImages(ctx, userID, []uuid.UUID{imageID})
		if errors.Is(err, mediacontract.ErrNotFound) {
			return contract.FieldError{Field: "imageId", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("set avatar: %w", err)
		}
		if ref := refs[0]; ref.Width != ref.Height || ref.Width > maxAvatarSide || ref.SizeBytes > maxAvatarBytes {
			return contract.FieldError{Field: "imageId", Reason: "invalid"}
		}
		return h.replace(ctx, userID, previous, imageID)
	})
}

// Remove brings the Telegram photo back. It needs no subscription: the avatar outlives it.
func (h *AvatarHandler) Remove(ctx context.Context, userID uuid.UUID) error {
	if h == nil || h.images == nil {
		return contract.ErrInvalid
	}
	return h.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		previous, err := h.repo.LockAvatar(ctx, userID)
		if err != nil {
			return err
		}
		return h.replace(ctx, userID, previous, uuid.Nil)
	})
}

func (h *AvatarHandler) replace(ctx context.Context, userID, previous, next uuid.UUID) error {
	if previous == next {
		return nil
	}
	if err := h.repo.SetAvatar(ctx, userID, next); err != nil {
		return err
	}
	if previous == uuid.Nil {
		return nil
	}
	return h.images.ReleaseImages(ctx, userID, []uuid.UUID{previous})
}
