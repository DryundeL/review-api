package notifications

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	battlescontract "review-api/internal/modules/battles/contract"
	gamificationcontract "review-api/internal/modules/gamification/contract"
	listscontract "review-api/internal/modules/lists/contract"
	"review-api/internal/modules/notifications/internal/application/command"
	"review-api/internal/modules/notifications/internal/application/consumer"
	"review-api/internal/modules/notifications/internal/application/query"
	notificationshttp "review-api/internal/modules/notifications/internal/delivery/http"
	"review-api/internal/modules/notifications/internal/infrastructure/write"
	reviewscontract "review-api/internal/modules/reviews/contract"
	socialcontract "review-api/internal/modules/social/contract"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/eventbus"
	"review-api/internal/platform/i18n"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
	UserRef(ctx context.Context, userID uuid.UUID) (userscontract.UserRef, error)
	AllowNotificationsByUserID(ctx context.Context, userID uuid.UUID) (bool, error)
	LocaleByUserID(ctx context.Context, userID uuid.UUID) (i18n.Locale, error)
}

type ReviewLookup interface {
	CommentNotificationRef(context.Context, uuid.UUID) (reviewscontract.CommentNotificationRef, error)
	PublishedReviewRef(ctx context.Context, reviewID uuid.UUID) (reviewscontract.ReviewRef, error)
}

// BattleLookup is the battles module.
type BattleLookup interface {
	PublicBattleRef(ctx context.Context, id uuid.UUID) (battlescontract.BattleRef, error)
}

// ResultLookup is the lists module.
type ResultLookup interface {
	PublicResultRef(ctx context.Context, id uuid.UUID) (listscontract.ResultRef, error)
}

type BotSender interface {
	SendMessage(ctx context.Context, chatID int64, text string, markup any) error
}

type Dependencies struct {
	Pool    *pgxpool.Pool
	Auth    echo.MiddlewareFunc
	Users   UserResolver
	Reviews ReviewLookup
	// Battles, Lists, Bot and MiniAppURL are needed only where RegisterConsumers is called.
	Battles BattleLookup
	Lists   ResultLookup
	Bot     BotSender
	// MiniAppURL is the public https address of the Mini App; without it pushes have no button.
	MiniAppURL string
	Log        *slog.Logger
}

type Module struct {
	commentCreated  *consumer.CommentCreatedHandler
	listPrefs       *query.ListPrefsHandler
	updatePrefs     *command.UpdatePrefsHandler
	listInbox       *query.ListInboxHandler
	unread          *query.UnreadCountHandler
	markRead        *command.MarkReadHandler
	markAllRead     *command.MarkAllReadHandler
	voted           *consumer.VotedHandler
	followed        *consumer.FollowedHandler
	battleVoted     *consumer.BattleVotedHandler
	listVoted       *consumer.ListVotedHandler
	followRequested *consumer.FollowRequestedHandler
	unlocked        *consumer.UnlockedHandler
	users           UserResolver
	auth            echo.MiddlewareFunc
}

func New(deps Dependencies) *Module {
	repo := write.NewRepository(deps.Pool)
	create := command.NewCreateNotificationHandler(repo, repo, deps.Users, deps.Users, deps.Bot, command.NewLinks(deps.MiniAppURL), deps.Log)
	m := &Module{
		commentCreated:  consumer.NewCommentCreatedHandler(create, deps.Reviews),
		listPrefs:       query.NewListPrefsHandler(repo),
		updatePrefs:     command.NewUpdatePrefsHandler(repo),
		listInbox:       query.NewListInboxHandler(repo),
		unread:          query.NewUnreadCountHandler(repo),
		markRead:        command.NewMarkReadHandler(repo),
		markAllRead:     command.NewMarkAllReadHandler(repo),
		voted:           consumer.NewVotedHandler(create, deps.Reviews),
		followed:        consumer.NewFollowedHandler(create),
		followRequested: consumer.NewFollowRequestedHandler(create),
		unlocked:        consumer.NewUnlockedHandler(create),
		users:           deps.Users,
		auth:            deps.Auth,
	}
	if deps.Battles != nil {
		m.battleVoted = consumer.NewBattleVotedHandler(create, deps.Battles)
	}
	if deps.Lists != nil {
		m.listVoted = consumer.NewListVotedHandler(create, deps.Lists)
	}
	return m
}

func (m *Module) Name() string { return "notifications" }

func (m *Module) RegisterHTTP(g *echo.Group) {
	notificationshttp.Register(g, notificationshttp.NewHandler(
		m.listPrefs, m.updatePrefs, m.listInbox, m.unread, m.markRead, m.markAllRead, m.users,
	), m.auth)
}

func (m *Module) RegisterConsumers(d *eventbus.Dispatcher) {
	if m == nil || d == nil {
		return
	}
	if m.commentCreated != nil {
		d.Subscribe(reviewscontract.EventCommentCreated, m.commentCreated.Handle)
	}
	if m.voted != nil {
		d.Subscribe(reviewscontract.EventVoted, m.voted.Handle)
	}
	if m.followRequested != nil {
		d.Subscribe(socialcontract.EventFollowRequested, m.followRequested.Handle)
	}
	if m.followed != nil {
		d.Subscribe(socialcontract.EventFollowed, m.followed.Handle)
	}
	if m.battleVoted != nil {
		d.Subscribe(battlescontract.EventVoted, m.battleVoted.Handle)
	}
	if m.listVoted != nil {
		d.Subscribe(listscontract.EventResultVoted, m.listVoted.Handle)
	}
	if m.unlocked != nil {
		d.Subscribe(gamificationcontract.EventUnlockGranted, m.unlocked.Handle)
	}
}
