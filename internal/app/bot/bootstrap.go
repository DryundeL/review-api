package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/auth"
	"review-api/internal/modules/billing"
	"review-api/internal/modules/users"
	"review-api/internal/modules/users/contract"
	"review-api/internal/platform/config"
	"review-api/internal/platform/database"
	"review-api/internal/platform/observability"
	redisx "review-api/internal/platform/redis"
)

const serviceName = "review-api-bot"

type userGateway interface {
	EnsureUser(context.Context, contract.TelegramProfile) error
	UserID(context.Context, int64) (uuid.UUID, error)
	AllowNotifications(context.Context, int64) (bool, error)
	SetAllowNotifications(context.Context, int64, bool) error
}

type App struct {
	db              *pgxpool.Pool
	redis           *redis.Client
	users           userGateway
	logins          loginGateway
	billing         billingGateway
	client          *Client
	log             *slog.Logger
	miniAppURL      string
	miniAppName     string
	supportUsername string
}

func Bootstrap(ctx context.Context) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if !validToken(cfg.App.TelegramBotToken) {
		return nil, fmt.Errorf("TELEGRAM_BOT_TOKEN format is invalid")
	}
	miniAppURL, err := parseMiniAppURL(cfg.App.MiniAppURL)
	if err != nil {
		return nil, err
	}
	miniAppName, err := parseMiniAppName(cfg.App.MiniAppName)
	if err != nil {
		return nil, err
	}
	pool, err := database.Connect(ctx, cfg.Database.DSN())
	if err != nil {
		return nil, err
	}
	rdb, err := redisx.Connect(ctx, cfg.Redis)
	if err != nil {
		pool.Close()
		return nil, err
	}
	authMod := auth.New(auth.Dependencies{
		BotToken:    cfg.App.TelegramBotToken,
		MaxAge:      cfg.App.AuthMaxAge,
		Redis:       rdb,
		JWTSecret:   cfg.App.JWTSecret,
		BotUsername: cfg.App.TelegramBotUsername,
	})
	client := NewClient(cfg.App.TelegramBotToken)
	return &App{
		db:              pool,
		redis:           rdb,
		users:           users.New(users.Dependencies{Pool: pool}),
		logins:          authMod,
		billing:         billing.New(billing.Dependencies{Pool: pool, Stars: client}),
		client:          client,
		log:             observability.Logger(),
		miniAppURL:      miniAppURL,
		miniAppName:     miniAppName,
		supportUsername: cfg.App.SupportUsername,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	defer a.db.Close()
	if a.redis != nil {
		defer a.redis.Close()
	}
	a.log.Info("bot started", "service", serviceName)
	if err := a.client.SetMyCommands(ctx, []botCommand{
		{Command: "start", Description: "Старт / Start"},
		{Command: "mute", Description: "Выключить уведомления / Mute"},
		{Command: "unmute", Description: "Включить уведомления / Unmute"},
		{Command: "paysupport", Description: "Помощь с оплатой / Payment support"},
		{Command: "terms", Description: "Условия Ultimate / Ultimate terms"},
	}); err != nil {
		a.log.Warn("bot commands not set", "error", err)
	}
	if err := a.client.SetChatMenuButton(ctx, 0, a.miniAppName, a.miniAppURL); err != nil {
		a.log.Warn("default menu button not set", "error", err)
	}

	var offset int64
	for {
		if ctx.Err() != nil {
			a.log.Info("bot shutting down")
			return nil
		}
		started := time.Now()
		updates, err := a.client.GetUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				a.log.Info("bot shutting down")
				return nil
			}
			delay := retryDelay(err)
			a.log.Error("getUpdates failed", "error", err, "retry_after", delay.String())
			if !sleep(ctx, delay) {
				a.log.Info("bot shutting down")
				return nil
			}
			continue
		}
		if len(updates) == 0 && time.Since(started) < time.Second {
			if !sleep(ctx, time.Second) {
				a.log.Info("bot shutting down")
				return nil
			}
			continue
		}
		for _, update := range updates {
			if err := a.handle(ctx, update); err != nil {
				a.log.Error("handle update failed", "update_id", update.UpdateID, "error", err)
				if !sleep(ctx, retryDelay(err)) {
					a.log.Info("bot shutting down")
					return nil
				}
				break
			}
			offset = update.UpdateID + 1
		}
	}
}

