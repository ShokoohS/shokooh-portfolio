package search

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/transport/searchhttp"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Cache         cache.Cache
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *searchhttp.Handlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger)

	return &Module{Service: service, handlers: searchhttp.NewHandlers(service, deps.DefaultLocale)}
}

func (m *Module) Routes() http.Handler { return m.handlers.Routes() }
