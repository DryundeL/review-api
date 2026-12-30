package media

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/modules/media/contract"
	"review-api/internal/modules/media/internal/application/command"
	mediahttp "review-api/internal/modules/media/internal/delivery/http"
	"review-api/internal/modules/media/internal/infrastructure/quota"
	"review-api/internal/modules/media/internal/infrastructure/storage"
	"review-api/internal/modules/media/internal/infrastructure/write"
	"review-api/internal/platform/transaction"
)

// UnattachedTTL is how long an upload may stay unused before the worker removes it.
const UnattachedTTL = 24 * time.Hour

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

type Dependencies struct {
	Pool           *pgxpool.Pool
	Redis          *redis.Client
	Auth           echo.MiddlewareFunc
	Admin          echo.MiddlewareFunc
	Users          UserResolver
	StorageDir     string
	PublicPrefix   string
	UploadsPerHour int
}

type Module struct {
	upload       *command.UploadImageHandler
	collect      *command.CollectUnattachedHandler
	attach       *command.AttachImagesHandler
	release      *command.ReleaseImagesHandler
	remove       *command.RemoveImageHandler
	users        UserResolver
	auth         echo.MiddlewareFunc
	admin        echo.MiddlewareFunc
	publicPrefix string
}

func New(deps Dependencies) *Module {
	repo := write.NewRepository(deps.Pool)
	files := storage.NewLocalStore(deps.StorageDir)
	tx := transaction.NewPgxManager(deps.Pool)
	return &Module{
		upload:       command.NewUploadImageHandler(repo, files, quota.NewRedis(deps.Redis, deps.UploadsPerHour, time.Hour)),
		collect:      command.NewCollectUnattachedHandler(repo, files, tx, UnattachedTTL),
		attach:       command.NewAttachImagesHandler(repo, deps.PublicPrefix),
		release:      command.NewReleaseImagesHandler(repo),
		remove:       command.NewRemoveImageHandler(repo, files, tx),
		users:        deps.Users,
		auth:         deps.Auth,
		admin:        deps.Admin,
		publicPrefix: deps.PublicPrefix,
	}
}

func (m *Module) Name() string { return "media" }

// AttachImages verifies that every id is the owner's upload, marks them as used and returns
// their URLs. Call it inside the caller's transaction (platform/transaction) so the attach
// commits or rolls back with the caller's data. contract.ErrNotFound if any id is missing
// or foreign.
func (m *Module) AttachImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) ([]contract.ImageRef, error) {
	return m.attach.Handle(ctx, ownerID, ids)
}

// ReleaseImages tells that the owner's images lost a user: the worker removes them a day later
// unless something else still shows them. Joins the caller's transaction; other ids are ignored.
func (m *Module) ReleaseImages(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID) error {
	return m.release.Handle(ctx, ownerID, ids)
}

// CollectUnattached removes one batch of expired unattached uploads (worker job).
func (m *Module) CollectUnattached(ctx context.Context, batch int) (int, error) {
	return m.collect.Handle(ctx, batch)
}

func (m *Module) RegisterHTTP(g *echo.Group) {
	mediahttp.Register(g, mediahttp.NewHandler(m.upload, m.remove, m.users, m.publicPrefix), m.auth, m.admin)
}
