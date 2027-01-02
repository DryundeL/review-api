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
	links Links
	log   *slog.Logger
	now   func() time.Time
}

func NewCreateNotificationHandler(
	prefs ports.PrefRepository,
	inbox ports.InboxRepository,
	users UserLookup,
	allow AllowChecker,
	bot BotSender,
	links Links,
	log *slog.Logger,
) *CreateNotificationHandler {
	if log == nil {
		log = slog.Default()
	}
	return &CreateNotificationHandler{
		prefs: prefs, inbox: inbox, users: users, allow: allow, bot: bot, links: links, log: log, now: time.Now,
	}
}

type CreateInput struct {
	// NotificationID is stable across event retries; zero generates a new ID.
	NotificationID uuid.UUID
	RecipientID    uuid.UUID
	// ActorID is the person behind the event; only TypeAchievement has none.
	ActorID  uuid.UUID
	TypeName string
	// Subject is the title of the review, top or achievement, or the question of the battle.
	Subject string
	// Comment is the full comment text; only its excerpt is stored.
	Comment string
	// Votes is the total of a battle; other types count people instead.
	Votes int

	ReviewID        *uuid.UUID
	CommentID       *uuid.UUID
	ParentCommentID *uuid.UUID
	ResultID        *uuid.UUID
	BattleID        *uuid.UUID
	// AchievementID only tells repeats apart; it is not stored in the card.
	AchievementID *uuid.UUID
}

// grouping is the policy of how events of each type share a card.
func (in CreateInput) grouping() ports.Grouping {
	g := ports.Grouping{ActorID: in.ActorID}
	switch {
	case in.TypeName == domain.TypeLike && in.ReviewID != nil:
		g.Key, g.OncePerActor, g.CountActors = "like:"+in.ReviewID.String(), true, true
	case in.TypeName == domain.TypeListLike && in.ResultID != nil:
		g.Key, g.OncePerActor, g.CountActors = "list_like:"+in.ResultID.String(), true, true
	case in.TypeName == domain.TypeFollow:
		g.Key, g.OncePerActor, g.CountActors = "follow", true, true
	case in.TypeName == domain.TypeBattleVote && in.BattleID != nil:
		g.Key, g.OncePerActor = "battle_vote:"+in.BattleID.String(), true
	case in.TypeName == domain.TypeFollowRequest:
		g.Key = "follow_request:" + in.ActorID.String()
	case in.TypeName == domain.TypeAchievement && in.AchievementID != nil:
		// The card collects different achievements, but each of them counts once per user.
		g.Key, g.OnceKey = "achievement", "achievement:"+in.AchievementID.String()
		g.ActorID, g.OncePerActor, g.CountActors = in.RecipientID, true, true
	}
	return g
}

// Handle saves the event to the inbox when its type is enabled and mirrors a new card to Telegram.
// Type disabled → no-op. An event that joins an unread card is silent.
// allow_notifications=false → inbox only, no bot.
func (h *CreateNotificationHandler) Handle(ctx context.Context, in CreateInput) error {
	if in.RecipientID == uuid.Nil || in.TypeName == "" {
		return nil
	}
	if in.TypeName == domain.TypeAchievement {
		if in.AchievementID == nil {
			return nil
		}
	} else if in.ActorID == uuid.Nil {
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

	id := in.NotificationID
	if id == uuid.Nil {
		id = uuid.New()
	}
	item := ports.Notification{
		ID:              id,
		UserID:          in.RecipientID,
		TypeName:        in.TypeName,
		ActorID:         &in.ActorID,
		Subject:         in.Subject,
		Excerpt:         domain.Excerpt(in.Comment),
		Total:           1,
		ReviewID:        in.ReviewID,
		CommentID:       in.CommentID,
		ParentCommentID: in.ParentCommentID,
		ResultID:        in.ResultID,
		BattleID:        in.BattleID,
		CreatedAt:       h.now().UTC(),
	}
	actorName := ""
	switch in.TypeName {
	case domain.TypeBattleVote:
		// Nobody can see who voted in a battle, its author included.
		item.ActorID = nil
		item.Total = max(in.Votes, 1)
	case domain.TypeAchievement:
		item.ActorID = nil
	default:
		actor, err := h.users.UserRef(ctx, in.ActorID)
		if err != nil {
			return fmt.Errorf("create notification: actor: %w", err)
		}
		actorName = actor.DisplayName()
	}
	created, err := h.inbox.Save(ctx, item, in.grouping())
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	if !created {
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
	locale := h.recipientLocale(ctx, in.RecipientID)
	// The comment text stays in the app: a push carries only the sentence.
	text := domain.Body(locale, domain.Facts{Type: item.TypeName, Actor: actorName, Subject: item.Subject, Count: item.Total})
	if err := h.bot.SendMessage(ctx, recipient.TelegramID, text, h.links.markup(locale, item)); err != nil {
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
