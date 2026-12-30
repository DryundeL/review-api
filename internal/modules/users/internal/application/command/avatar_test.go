package command

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	mediacontract "review-api/internal/modules/media/contract"
	"review-api/internal/modules/users/contract"
)

// avatarWorld is the user row, the image store, the billing and the transaction of one user.
type avatarWorld struct {
	current  uuid.UUID
	images   map[uuid.UUID]mediacontract.ImageRef
	paid     bool
	attached []uuid.UUID
	released []uuid.UUID
}

func (w *avatarWorld) LockAvatar(context.Context, uuid.UUID) (uuid.UUID, error) {
	return w.current, nil
}

func (w *avatarWorld) SetAvatar(_ context.Context, _, imageID uuid.UUID) error {
	w.current = imageID
	return nil
}

func (w *avatarWorld) AttachImages(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]mediacontract.ImageRef, error) {
	ref, ok := w.images[ids[0]]
	if !ok {
		return nil, mediacontract.ErrNotFound
	}
	w.attached = append(w.attached, ids...)
	return []mediacontract.ImageRef{ref}, nil
}

func (w *avatarWorld) ReleaseImages(_ context.Context, _ uuid.UUID, ids []uuid.UUID) error {
	w.released = append(w.released, ids...)
	return nil
}

func (w *avatarWorld) IsUltimate(context.Context, uuid.UUID) (bool, error) { return w.paid, nil }

func (w *avatarWorld) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	before := *w
	err := fn(ctx)
	if err != nil {
		*w = before
	}
	return err
}

func newAvatarWorld(paid bool) (*avatarWorld, *AvatarHandler) {
	w := &avatarWorld{paid: paid, images: map[uuid.UUID]mediacontract.ImageRef{}}
	h := NewAvatarHandler(w, w)
	h.SetSources(w, w)
	return w, h
}

func (w *avatarWorld) image(width, height, size int) uuid.UUID {
	id := uuid.New()
	w.images[id] = mediacontract.ImageRef{ID: id, Width: width, Height: height, SizeBytes: size}
	return id
}

func TestSetAvatar(t *testing.T) {
	t.Parallel()
	ctx, user := context.Background(), uuid.New()

	w, h := newAvatarWorld(false)
	if err := h.Set(ctx, user, w.image(512, 512, 1000)); !errors.Is(err, contract.ErrUltimateRequired) {
		t.Fatalf("without a subscription: %v", err)
	}
	if w.current != uuid.Nil || len(w.attached) != 0 {
		t.Fatalf("a refused avatar was used: %+v", w)
	}

	w, h = newAvatarWorld(true)
	first, second := w.image(512, 512, 102400), w.image(1, 1, 100)
	if err := h.Set(ctx, user, first); err != nil || w.current != first {
		t.Fatalf("the largest allowed avatar: %v, current %v", err, w.current)
	}
	for name, tc := range map[string]struct {
		id     uuid.UUID
		reason string
	}{
		"too wide":    {w.image(513, 513, 100), "invalid"},
		"not square":  {w.image(512, 511, 100), "invalid"},
		"too heavy":   {w.image(512, 512, 102401), "invalid"},
		"someone's":   {uuid.New(), "not_found"},
		"no image id": {uuid.Nil, "invalid"},
	} {
		var field contract.FieldError
		if err := h.Set(ctx, user, tc.id); !errors.As(err, &field) || field.Field != "imageId" || field.Reason != tc.reason {
			t.Errorf("%s: %v, want reason %s", name, err, tc.reason)
		}
		if w.current != first || !slices.Equal(w.attached, []uuid.UUID{first}) || len(w.released) != 0 {
			t.Fatalf("%s: the old avatar was touched: %+v", name, w)
		}
	}

	if err := h.Set(ctx, user, first); err != nil || len(w.released) != 0 {
		t.Fatalf("the same avatar again: %v, released %v", err, w.released)
	}
	if err := h.Set(ctx, user, second); err != nil || w.current != second || !slices.Equal(w.released, []uuid.UUID{first}) {
		t.Fatalf("replace: %v, current %v, released %v", err, w.current, w.released)
	}
}

func TestRemoveAvatar(t *testing.T) {
	t.Parallel()
	w, h := newAvatarWorld(false)
	avatar := w.image(512, 512, 1000)
	w.current = avatar
	for range 2 {
		if err := h.Remove(context.Background(), uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	if w.current != uuid.Nil || !slices.Equal(w.released, []uuid.UUID{avatar}) {
		t.Fatalf("current %v, released %v", w.current, w.released)
	}
}
