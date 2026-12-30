package command

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/domain"
)

// editorFakeRepo keeps one review in memory; publish copies the working version like the SQL does.
type editorFakeRepo struct {
	reportFakeRepo
	public    domain.Review
	publishes int
}

func (r *editorFakeRepo) GetForCounterUpdate(ctx context.Context, id uuid.UUID) (domain.Review, error) {
	return r.GetForUpdate(ctx, id)
}

func (r *editorFakeRepo) GetForUpdate(context.Context, uuid.UUID) (domain.Review, error) {
	return r.review, nil
}

func (r *editorFakeRepo) SaveDraft(_ context.Context, item domain.Review) error {
	r.review = item
	return nil
}

func (r *editorFakeRepo) Publish(_ context.Context, item domain.Review) error {
	r.review, r.public = item, item
	r.publishes++
	return nil
}

type editorFakeReader struct{ ports.ReviewReader }

func (editorFakeReader) Editor(context.Context, uuid.UUID, uuid.UUID) (ports.EditorReview, error) {
	return ports.EditorReview{}, nil
}

func (r *editorFakeRepo) Create(_ context.Context, item domain.Review) (bool, error) {
	r.review = item
	return true, nil
}

func (editorFakeReader) EditorByMedia(context.Context, uuid.UUID, catalogcontract.Key) (ports.EditorReview, error) {
	return ports.EditorReview{}, nil
}

type fakeUltimate struct {
	active bool
	err    error
}

func (f *fakeUltimate) IsUltimate(context.Context, uuid.UUID) (bool, error) { return f.active, f.err }

func ptr(v int16) *int16 { return &v }

func TestEditorLifecycle(t *testing.T) {
	ctx := context.Background()
	author := uuid.New()
	media := catalogcontract.Key{Type: "anime_series", ID: uuid.New()}
	item, err := domain.NewReview(author, media, domain.Draft{}, domain.MaxBodyLen)
	if err != nil {
		t.Fatal(err)
	}
	repo := &editorFakeRepo{}
	repo.review = item
	pub := &reportFakePublisher{}
	save := NewSaveDraftHandler(repo, editorFakeReader{}, reportFakeTx{}, nil, nil)
	publish := NewPublishReviewHandler(repo, editorFakeReader{}, reportFakeTx{}, pub, nil)

	if _, err := save.Handle(ctx, item.ID, uuid.New(), 1, domain.Draft{}); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("foreign review must be 404: %v", err)
	}
	if _, err := publish.Handle(ctx, item.ID, uuid.New(), 1); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("foreign publish must be 404: %v", err)
	}
	if _, err := publish.Handle(ctx, item.ID, author, 1); err == nil {
		t.Fatal("empty draft published")
	}

	draft := domain.Draft{Rating: ptr(8), Body: "<p>текст</p>"}
	if _, err := save.Handle(ctx, item.ID, author, 1, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := save.Handle(ctx, item.ID, author, 1, domain.Draft{}); !errors.Is(err, contract.ErrRevisionConflict) {
		t.Fatalf("stale revision must conflict: %v", err)
	}
	if repo.review.Body != "<p>текст</p>" || repo.review.Revision != 2 {
		t.Fatalf("stale save overwrote: %+v", repo.review)
	}
	if _, err := publish.Handle(ctx, item.ID, author, 1); !errors.Is(err, contract.ErrRevisionConflict) {
		t.Fatalf("old revision published: %v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := publish.Handle(ctx, item.ID, author, 2); err != nil {
			t.Fatal(err)
		}
	}
	if repo.publishes != 1 || len(pub.events) != 1 || pub.events[0] != contract.EventPublished {
		t.Fatalf("repeat publish must be a no-op: publishes=%d events=%v", repo.publishes, pub.events)
	}
	if p := pub.payloads[0]; p["mediaType"] != "anime_series" || p["mediaObjectId"] != media.ID.String() {
		t.Fatalf("published payload=%v", p)
	}

	if _, err := save.Handle(ctx, item.ID, author, 2, domain.Draft{Rating: ptr(3), Body: "<p>правка</p>"}); err != nil {
		t.Fatal(err)
	}
	if repo.public.Body != "<p>текст</p>" || *repo.public.Rating != 8 {
		t.Fatalf("autosave changed the public version: %+v", repo.public)
	}
	if _, err := publish.Handle(ctx, item.ID, author, 3); err != nil {
		t.Fatal(err)
	}
	if repo.public.Body != "<p>правка</p>" || len(pub.events) != 1 {
		t.Fatalf("update must replace content without new events: %+v %v", repo.public, pub.events)
	}
}

func TestUltimateBodyLimit(t *testing.T) {
	ctx := context.Background()
	author := uuid.New()
	media := catalogcontract.Key{Type: "movie", ID: uuid.New()}
	long := func(n int) domain.Draft { return domain.Draft{Rating: ptr(8), Body: strings.Repeat("я", n)} }
	tooLong := func(err error) {
		t.Helper()
		var field contract.FieldError
		if !errors.As(err, &field) || field.Field != "body" || field.Reason != domain.ReasonTooLong {
			t.Fatalf("want body/too_long, got %v", err)
		}
	}
	repo := &editorFakeRepo{}
	ultimate := &fakeUltimate{}
	create := NewCreateReviewHandler(repo, editorFakeReader{}, reportFakeTx{}, ultimate, nil)
	save := NewSaveDraftHandler(repo, editorFakeReader{}, reportFakeTx{}, ultimate, nil)
	publish := NewPublishReviewHandler(repo, editorFakeReader{}, reportFakeTx{}, &reportFakePublisher{}, nil)

	_, _, err := create.Handle(ctx, author, media, long(20001))
	tooLong(err)
	// the worker builds the module without billing
	_, _, err = NewCreateReviewHandler(repo, editorFakeReader{}, reportFakeTx{}, nil, nil).Handle(ctx, author, media, long(20001))
	tooLong(err)
	if repo.review.ID != uuid.Nil {
		t.Fatal("rejected draft was stored")
	}

	ultimate.active = true
	if _, _, err := create.Handle(ctx, author, media, long(20001)); err != nil {
		t.Fatal(err)
	}
	id := repo.review.ID
	if _, err := save.Handle(ctx, id, author, 1, long(50000)); err != nil {
		t.Fatal(err)
	}
	_, err = save.Handle(ctx, id, author, 2, long(50001))
	tooLong(err)
	if _, err := save.Handle(ctx, id, author, 2, long(30000)); err != nil {
		t.Fatal(err)
	}

	ultimate.active = false
	if _, err := publish.Handle(ctx, id, author, 3); err != nil {
		t.Fatalf("stored long draft must publish after expiry: %v", err)
	}
	_, err = save.Handle(ctx, id, author, 3, long(30000))
	tooLong(err)

	lookupErr := errors.New("billing is down")
	ultimate.err = lookupErr
	before := repo.review
	if _, err := save.Handle(ctx, id, author, 3, domain.Draft{}); !errors.Is(err, lookupErr) {
		t.Fatalf("want lookup error, got %v", err)
	}
	if repo.review.Revision != before.Revision || repo.review.Body != before.Body {
		t.Fatalf("saved despite lookup error: %+v", repo.review.Revision)
	}
	repo.review = domain.Review{}
	if _, _, err := create.Handle(ctx, author, media, domain.Draft{}); !errors.Is(err, lookupErr) || repo.review.ID != uuid.Nil {
		t.Fatalf("create despite lookup error: %v", err)
	}
}
