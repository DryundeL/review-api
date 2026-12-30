package command

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/media/contract"
	"review-api/internal/modules/media/internal/application/ports"
)

func TestRemoveImage(t *testing.T) {
	t.Parallel()
	image := ports.ImageRecord{ID: uuid.New(), StorageKey: "images/a.webp"}
	repo, files := &gcRepo{items: []ports.ImageRecord{image}}, &gcFiles{}
	h := NewRemoveImageHandler(repo, files, inlineTx{})
	if err := h.Handle(context.Background(), image.ID); err != nil {
		t.Fatal(err)
	}
	if len(files.deleted) != 1 || files.deleted[0] != image.StorageKey {
		t.Fatalf("deleted files = %v", files.deleted)
	}
	if err := h.Handle(context.Background(), uuid.New()); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("unknown image: %v", err)
	}
	// The transaction must not commit a removal whose file is still there.
	files.failKey = image.StorageKey
	if err := h.Handle(context.Background(), image.ID); err == nil || errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("a failed file delete must fail the removal: %v", err)
	}
}