func (a *App) handle(ctx context.Context, update Update) error {
	if update.PreCheckoutQuery != nil {
		return a.handlePreCheckout(ctx, update.PreCheckoutQuery)
	}
	if update.CallbackQuery != nil {
		return a.handleLoginCallback(ctx, update.CallbackQuery)
	}
	// Payment messages have no text and must not be read as commands.
	if message := update.Message; message != nil {
		if message.SuccessfulPayment != nil {
			return a.handleSuccessfulPayment(ctx, message)
		}
		if message.RefundedPayment != nil {
			return a.handleRefundedPayment(ctx, message.RefundedPayment)
		}
	}
	if id, ok := loginStartID(update); ok {
		return a.handleLoginStart(ctx, update, id)
	}
	profile, chatID, ok := messageProfile(update)
	if !ok || chatID == 0 {
		return nil
	}
	switch classifyMessage(update.Message.Text, profile.LanguageCode) {
	case actionStart:
		return a.openPrivateChat(ctx, profile, chatID)
	case actionMute:
		return a.setNotificationsMuted(ctx, profile, chatID, true)
	case actionUnmute:
		return a.setNotificationsMuted(ctx, profile, chatID, false)
	case actionPaySupport:
		return a.send(ctx, chatID, paySupportMessage(isRussian(profile.LanguageCode), a.supportUsername), nil)
	case actionTerms:
		return a.send(ctx, chatID, termsMessage(isRussian(profile.LanguageCode), a.supportUsername), nil)
	default:
		return nil
	}
}

// openPrivateChat creates the profile and attaches Mini App menu + command keyboard.
// Login deep-links skip plain /start, so they must call this themselves.
func (a *App) openPrivateChat(ctx context.Context, profile contract.TelegramProfile, chatID int64) error {
	if err := a.users.EnsureUser(ctx, profile); err != nil {
		if errors.Is(err, contract.ErrInvalidProfile) {
			a.log.Warn("skip invalid start profile", "telegram_id", profile.TelegramID)
			return nil
		}
		return err
	}
	a.log.Info("user ensured from start", "telegram_id", profile.TelegramID)
	if chatID == 0 || a.miniAppURL == "" {
		return nil
	}
	allow, err := a.users.AllowNotifications(ctx, profile.TelegramID)
	if err != nil && !errors.Is(err, contract.ErrNotFound) {
		return err
	}
	muted := err == nil && !allow
	view := startMessage(profile, a.miniAppName, muted)
	if err := a.client.SetChatMenuButton(ctx, chatID, view.MenuButton, a.miniAppURL); err != nil {
		var api *APIError
		if errors.As(err, &api) && !api.Temporary() {
			a.log.Warn("menu button not set", "telegram_id", profile.TelegramID, "error", err)
		} else {
			return err
		}
	}
	return a.send(ctx, chatID, view.Text, view.Markup)
}

func (a *App) setNotificationsMuted(ctx context.Context, profile contract.TelegramProfile, chatID int64, muted bool) error {
	if err := a.users.EnsureUser(ctx, profile); err != nil {
		if errors.Is(err, contract.ErrInvalidProfile) {
			return nil
		}
		return err
	}
	if err := a.users.SetAllowNotifications(ctx, profile.TelegramID, !muted); err != nil {
		return err
	}
	ru := isRussian(profile.LanguageCode)
	return a.send(ctx, chatID, muteReply(ru, muted), commandsKeyboard(ru, muted))
}

func retryDelay(err error) time.Duration {
	var api *APIError
	if errors.As(err, &api) {
		if api.RetryAfter > 0 {
			return api.RetryAfter
		}
		if api.Code == 401 {
			return 30 * time.Second
		}
	}
	return 2 * time.Second
}

func sleep(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
