package command

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/internal/application/ports"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/i18n"
)

type createFake struct {
	locale      i18n.Locale
	botText     string
	likeEnabled bool
	inserted    bool
	botCalls    int
	allow       bool
}

func (f *createFake) EnsureDefaults(context.Context, uuid.UUID) error { return nil }
func (f *createFake) List(context.Context, uuid.UUID) ([]ports.PrefItem, error) {
	return nil, nil
}
func (f *createFake) Patch(context.Context, uuid.UUID, *bool, *bool, *bool, *bool, *bool) error {
	return nil
}
func (f *createFake) TypeEnabled(_ context.Context, _ uuid.UUID, name string) (bool, error) {
	if name == "like" {
		return f.likeEnabled, nil
	}
	return true, nil
}
func (f *createFake) TypeMeta(_ context.Context, name string) (ports.TypeMeta, error) {
	return ports.TypeMeta{Name: name, Title: "Лайк", Text: "Новый лайк", TitleEn: "Like", TextEn: "New like"}, nil
}
func (f *createFake) Insert(context.Context, ports.Notification) (bool, error) {
	f.inserted = true
	return true, nil
}
func (f *createFake) ListInbox(_ context.Context, _ uuid.UUID, _, _ int) ([]ports.Notification, error) {
	return nil, nil
}
func (f *createFake) UnreadCount(context.Context, uuid.UUID) (int64, error) { return 0, nil }
func (f *createFake) MarkRead(context.Context, uuid.UUID, uuid.UUID) error  { return nil }
func (f *createFake) MarkAllRead(context.Context, uuid.UUID) error          { return nil }

func (f *createFake) UserRef(_ context.Context, id uuid.UUID) (userscontract.UserRef, error) {
	return userscontract.UserRef{ID: id, TelegramID: 99, Username: "ann", FirstName: "Ann"}, nil
}
func (f *createFake) AllowNotificationsByUserID(context.Context, uuid.UUID) (bool, error) {
	return f.allow, nil
}
func (f *createFake) LocaleByUserID(context.Context, uuid.UUID) (i18n.Locale, error) {
	if f.locale == "" {
		return i18n.Default, nil
	}
	return f.locale, nil
}
func (f *createFake) SendMessage(_ context.Context, _ int64, text string, _ any) error {
	f.botText = text
	f.botCalls++
	return nil
}

func TestCreateSkipsDisabledType(t *testing.T) {
	t.Parallel()
	f := &createFake{likeEnabled: false}
	h := NewCreateNotificationHandler(f, f, f, f, f, slog.Default())
	err := h.Handle(context.Background(), CreateInput{
		RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: "like",
	})
	if err != nil || f.inserted || f.botCalls != 0 {
		t.Fatalf("inserted=%v bot=%d err=%v", f.inserted, f.botCalls, err)
	}
}

func TestCreateWritesInboxAndBot(t *testing.T) {
	t.Parallel()
	f := &createFake{likeEnabled: true, allow: true}
	h := NewCreateNotificationHandler(f, f, f, f, f, slog.Default())
	err := h.Handle(context.Background(), CreateInput{
		RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: "like", ReviewTitle: "X",
	})
	if err != nil || !f.inserted || f.botCalls != 1 {
		t.Fatalf("inserted=%v bot=%d err=%v", f.inserted, f.botCalls, err)
	}
}

func TestCreateDisallowSkipsBot(t *testing.T) {
	t.Parallel()
	f := &createFake{likeEnabled: true, allow: false}
	h := NewCreateNotificationHandler(f, f, f, f, f, slog.Default())
	_ = h.Handle(context.Background(), CreateInput{
		RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: "like",
	})
	if !f.inserted || f.botCalls != 0 {
		t.Fatalf("inserted=%v bot=%d", f.inserted, f.botCalls)
	}
}

func TestCreatePushUsesRecipientLocale(t *testing.T) {
	t.Parallel()
	for locale, want := range map[i18n.Locale]string{
		i18n.EN: "Like\nNew like: @ann · “X”",
		i18n.RU: "Лайк\nНовый лайк: @ann · «X»",
	} {
		f := &createFake{likeEnabled: true, allow: true, locale: locale}
		h := NewCreateNotificationHandler(f, f, f, f, f, slog.Default())
		err := h.Handle(context.Background(), CreateInput{
			RecipientID: uuid.New(), ActorID: uuid.New(), TypeName: "like", ReviewTitle: "X",
		})
		if err != nil || f.botText != want {
			t.Fatalf("%s: text=%q err=%v", locale, f.botText, err)
		}
	}
}
