package app

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"review-api/internal/app/bot"
	"review-api/internal/modules/auth"
	authcontract "review-api/internal/modules/auth/contract"
	"review-api/internal/modules/battles"
	"review-api/internal/modules/billing"
	"review-api/internal/modules/browse"
	"review-api/internal/modules/catalog"
	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/feed"
	"review-api/internal/modules/gamification"
	"review-api/internal/modules/library"
	"review-api/internal/modules/lists"
	"review-api/internal/modules/media"
	"review-api/internal/modules/notifications"
	"review-api/internal/modules/reviews"
	reviewscontract "review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/search"
	"review-api/internal/modules/sitemap"
	"review-api/internal/modules/social"
	"review-api/internal/modules/users"
	userscontract "review-api/internal/modules/users/contract"
	"review-api/internal/platform/config"
	"review-api/internal/platform/httpserver"
	mailx "review-api/internal/platform/mail"
)

type Modules struct {
	Auth          *auth.Module
	Users         *users.Module
	Reviews       *reviews.Module
	Catalog       *catalog.Module
	Social        *social.Module
	Feed          *feed.Module
	Search        *search.Module
	Browse        *browse.Module
	Sitemap       *sitemap.Module
	Notifications *notifications.Module
	Gamification  *gamification.Module
	Media         *media.Module
	Lists         *lists.Module
	Library       *library.Module
	Battles       *battles.Module
	Billing       *billing.Module
}

