package command

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/users/contract"
	"review-api/internal/modules/users/internal/domain"
)

type settingsFakeRepo struct {
	fakeRepo
	stored domain.Settings
	calls  int
}

func (f *settingsFakeRepo) GetSettings(_ context.Context, userID uuid.UUID) (domain.Settings, error) {
	if f.stored.UserID == uuid.Nil {
		return domain.Settings{}, contract.ErrNotFound
	}
	f.stored.UserID = userID
	return f.stored, nil
}

func (f *settingsFakeRepo) UpdateSettings(_ context.Context, userID uuid.UUID, patch domain.SettingsPatch) (domain.Settings, error) {
	f.calls++
	f.stored.UserID = userID
	if patch.Language != nil {
		f.stored.Language = *patch.Language
	}
	if patch.AllowNotifications != nil {
		f.stored.AllowNotifications = *patch.AllowNotifications
	}
	if patch.IsProfilePrivate != nil {
		f.stored.IsProfilePrivate = *patch.IsProfilePrivate
	}
	if patch.Theme != nil {
		f.stored.Theme = *patch.Theme
	}
	return f.stored, nil
}

func TestUpdateSettingsHandlerValidatesLanguage(t *testing.T) {
	t.Parallel()
	repo := &settingsFakeRepo{stored: domain.Settings{Language: "en"}}
	h := NewUpdateSettingsHandler(repo)
	bad := "!"
	_, err := h.Handle(context.Background(), uuid.New(), UpdateSettingsInput{Language: &bad})
	var field contract.FieldError
	if !errors.As(err, &field) || field.Field != "language" {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateSettingsHandlerPatchesAllow(t *testing.T) {
	t.Parallel()
	repo := &settingsFakeRepo{stored: domain.Settings{Language: "ru", AllowNotifications: true}}
	h := NewUpdateSettingsHandler(repo)
	allow := false
	id := uuid.New()
	got, err := h.Handle(context.Background(), id, UpdateSettingsInput{AllowNotifications: &allow})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got.AllowNotifications || got.Language != "ru" {
		t.Fatalf("got = %+v", got)
	}
}

func TestUpdateSettingsPrivacy(t *testing.T) {
	id := uuid.New()
	repo := &settingsFakeRepo{stored: domain.Settings{UserID: id, Language: "ru", AllowNotifications: true}}
	h := NewUpdateSettingsHandler(repo)
	for _, private := range []bool{true, false} {
		got, err := h.Handle(context.Background(), id, UpdateSettingsInput{IsProfilePrivate: &private})
		if err != nil || got.IsProfilePrivate != private || got.Language != "ru" || !got.AllowNotifications {
			t.Fatalf("settings=%+v err=%v", got, err)
		}
	}
}

func TestUpdateSettingsTheme(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	repo := &settingsFakeRepo{stored: domain.Settings{UserID: id, Language: "ru", Theme: domain.ThemeSystem, AllowNotifications: true}}
	h := NewUpdateSettingsHandler(repo)
	for _, theme := range []string{domain.ThemeLight, domain.ThemeDark, domain.ThemeSystem} {
		got, err := h.Handle(context.Background(), id, UpdateSettingsInput{Theme: &theme})
		if err != nil || got.Theme != theme || got.Language != "ru" || !got.AllowNotifications {
			t.Fatalf("theme=%q settings=%+v err=%v", theme, got, err)
		}
	}
}

func TestUpdateSettingsRejectsUnknownTheme(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"", "Dark", " light", "auto", "dark\x00"} {
		repo := &settingsFakeRepo{stored: domain.Settings{UserID: uuid.New(), Theme: domain.ThemeSystem}}
		h := NewUpdateSettingsHandler(repo)
		_, err := h.Handle(context.Background(), uuid.New(), UpdateSettingsInput{Theme: &theme})
		var field contract.FieldError
		if !errors.As(err, &field) || field.Field != "theme" {
			t.Fatalf("theme=%q err=%v", theme, err)
		}
		if repo.calls != 0 || repo.stored.Theme != domain.ThemeSystem {
			t.Fatalf("theme=%q reached repository: %+v", theme, repo.stored)
		}
	}
}
