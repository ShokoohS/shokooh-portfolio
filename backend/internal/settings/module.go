package settings

import (
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/transport/settingshttp"
)

type Dependencies struct {
	Pool    *pgxpool.Pool
	Cache   cache.Cache
	ActorOf func(r *http.Request) *uuid.UUID
	Logger  *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *settingshttp.Handlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger)

	return &Module{
		Service:  service,
		handlers: settingshttp.NewHandlers(service, deps.ActorOf),
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminRoutes() http.Handler { return m.handlers.AdminRoutes() }
