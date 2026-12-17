package consumer_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/consumer"
)

type fakeMarker struct {
	user  uuid.UUID
	media catalogcontract.Key
	calls int
	err   error
}

func (f *fakeMarker) Handle(_ context.Context, user uuid.UUID, media catalogcontract.Key) (time.Time, error) {
	f.calls++
	f.user, f.media = user, media
	return time.Now(), f.err
}

func TestPublishedMarksAuthorCompletion(t *testing.T) {
	m := &fakeMarker{}
	author, work := uuid.New(), uuid.New()
	payload := []byte(`{"id":"` + uuid.NewString() + `","authorId":"` + author.String() + `","mediaObjectId":"` + work.String() + `","mediaType":"anime_series"}`)
	if err := consumer.NewPublishedHandler(m).Handle(context.Background(), "review.published", payload); err != nil {
		t.Fatal(err)
	}
	if m.user != author || m.media != (catalogcontract.Key{Type: "anime_series", ID: work}) {
		t.Fatalf("marker got %+v", m)
	}
}

func TestPublishedSkipsUnusablePayloads(t *testing.T) {
	for _, p := range []string{
		`{"authorId":"bad","mediaObjectId":"` + uuid.NewString() + `","mediaType":"game"}`,
		`{"authorId":"` + uuid.NewString() + `","mediaObjectId":"bad","mediaType":"game"}`,
		`{"authorId":"` + uuid.NewString() + `","mediaObjectId":"` + uuid.NewString() + `","mediaType":"podcast"}`,
	} {
		m := &fakeMarker{}
		if err := consumer.NewPublishedHandler(m).Handle(context.Background(), "review.published", []byte(p)); err != nil || m.calls != 0 {
			t.Fatalf("%s: err %v calls %d", p, err, m.calls)
		}
	}
	if err := consumer.NewPublishedHandler(&fakeMarker{}).Handle(context.Background(), "review.published", []byte(`{`)); err == nil {
		t.Fatal("malformed JSON must fail so the relay retries or parks it")
	}
}

func TestPublishedIgnoresVanishedWorkButRetriesOtherErrors(t *testing.T) {
	payload := []byte(`{"authorId":"` + uuid.NewString() + `","mediaObjectId":"` + uuid.NewString() + `","mediaType":"game"}`)
	if err := consumer.NewPublishedHandler(&fakeMarker{err: contract.ErrNotFound}).Handle(context.Background(), "", payload); err != nil {
		t.Fatalf("not found: %v", err)
	}
	if err := consumer.NewPublishedHandler(&fakeMarker{err: errors.New("db down")}).Handle(context.Background(), "", payload); err == nil {
		t.Fatal("transient error must be returned")
	}
}
