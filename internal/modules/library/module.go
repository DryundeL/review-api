package library

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/library/internal/application/command"
	"review-api/internal/modules/library/internal/application/consumer"
	"review-api/internal/modules/library/internal/application/ports"
	"review-api/internal/modules/library/internal/application/query"
	libraryhttp "review-api/internal/modules/library/internal/delivery/http"
	"review-api/internal/modules/library/internal/domain"
	"review-api/internal/modules/library/internal/infrastructure/read"
	"review-api/internal/modules/library/internal/infrastructure/write"
	reviewscontract "review-api/internal/modules/reviews/contract"
	"review-api/internal/platform/eventbus"
	"review-api/internal/platform/transaction"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

// RatingReader supplies ratings from the user's published reviews; the reviews module serves it.
type RatingReader = ports.RatingReader

type Dependencies struct {
	Pool    *pgxpool.Pool
	Auth    echo.MiddlewareFunc
	Users   UserResolver
	Reviews RatingReader // only HTTP needs it; the worker leaves it nil
}

// Module owns user_completions, the works a user plans, follows, has completed or dropped,
// and library_events, the history of their changes.
type Module struct {
	mark      *command.MarkHandler
	unmark    *command.UnmarkHandler
	status    *query.StatusHandler
	list      *query.ListHandler
	change    *command.ChangeHandler
	remove    *command.RemoveHandler
	entry     *query.EntryHandler
	library   *query.LibraryHandler
	published *consumer.PublishedHandler
	users     UserResolver
	auth      echo.MiddlewareFunc
}

func New(deps Dependencies) *Module {
	writer := write.NewRepository(deps.Pool)
	reader := read.NewRepository(deps.Pool)
	change := command.NewChangeHandler(writer, transaction.NewPgxManager(deps.Pool), time.Now)
	return &Module{
		mark:      command.NewMarkHandler(change, domain.SourceUser),
		unmark:    command.NewUnmarkHandler(writer),
		status:    query.NewStatusHandler(reader),
		list:      query.NewListHandler(reader),
		change:    change,
		remove:    command.NewRemoveHandler(writer),
		entry:     query.NewEntryHandler(reader, deps.Reviews),
		library:   query.NewLibraryHandler(reader, deps.Reviews),
		published: consumer.NewPublishedHandler(command.NewMarkHandler(change, domain.SourceReview)),
		users:     deps.Users,
		auth:      deps.Auth,
	}
}

func (m *Module) Name() string { return "library" }

func (m *Module) RegisterHTTP(g *echo.Group, profileAccess echo.MiddlewareFunc) {
	libraryhttp.Register(g, libraryhttp.NewHandler(libraryhttp.HandlerDeps{
		Mark: m.mark, Unmark: m.unmark, Status: m.status, List: m.list,
		Change: m.change, Remove: m.remove, Entry: m.entry, Library: m.library, Users: m.users,
	}), m.auth, profileAccess)
}

func (m *Module) RegisterConsumers(d *eventbus.Dispatcher) {
	if m == nil || d == nil {
		return
	}
	d.Subscribe(reviewscontract.EventPublished, m.published.Handle)
}