func WireModules(cfg *config.Config, pool *pgxpool.Pool, rdb *redis.Client) Modules {
	emailSender := mailx.New(mailx.Config{
		Host: cfg.App.SMTPHost, Port: cfg.App.SMTPPort, User: cfg.App.SMTPUser,
		Password: cfg.App.SMTPPassword, From: cfg.App.SMTPFrom,
	})
	usersMod := users.New(users.Dependencies{
		Pool: pool, Redis: rdb, AuthSecret: cfg.App.JWTSecret, EmailSender: emailSender,
	})
	authMod := auth.New(auth.Dependencies{
		BotToken:    cfg.App.TelegramBotToken,
		MaxAge:      cfg.App.AuthMaxAge,
		Redis:       rdb,
		JWTSecret:   cfg.App.JWTSecret,
		BotUsername: cfg.App.TelegramBotUsername,
		EnsureUser: func(ctx context.Context, id authcontract.TelegramIdentity) error {
			err := usersMod.EnsureIdentity(ctx, id)
			if errors.Is(err, userscontract.ErrInvalidProfile) {
				return authcontract.ErrUnauthorized
			}
			return err
		},
		EmailResolver: emailResolverAdapter{users: usersMod},
		EmailSender:   emailSender,
	})
	usersMod.SetAuth(authMod.Middlewares.Bearer)
	admin := httpserver.AdminToken(cfg.App.AdminToken)
	billingMod := billing.New(billing.Dependencies{
		Pool:              pool,
		Stars:             bot.NewClient(cfg.App.TelegramBotToken),
		Redis:             rdb,
		Admin:             admin,
		Auth:              authMod.Middlewares.Bearer,
		SupportUsername:   cfg.App.SupportUsername,
		YooKassaShopID:    cfg.App.YooKassaShopID,
		YooKassaSecretKey: cfg.App.YooKassaSecretKey,
		MiniAppURL:        cfg.App.MiniAppURL,
	})
	mediaMod := media.New(media.Dependencies{
		Pool:           pool,
		Redis:          rdb,
		Auth:           authMod.Middlewares.Bearer,
		Admin:          admin,
		Users:          usersMod,
		StorageDir:     cfg.App.MediaStorageDir,
		PublicPrefix:   cfg.App.MediaPublicPrefix,
		UploadsPerHour: cfg.App.MediaUploadsPerHour,
	})
	usersMod.SetAvatarSources(mediaMod, billingMod)
	reviewsMod := reviews.New(reviews.Dependencies{
		Pool:                pool,
		Redis:               rdb,
		Admin:               admin,
		Auth:                authMod.Middlewares.Bearer,
		Users:               usersMod,
		ReportHideThreshold: cfg.App.ReportHideThreshold,
		Ultimate:            billingMod,
		Images:              mediaMod,
	})
	catalogMod := catalog.New(catalog.Dependencies{
		Pool:     pool,
		Admin:    admin,
		Types:    reviewTypes{reviews: reviewsMod},
		Ratings:  reviewRatings{reviews: reviewsMod},
		Redis:    rdb,
		Auth:     authMod.Middlewares.Bearer,
		Users:    usersMod,
		Ultimate: billingMod,
		SiteURL:  cfg.App.MiniAppURL,
	})
	socialMod := social.New(social.Dependencies{
		Pool:  pool,
		Auth:  authMod.Middlewares.Bearer,
		Users: usersMod,
	})
	feedMod := feed.New(feed.Dependencies{
		Pool:  pool,
		Auth:  authMod.Middlewares.Bearer,
		Users: usersMod,
	})
	searchMod := search.New(search.Dependencies{
		Pool:  pool,
		Auth:  authMod.Middlewares.Bearer,
		Users: usersMod,
	})
	notificationsMod := notifications.New(notifications.Dependencies{
		Pool:    pool,
		Auth:    authMod.Middlewares.Bearer,
		Users:   usersMod,
		Reviews: reviewsMod,
	})
	gamificationMod := gamification.New(gamification.Dependencies{
		Pool:    pool,
		Redis:   rdb,
		Admin:   admin,
		Auth:    authMod.Middlewares.Bearer,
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
	usersMod.SetCosmetics(gamificationMod)
	listsMod := lists.New(lists.Dependencies{
		Pool:           pool,
		Redis:          rdb,
		Auth:           authMod.Middlewares.Bearer,
		Admin:          admin,
		Users:          usersMod,
		Catalog:        catalogMod,
		Images:         mediaMod,
		Reviews:        reviewsMod,
		Ultimate:       billingMod,
		TemplateQuota:  cfg.App.ListsTemplateQuota,
		ResultQuota:    cfg.App.ListsResultQuota,
		ReportsPerHour: cfg.App.ListsReportsPerHour,
	})
	return Modules{
		Auth: authMod, Users: usersMod, Reviews: reviewsMod,
		Catalog: catalogMod, Social: socialMod, Feed: feedMod, Search: searchMod,
		Browse:        browse.New(browse.Dependencies{Pool: pool}),
		Sitemap:       sitemap.New(sitemap.Dependencies{Pool: pool}),
		Notifications: notificationsMod, Gamification: gamificationMod,
		Media: mediaMod, Lists: listsMod, Billing: billingMod,
		Library: library.New(library.Dependencies{
			Pool:    pool,
			Auth:    authMod.Middlewares.Bearer,
			Users:   usersMod,
			Reviews: reviewsMod,
		}),
		Battles: battles.New(battles.Dependencies{
			Pool:     pool,
			Redis:    rdb,
			Auth:     authMod.Middlewares.Bearer,
			Admin:    admin,
			Users:    usersMod,
			Catalog:  catalogMod,
			Images:   mediaMod,
			Reviews:  reviewsMod,
			Ultimate: billingMod,
		}),
	}
}

type emailResolverAdapter struct {
	users *users.Module
}

func (a emailResolverAdapter) ResolveLoginEmail(ctx context.Context, raw string) (string, int64, bool, error) {
	email, telegramID, found, err := a.users.ResolveLoginEmail(ctx, raw)
	var field userscontract.FieldError
	if errors.As(err, &field) {
		return "", 0, false, authcontract.ErrInvalidEmail
	}
	return email, telegramID, found, err
}

type reviewTypes struct {
	reviews *reviews.Module
}

func (r reviewTypes) RequireActive(ctx context.Context, codes []string) error {
	err := r.reviews.RequireActiveTypes(ctx, codes)
	var field reviewscontract.FieldError
	if errors.As(err, &field) {
		return catalogcontract.FieldError{Field: "type", Index: -1}
	}
	return err
}

type reviewRatings struct {
	reviews *reviews.Module
}

func (r reviewRatings) MediaRating(ctx context.Context, key catalogcontract.Key) (catalogcontract.Rating, error) {
	rating, err := r.reviews.MediaRating(ctx, key)
	if err != nil {
		return catalogcontract.Rating{}, err
	}
	return catalogcontract.Rating{Average: rating.Average, Count: rating.Count}, nil
}
