package command

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/notifications/internal/application/ports"
	"review-api/internal/modules/notifications/internal/domain"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/i18n"
)

type AllowChecker interface {
	AllowNotificationsByUserID(ctx context.Context, userID uuid.UUID) (bool, error)
}

type UserLookup interface {
	UserRef(ctx context.Context, userID uuid.UUID) (userscontract.UserRef, error)
	LocaleByUserID(ctx context.Context, userID uuid.UUID) (i18n.Locale, error)
}

type BotSender interface {
	SendMessage(ctx context.Context, chatID int64, text string, markup any) error
}

type CreateNotificationHandler struct {
	prefs ports.PrefRepository
	inbox ports.InboxRepository
	users UserLookup
	allow AllowChecker
	bot   BotSender
	log   *slog.Logger
	now   func() time.Time
}

func NewCreateNotificationHandler(
	prefs ports.PrefRepository,
	inbox ports.InboxRepository,
	users UserLookup,
	allow AllowChecker,
	bot BotSender,
	log *slog.Logger,
) *CreateNotificationHandler {
	if log == nil {
		log = slog.Default()
	}
	return &CreateNotificationHandler{
		prefs: prefs, inbox: inbox, users: users, allow: allow, bot: bot, log: log, now: time.Now,
	}
}

type CreateInput struct {
	CommentID       *uuid.UUID
	ParentCommentID *uuid.UUID
	// NotificationID is stable across event retries; zero generates a new ID.
	NotificationID uuid.UUID
	RecipientID    uuid.UUID
	ActorID        uuid.UUID
	TypeName       string
	ReviewID       *uuid.UUID
	ReviewTitle    string
}

// Handle creates an inbox row when the type is enabled; optionally mirrors to Telegram.
// Type disabled → no-op. allow_notifications=false → inbox only, no bot.
func (h *CreateNotificationHandler) Handle(ctx context.Context, in CreateInput) error {
	if in.RecipientID == uuid.Nil || in.ActorID == uuid.Nil || in.TypeName == "" {
		return nil
	}
	if in.RecipientID == in.ActorID {
		return nil
	}
	enabled, err := h.prefs.TypeEnabled(ctx, in.RecipientID, in.TypeName)
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	if !enabled {
		return nil
	}
	meta, err := h.prefs.TypeMeta(ctx, in.TypeName)
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	actor, err := h.users.UserRef(ctx, in.ActorID)
	if err != nil {
		return fmt.Errorf("create notification: actor: %w", err)
	}
	body := domain.RenderBody(meta.Text, actor.DisplayName(), in.ReviewTitle)
	id := in.NotificationID
	if id == uuid.Nil {
		id = uuid.New()
	}
	item := ports.Notification{
		ID:              id,
		CommentID:       in.CommentID,
		ParentCommentID: in.ParentCommentID,
		UserID:          in.RecipientID,
		TypeName:        meta.Name,
		Title:           meta.Title,
		Body:            body,
		ActorID:         &in.ActorID,
		ReviewID:        in.ReviewID,
		CreatedAt:       h.now().UTC(),
	}
	inserted, err := h.inbox.Insert(ctx, item)
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}

	if !inserted {
		return nil
	}
	allowed, err := h.allow.AllowNotificationsByUserID(ctx, in.RecipientID)
	if err != nil {
		h.log.WarnContext(ctx, "notification allow check failed", "error", err, "user_id", in.RecipientID)
		return nil
	}
	if !allowed || h.bot == nil {
		return nil
	}
	recipient, err := h.users.UserRef(ctx, in.RecipientID)
	if err != nil {
		h.log.WarnContext(ctx, "notification recipient lookup failed", "error", err)
		return nil
	}
	text := pushText(item, meta, h.recipientLocale(ctx, in.RecipientID))
	if err := h.bot.SendMessage(ctx, recipient.TelegramID, text, nil); err != nil {
		// Bot failure must not retry outbox / duplicate inbox rows.
		h.log.WarnContext(ctx, "notification bot send failed", "error", err, "telegram_id", recipient.TelegramID)
	}
	return nil
}

// recipientLocale is the language from the recipient's app settings; lookup errors fall back to the default.
func (h *CreateNotificationHandler) recipientLocale(ctx context.Context, userID uuid.UUID) i18n.Locale {
	locale, err := h.users.LocaleByUserID(ctx, userID)
	if err != nil {
		return i18n.Default
	}
	return locale
}

func pushText(item ports.Notification, meta ports.TypeMeta, locale i18n.Locale) string {
	if locale != i18n.EN {
		return item.Title + "\n" + item.Body
	}
	title := i18n.Pick(locale, item.Title, meta.TitleEn)
	return title + "\n" + domain.LocalizeBody(item.Body, meta.Text, meta.TextEn)
}
