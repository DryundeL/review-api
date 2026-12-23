// Package browse lists the catalog by type and genre for the public catalog pages.
package browse

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"review-api/internal/modules/browse/internal/application/query"
	browsehttp "review-api/internal/modules/browse/internal/delivery/http"
	"review-api/internal/modules/browse/internal/infrastructure/read"
)

type Dependencies struct{ Pool *pgxpool.Pool }
type Module struct{ handler *query.Handler }

func New(deps Dependencies) *Module {
	return &Module{handler: query.NewHandler(read.NewRepository(deps.Pool))}
}

func (m *Module) Name() string               { return "browse" }
func (m *Module) RegisterHTTP(g *echo.Group) { browsehttp.Register(g, m.handler) }
