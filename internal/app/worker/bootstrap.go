package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"review-api/internal/app/bot"
	"review-api/internal/modules/battles"
	"review-api/internal/modules/gamification"
	"review-api/internal/modules/library"
	"review-api/internal/modules/lists"
	"review-api/internal/modules/media"
	"review-api/internal/modules/notifications"
	"review-api/internal/modules/reviews"
	"review-api/internal/modules/users"
	"review-api/internal/platform/config"
	"review-api/internal/platform/database"
	"review-api/internal/platform/eventbus"
	"review-api/internal/platform/observability"
	"review-api/internal/platform/outbox"
)

const serviceName = "review-api-worker"

// mediaGCInterval: unattached uploads expire after a day, an hourly sweep is enough.
const mediaGCInterval = time.Hour

type App struct {
	DB       *pgxpool.Pool
	Relayer  outbox.Relayer
	Media    *media.Module
	log      *slog.Logger
	interval time.Duration
	batch    int
}

func Bootstrap(ctx context.Context) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	log := observability.Logger()

	pool, err := database.Connect(ctx, cfg.Database.DSN())
	if err != nil {
		return nil, err
	}

	usersMod := users.New(users.Dependencies{Pool: pool})
	reviewsMod := reviews.New(reviews.Dependencies{Pool: pool, Users: usersMod})
	notifMod := notifications.New(notifications.Dependencies{
		Pool:    pool,
		Users:   usersMod,
		Reviews: reviewsMod,
		// Only their public refs are used here, so the HTTP dependencies stay empty.
		Battles:    battles.New(battles.Dependencies{Pool: pool, Users: usersMod}),
		Lists:      lists.New(lists.Dependencies{Pool: pool, Users: usersMod}),
		Bot:        bot.NewClient(cfg.App.TelegramBotToken),
		MiniAppURL: cfg.App.MiniAppURL,
		Log:        log,
	})
	gamificationMod := gamification.New(gamification.Dependencies{
		Pool:    pool,
		Users:   usersMod,
		Reviews: reviewsMod,
		Points: gamification.PointsConfig{
			ReviewPublish: cfg.App.PointsReviewPublish,
			ReviewsPerDay: cfg.App.PointsReviewsPerDay,
			LikeGiven:     cfg.App.PointsLikeGiven,
			LikeReceived:  cfg.App.PointsLikeReceived,
			Follower:      cfg.App.PointsFollower,
		},
	})

	dispatcher := eventbus.NewDispatcher()
	notifMod.RegisterConsumers(dispatcher)
	gamificationMod.RegisterConsumers(dispatcher)
	library.New(library.Dependencies{Pool: pool, Users: usersMod}).RegisterConsumers(dispatcher)
	bus := eventbus.Fanout{Pubs: []eventbus.Publisher{
		eventbus.LoggingPublisher{Log: log},
		dispatcher,
	}}
	relayer := outbox.NewRelayer(pool, bus, outbox.RelayerOptions{Logger: log})

	mediaMod := media.New(media.Dependencies{Pool: pool, StorageDir: cfg.App.MediaStorageDir})

	return &App{
		DB:       pool,
		Relayer:  relayer,
		Media:    mediaMod,
		log:      log,
		interval: cfg.App.WorkerPoll,
		batch:    cfg.App.WorkerBatch,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	a.log.Info("worker started", "service", serviceName, "poll_interval", a.interval.String(), "batch_size", a.batch)
	ticker := time.NewTicker(a.interval)
	defer ticker.Stop()
	gcTicker := time.NewTicker(mediaGCInterval)
	defer gcTicker.Stop()

	if err := a.relayOnce(ctx); err != nil {
		a.log.Error("relay tick failed", "error", err)
	}

	for {
		select {
		case <-ctx.Done():
			a.log.Info("worker shutting down")
			a.DB.Close()
			return nil
		case <-ticker.C:
			if err := a.relayOnce(ctx); err != nil {
				a.log.Error("relay tick failed", "error", err)
			}
		case <-gcTicker.C:
			a.collectMedia(ctx)
		}
	}
}

func (a *App) relayOnce(ctx context.Context) error {
	n, err := a.Relayer.RelayPending(ctx, a.batch)
	if err != nil {
		return err
	}
	if n > 0 {
		a.log.Info("relay batch done", "published", n)
	}
	return nil
}

// collectMedia drains expired uploads in batches; a failed batch is retried on the next tick.
func (a *App) collectMedia(ctx context.Context) {
	const batch = 100
	total := 0
	for ctx.Err() == nil {
		n, err := a.Media.CollectUnattached(ctx, batch)
		if err != nil {
			a.log.Error("media gc failed", "error", err)
			return
		}
		total += n
		if n < batch {
			break
		}
	}
	if total > 0 {
		a.log.Info("media gc done", "removed", total)
	}
}
