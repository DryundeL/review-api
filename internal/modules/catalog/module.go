package catalog

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/catalog/internal/application/command"
	"review-api/internal/modules/catalog/internal/application/ports"
	"review-api/internal/modules/catalog/internal/application/query"
	cataloghttp "review-api/internal/modules/catalog/internal/delivery/http"
	"review-api/internal/modules/catalog/internal/infrastructure/drafts"
	outboxpub "review-api/internal/modules/catalog/internal/infrastructure/outbox"
	"review-api/internal/modules/catalog/internal/infrastructure/read"
	"review-api/internal/modules/catalog/internal/infrastructure/sources"
	"review-api/internal/modules/catalog/internal/infrastructure/write"
	"review-api/internal/platform/outbox"
	"review-api/internal/platform/ratelimit"
	"review-api/internal/platform/transaction"
)

type TypeChecker interface {
	RequireActive(ctx context.Context, codes []string) error
}

// Ratings returns the published rating summary of a work (reviews module).
type Ratings interface {
	MediaRating(ctx context.Context, key contract.Key) (contract.Rating, error)
}

// UserResolver returns the internal id of the signed-in person.
type UserResolver = cataloghttp.Users

// UltimateLookup is the billing module.
type UltimateLookup = ports.Ultimate

type Dependencies struct {
	Pool    *pgxpool.Pool
	Admin   echo.MiddlewareFunc
	Types   TypeChecker
	Ratings Ratings

	// These let subscribers add titles by a link.
	Redis    *redis.Client
	Auth     echo.MiddlewareFunc
	Users    UserResolver
	Ultimate UltimateLookup
	// SiteURL tells the sources who asks.
	SiteURL string
}

type Module struct {
	importBatch *command.ImportMediaObjectsHandler
	get         *query.GetMediaObjectHandler
	detail      *query.GetMediaObjectDetailHandler
	search      *query.SearchMediaObjectsHandler
	links       *cataloghttp.LinkHandler
	added       *cataloghttp.AddedHandler
	admin       echo.MiddlewareFunc
	auth        echo.MiddlewareFunc
}

// lookupsPerHour bounds the requests to the sources one person can cause.
const lookupsPerHour = 30

type lookupLimiter struct{ rdb *redis.Client }

func (l lookupLimiter) Allow(ctx context.Context, userID uuid.UUID) (bool, error) {
	return ratelimit.Allow(ctx, l.rdb, "catalog:lookup:"+userID.String(), lookupsPerHour, time.Hour)
}

func New(deps Dependencies) *Module {
	reader := read.NewRepository(deps.Pool)
	writer := write.NewRepository(deps.Pool)
	get := query.NewGetMediaObjectHandler(reader)
	tx := transaction.NewPgxManager(deps.Pool)
	types := typeBridge{deps.Types}
	publisher := outboxpub.New(outbox.NewStore(deps.Pool))
	add := command.NewAddByLinkHandler(command.AddByLinkDependencies{
		Reader: reader, Writer: writer, Tx: tx, Types: types, Publisher: publisher,
		Ultimate: deps.Ultimate, Source: sources.New(deps.SiteURL), Drafts: drafts.New(deps.Redis),
		Limiter: lookupLimiter{deps.Redis},
	})
	return &Module{
		importBatch: command.NewImportMediaObjectsHandler(writer, tx, types, publisher),
		links:       cataloghttp.NewLinkHandler(add, deps.Users),
		added:       cataloghttp.NewAddedHandler(query.NewAddedTitlesHandler(reader), command.NewDeleteAddedHandler(writer, tx)),
		auth:        deps.Auth,
		get:         get,
		detail:      query.NewGetMediaObjectDetailHandler(get, deps.Ratings),
		search:      query.NewSearchMediaObjectsHandler(reader),
		admin:       deps.Admin,
	}
}

type typeBridge struct{ next TypeChecker }

func (b typeBridge) RequireActive(ctx context.Context, codes []string) error {
	if b.next == nil {
		return contract.FieldError{Field: "type", Index: -1}
	}
	return b.next.RequireActive(ctx, codes)
}

func (m *Module) Name() string { return "catalog" }

// MediaObjectRef returns type, titles and poster of a work; contract.ErrNotFound if it does not exist.
func (m *Module) MediaObjectRef(ctx context.Context, key contract.Key) (contract.MediaObjectRef, error) {
	if m == nil || m.get == nil {
		return contract.MediaObjectRef{}, contract.ErrNotFound
	}
	item, err := m.get.Handle(ctx, key)
	if err != nil {
		return contract.MediaObjectRef{}, err
	}
	return contract.MediaObjectRef{ID: item.ID, Type: item.Type, Title: item.Title, OriginalTitle: item.OriginalTitle, PosterURL: item.PosterURL}, nil
}

func (m *Module) RegisterHTTP(g *echo.Group) {
	cataloghttp.Register(g, cataloghttp.NewHandler(m.importBatch, m.detail, m.search), m.admin)
	cataloghttp.RegisterLinks(g, m.links, m.auth)
	cataloghttp.RegisterAdded(g, m.added, m.admin)
}
