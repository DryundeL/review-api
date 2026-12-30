// Package battles is "Битва мнений": public one-question polls with illustrated options.
package battles

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/command"
	"review-api/internal/modules/battles/internal/application/ports"
	"review-api/internal/modules/battles/internal/application/query"
	battleshttp "review-api/internal/modules/battles/internal/delivery/http"
	outboxpub "review-api/internal/modules/battles/internal/infrastructure/outbox"
	"review-api/internal/modules/battles/internal/infrastructure/read"
	"review-api/internal/modules/battles/internal/infrastructure/write"
	catalogcontract "review-api/internal/modules/catalog/contract"
	mediacontract "review-api/internal/modules/media/contract"
	reviewscontract "review-api/internal/modules/reviews/contract"
	"review-api/internal/platform/outbox"
	"review-api/internal/platform/ratelimit"
	"review-api/internal/platform/transaction"
)

// ReportsPerHour caps reports of one user, as in lists.
const ReportsPerHour = 20

// UserResolver is the users module.
type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

// CatalogLookup is the catalog module.
type CatalogLookup interface {
	MediaObjectRef(ctx context.Context, key catalogcontract.Key) (catalogcontract.MediaObjectRef, error)
}

// ImageAttacher is the media module.
type ImageAttacher interface {
	AttachImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) ([]mediacontract.ImageRef, error)
}

// ReportReasons is the reviews module.
type ReportReasons interface {
	RequireActiveReportReason(ctx context.Context, code string) error
}

// UltimateLookup is the billing module.
type UltimateLookup = ports.Ultimate

type Dependencies struct {
	Pool    *pgxpool.Pool
	Redis   *redis.Client
	Auth    echo.MiddlewareFunc
	Admin   echo.MiddlewareFunc
	Users   UserResolver
	Catalog CatalogLookup
	Images  ImageAttacher
	Reviews ReportReasons
	// Ultimate lifts the free limits of authors with the subscription.
	Ultimate UltimateLookup
}

type Module struct {
	handler *battleshttp.Handler
	refs    *read.Repository
	auth    echo.MiddlewareFunc
	admin   echo.MiddlewareFunc
}

func New(deps Dependencies) *Module {
	writer := write.NewRepository(deps.Pool)
	reader := read.NewRepository(deps.Pool)
	tx := transaction.NewPgxManager(deps.Pool)
	pub := outboxpub.New(outbox.NewStore(deps.Pool))
	return &Module{
		handler: battleshttp.NewHandler(battleshttp.Deps{
			Create:        command.NewCreateHandler(writer, catalogAdapter{deps.Catalog}, imagesAdapter{deps.Images}, deps.Ultimate, pub, tx),
			Vote:          command.NewVoteHandler(writer, pub, tx),
			Delete:        command.NewDeleteHandler(writer),
			Reports:       command.NewReportHandler(reader, writer, reasonsAdapter{deps.Reviews}),
			Moderation:    command.NewModerationHandler(writer),
			Battles:       query.NewBattleHandler(reader),
			ReportQueue:   query.NewReportQueueHandler(reader),
			Users:         deps.Users,
			ReportLimiter: reportLimiter{deps.Redis},
		}),
		refs:  reader,
		auth:  deps.Auth,
		admin: deps.Admin,
	}
}

func (m *Module) Name() string { return "battles" }

func (m *Module) RegisterHTTP(g *echo.Group, profileAccess echo.MiddlewareFunc) {
	battleshttp.Register(g, m.handler, m.admin, m.auth, profileAccess)
}

// PublicBattleRef returns a battle that is neither deleted nor hidden (notification consumers).
func (m *Module) PublicBattleRef(ctx context.Context, id uuid.UUID) (contract.BattleRef, error) {
	if m == nil || m.refs == nil || id == uuid.Nil {
		return contract.BattleRef{}, contract.ErrNotFound
	}
	return m.refs.PublicRef(ctx, id)
}

// reportLimiter caps reports per user and hour, on top of the per-IP limit of the API.
type reportLimiter struct{ rdb *redis.Client }

func (l reportLimiter) Allow(ctx context.Context, userID uuid.UUID) (bool, error) {
	return ratelimit.Allow(ctx, l.rdb, "rl:battles:reports:"+userID.String(), ReportsPerHour, time.Hour)
}

type catalogAdapter struct{ catalog CatalogLookup }

func (a catalogAdapter) Work(ctx context.Context, key catalogcontract.Key) (ports.CatalogWork, error) {
	ref, err := a.catalog.MediaObjectRef(ctx, key)
	if errors.Is(err, catalogcontract.ErrNotFound) {
		return ports.CatalogWork{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.CatalogWork{}, err
	}
	return ports.CatalogWork{Title: ref.Title, PosterURL: ref.PosterURL}, nil
}

type imagesAdapter struct{ images ImageAttacher }

func (a imagesAdapter) Attach(ctx context.Context, ownerID, id uuid.UUID) (ports.Image, error) {
	refs, err := a.images.AttachImages(ctx, ownerID, []uuid.UUID{id})
	if errors.Is(err, mediacontract.ErrNotFound) || errors.Is(err, mediacontract.ErrInvalid) {
		return ports.Image{}, contract.ErrNotFound
	}
	if err != nil {
		return ports.Image{}, err
	}
	if len(refs) != 1 {
		return ports.Image{}, contract.ErrNotFound
	}
	return ports.Image{URL: refs[0].URL, SizeBytes: refs[0].SizeBytes}, nil
}

type reasonsAdapter struct{ reviews ReportReasons }

func (a reasonsAdapter) RequireActive(ctx context.Context, code string) error {
	err := a.reviews.RequireActiveReportReason(ctx, code)
	if _, ok := errors.AsType[reviewscontract.FieldError](err); ok {
		return contract.Field("reasonCode", contract.ReasonInvalid)
	}
	return err
}
