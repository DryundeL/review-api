package command

import (
	"context"
	"errors"
	"testing"

	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/domain"
)

type fakeWriter struct{ called bool }

func (f *fakeWriter) Update(context.Context, string, *string, *string, *int, *bool) (domain.ReviewType, error) {
	f.called = true
	return domain.ReviewType{}, errors.New("not used")
}

func TestUpdateTypeRequiresAField(t *testing.T) {
	t.Parallel()
	repo := &fakeWriter{}
	_, err := NewUpdateTypeHandler(repo).Handle(context.Background(), "manga", nil, nil, nil, nil)
	var field contract.FieldError
	if !errors.As(err, &field) || field.Field != "body" {
		t.Fatal(err)
	}
	if repo.called {
		t.Fatal("writer was called")
	}
}
