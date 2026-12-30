package command

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	mediacontract "review-api/internal/modules/media/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
)

// PhotoStore owns uploaded files (media). Both calls join the caller's transaction.
type PhotoStore interface {
	AttachImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) ([]mediacontract.ImageRef, error)
	ReleaseImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error
}

// attachPhotos marks the photos of a new text as used and returns them for the domain check.
// known are the photos the review already has: only new ones need a subscription.
func attachPhotos(ctx context.Context, store PhotoStore, authorID uuid.UUID, body string, ultimate bool, known []uuid.UUID) (map[uuid.UUID]domain.Photo, error) {
	ids := domain.BodyPhotoIDs(body)
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > domain.MaxPhotos {
		return nil, contract.FieldError{Field: "body", Reason: domain.ReasonTooManyPhotos}
	}
	isNew := func(id uuid.UUID) bool { return !slices.Contains(known, id) }
	if !ultimate && slices.ContainsFunc(ids, isNew) {
		return nil, contract.FieldError{Field: "body", Reason: domain.ReasonUltimateRequired}
	}
	if store == nil {
		return nil, contract.ErrInvalid
	}
	refs, err := store.AttachImages(ctx, authorID, ids)
	if errors.Is(err, mediacontract.ErrNotFound) {
		return nil, contract.FieldError{Field: "body", Reason: domain.ReasonPhotoNotFound}
	}
	if err != nil {
		return nil, fmt.Errorf("attach photos: %w", err)
	}
	photos := make(map[uuid.UUID]domain.Photo, len(refs))
	for _, ref := range refs {
		photos[ref.ID] = domain.Photo{URL: ref.URL, Width: ref.Width, Height: ref.Height}
	}
	return photos, nil
}

// releasePhotos gives back the photos of a replaced text that the review no longer shows.
func releasePhotos(ctx context.Context, store PhotoStore, authorID uuid.UUID, before, kept []uuid.UUID) error {
	gone := slices.DeleteFunc(before, func(id uuid.UUID) bool { return slices.Contains(kept, id) })
	if len(gone) == 0 {
		return nil
	}
	if store == nil {
		return contract.ErrInvalid
	}
	if err := store.ReleaseImages(ctx, authorID, gone); err != nil {
		return fmt.Errorf("release photos: %w", err)
	}
	return nil
}
