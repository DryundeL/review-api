package domain_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/library/contract"
	"review-api/internal/modules/library/internal/domain"
)

func TestNewCompletion(t *testing.T) {
	user, work := uuid.New(), uuid.New()
	cases := []struct {
		name  string
		user  uuid.UUID
		media catalogcontract.Key
		field string
	}{
		{"valid", user, catalogcontract.Key{Type: "game", ID: work}, ""},
		{"no user", uuid.Nil, catalogcontract.Key{Type: "game", ID: work}, "userId"},
		{"unknown type", user, catalogcontract.Key{Type: "podcast", ID: work}, "mediaObjectType"},
		{"no work id", user, catalogcontract.Key{Type: "game"}, "mediaObjectId"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.NewCompletion(tc.user, tc.media)
			if tc.field == "" {
				if err != nil || got.UserID != tc.user || got.Media != tc.media {
					t.Fatalf("got %+v, %v", got, err)
				}
				return
			}
			var field contract.FieldError
			if !errors.As(err, &field) || field.Field != tc.field || !errors.Is(err, contract.ErrInvalid) {
				t.Fatalf("want field %q, got %v", tc.field, err)
			}
		})
	}
}
