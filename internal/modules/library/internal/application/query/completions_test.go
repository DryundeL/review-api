package query_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/application/query"
)

type fakeReader struct {
	ports.Reader
	typeCode      string
	limit, offset int
	calls         int
}

func (f *fakeReader) List(_ context.Context, _ uuid.UUID, typeCode string, limit, offset int) ([]ports.Item, int64, error) {
	f.calls++
	f.typeCode, f.limit, f.offset = typeCode, limit, offset
	return nil, 0, nil
}

func (f *fakeReader) Status(context.Context, uuid.UUID, catalogcontract.Key) (*time.Time, error) {
	f.calls++
	return nil, nil
}

func TestListNormalizesPage(t *testing.T) {
	cases := []struct{ limit, wantLimit int }{{0, 20}, {5, 5}, {50, 50}, {51, 50}}
	for _, tc := range cases {
		r := &fakeReader{}
		if _, _, err := query.NewListHandler(r).Handle(context.Background(), uuid.New(), "game", tc.limit, 3); err != nil {
			t.Fatal(err)
		}
		if r.limit != tc.wantLimit || r.offset != 3 || r.typeCode != "game" {
			t.Fatalf("limit %d: reader got %+v", tc.limit, r)
		}
	}
}

func TestListRejectsBadInput(t *testing.T) {
	cases := []struct {
		name     string
		user     uuid.UUID
		typeCode string
		offset   int
		field    string
	}{
		{"no user", uuid.Nil, "", 0, "id"},
		{"unknown type", uuid.New(), "podcast", 0, "type"},
		{"negative offset", uuid.New(), "", -1, "offset"},
		{"offset too far", uuid.New(), "", 10_001, "offset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeReader{}
			_, _, err := query.NewListHandler(r).Handle(context.Background(), tc.user, tc.typeCode, 20, tc.offset)
			var field contract.FieldError
			if !errors.As(err, &field) || field.Field != tc.field || r.calls != 0 {
				t.Fatalf("got %v, calls %d", err, r.calls)
			}
		})
	}
}

func TestStatusValidatesKey(t *testing.T) {
	r := &fakeReader{}
	if _, err := query.NewStatusHandler(r).Handle(context.Background(), uuid.New(), catalogcontract.Key{Type: "x", ID: uuid.New()}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err := query.NewStatusHandler(r).Handle(context.Background(), uuid.New(), catalogcontract.Key{Type: "game", ID: uuid.New()}); err != nil || r.calls != 1 {
		t.Fatalf("got %v, calls %d", err, r.calls)
	}
}
