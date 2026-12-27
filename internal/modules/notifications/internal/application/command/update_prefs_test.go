package command

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/contract"
	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
)

type fakePrefs struct {
	enabled map[string]bool
	ensured bool
}

func newFakePrefs() *fakePrefs {
	f := &fakePrefs{enabled: map[string]bool{}}
	for _, name := range domain.Types {
		f.enabled[name] = true
	}
	return f
}

func (f *fakePrefs) EnsureDefaults(context.Context, uuid.UUID) error {
	f.ensured = true
	return nil
}

func (f *fakePrefs) List(context.Context, uuid.UUID) ([]ports.PrefItem, error) { return nil, nil }

func (f *fakePrefs) Patch(_ context.Context, _ uuid.UUID, enabled map[string]bool) error {
	maps.Copy(f.enabled, enabled)
	return nil
}

func (f *fakePrefs) TypeEnabled(_ context.Context, _ uuid.UUID, name string) (bool, error) {
	return f.enabled[name], nil
}

func TestUpdatePrefsRejectsInvalidNames(t *testing.T) {
	t.Parallel()
	for name, items := range map[string][]ports.PrefPatch{
		"unknown":   {{Name: "unknown"}},
		"empty":     {{Name: ""}},
		"duplicate": {{Name: "like"}, {Name: "like", Enabled: true}},
	} {
		repo := newFakePrefs()
		_, err := NewUpdatePrefsHandler(repo).Handle(context.Background(), uuid.New(), items)
		var field contract.FieldError
		if !errors.As(err, &field) || field.Field != "name" || repo.ensured {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestUpdatePrefsChangesOnlyTheGivenType(t *testing.T) {
	t.Parallel()
	for _, name := range domain.Types {
		repo := newFakePrefs()
		if _, err := NewUpdatePrefsHandler(repo).Handle(context.Background(), uuid.New(), []ports.PrefPatch{{Name: name}}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for other, enabled := range repo.enabled {
			if enabled != (other != name) {
				t.Fatalf("patched %s, got %v", name, repo.enabled)
			}
		}
	}
}
