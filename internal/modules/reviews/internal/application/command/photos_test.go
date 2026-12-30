package command

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	mediacontract "review-api/internal/modules/media/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
)

// photoWorld is one review with its images; a failed transaction restores both.
type photoWorld struct {
	editorFakeRepo
	exists   bool
	owned    []uuid.UUID
	attached []uuid.UUID
	released []uuid.UUID
	deleted  bool
}

func (w *photoWorld) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	before := *w
	err := fn(ctx)
	if err != nil {
		*w = before
	}
	return err
}

func (w *photoWorld) AttachImages(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]mediacontract.ImageRef, error) {
	refs := make([]mediacontract.ImageRef, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(w.owned, id) {
			return nil, mediacontract.ErrNotFound
		}
		refs = append(refs, mediacontract.ImageRef{ID: id, URL: "/storage/images/" + id.String() + ".webp", Width: 640, Height: 480})
	}
	w.attached = append(w.attached, ids...)
	return refs, nil
}

func (w *photoWorld) ReleaseImages(_ context.Context, _ uuid.UUID, ids []uuid.UUID) error {
	w.released = append(w.released, ids...)
	return nil
}

func (w *photoWorld) Create(_ context.Context, item domain.Review) (bool, error) {
	if w.exists {
		return false, nil
	}
	w.review = item
	return true, nil
}

func (w *photoWorld) Delete(context.Context, uuid.UUID) error {
	w.deleted = true
	return nil
}

func (w *photoWorld) image() uuid.UUID {
	id := uuid.New()
	w.owned = append(w.owned, id)
	return id
}

func withPhotos(ids ...uuid.UUID) domain.Draft {
	body := "<p>text</p>"
	for _, id := range ids {
		body += `<img src="/storage/images/` + id.String() + `.webp" width="640" height="480">`
	}
	return domain.Draft{Rating: ptr(8), Body: body, PhotosShown: true}
}

func bodyReason(t *testing.T, err error, reason string) {
	t.Helper()
	var field contract.FieldError
	if !errors.As(err, &field) || field.Field != "body" || field.Reason != reason {
		t.Fatalf("want body/%s, got %v", reason, err)
	}
}

func TestReviewPhotos(t *testing.T) {
	ctx, author := context.Background(), uuid.New()
	media := catalogcontract.Key{Type: "movie", ID: uuid.New()}
	w, ultimate := &photoWorld{}, &fakeUltimate{}
	create := NewCreateReviewHandler(w, editorFakeReader{}, w, ultimate, w)
	saveCmd := NewSaveDraftHandler(w, editorFakeReader{}, w, ultimate, w)
	publishCmd := NewPublishReviewHandler(w, editorFakeReader{}, w, &reportFakePublisher{}, w)
	save := func(draft domain.Draft) error {
		w.released = nil
		_, err := saveCmd.Handle(ctx, w.review.ID, author, w.review.Revision, draft)
		return err
	}
	publish := func() {
		t.Helper()
		w.released = nil
		if _, err := publishCmd.Handle(ctx, w.review.ID, author, w.review.Revision); err != nil {
			t.Fatal(err)
		}
	}
	released := func(want ...uuid.UUID) {
		t.Helper()
		if !slices.Equal(w.released, want) {
			t.Fatalf("released %v, want %v", w.released, want)
		}
	}
	a, b, c := w.image(), w.image(), w.image()

	_, _, err := create.Handle(ctx, author, media, withPhotos(a))
	bodyReason(t, err, domain.ReasonUltimateRequired)
	ultimate.active = true
	w.exists = true
	if _, created, err := create.Handle(ctx, author, media, withPhotos(a)); err != nil || created || len(w.attached) != 0 {
		t.Fatalf("create over an existing review: created=%v err=%v attached=%v", created, err, w.attached)
	}
	w.exists = false
	if _, created, err := create.Handle(ctx, author, media, withPhotos(a)); err != nil || !created || !slices.Equal(w.attached, []uuid.UUID{a}) {
		t.Fatalf("create: created=%v err=%v attached=%v", created, err, w.attached)
	}

	// Rejected texts change nothing.
	before := w.review
	bodyReason(t, save(withPhotos(a, uuid.New())), domain.ReasonPhotoNotFound)
	many := make([]uuid.UUID, 11)
	for i := range many {
		many[i] = w.image()
	}
	bodyReason(t, save(withPhotos(many...)), domain.ReasonTooManyPhotos)
	bodyReason(t, save(domain.Draft{Body: "<p>" + withPhotos(b).Body + "</p>"}), domain.ReasonInvalid)
	if w.review.Body != before.Body || w.review.Revision != before.Revision || !slices.Equal(w.attached, []uuid.UUID{a}) || len(w.released) != 0 {
		t.Fatalf("a rejected text left traces: %+v", w)
	}

	publish()
	released()
	if err := save(withPhotos(b)); err != nil {
		t.Fatal(err)
	}
	released() // a is still in the public text
	if err := save(withPhotos(c)); err != nil {
		t.Fatal(err)
	}
	released(b)

	// Without a subscription the photos of the draft and of the public text can be kept, moved and removed.
	ultimate.active = false
	if err := save(withPhotos(c, a)); err != nil {
		t.Fatal(err)
	}
	if err := save(withPhotos(a, c)); err != nil {
		t.Fatal(err)
	}
	bodyReason(t, save(withPhotos(a, c, b)), domain.ReasonUltimateRequired)
	if err := save(withPhotos(c)); err != nil {
		t.Fatal(err)
	}
	released()
	publish()
	released(a)
	if w.review.PublicBody != withPhotos(c).Body {
		t.Fatalf("public text: %q", w.review.PublicBody)
	}
	// An app opened before photos existed drops them all from the text without the author's wish.
	outdated, stored := withPhotos(), w.review
	outdated.PhotosShown = false
	if err := save(outdated); !errors.Is(err, contract.ErrOutdatedClient) || w.review.Body != stored.Body || w.review.Revision != stored.Revision || len(w.released) != 0 {
		t.Fatalf("an outdated app removed the photos: %v, %q", err, w.review.Body)
	}
	// Removed from the draft only, then the whole review goes.
	if err := save(withPhotos()); err != nil {
		t.Fatal(err)
	}
	released()

	remove := NewDeleteReviewHandler(w, w, w)
	if err := remove.Handle(ctx, w.review.ID, uuid.New()); !errors.Is(err, contract.ErrForbidden) || w.deleted || len(w.released) != 0 {
		t.Fatalf("foreign delete: %v", err)
	}
	if err := remove.Handle(ctx, w.review.ID, author); err != nil || !w.deleted {
		t.Fatalf("delete: %v", err)
	}
	released(c)
}
