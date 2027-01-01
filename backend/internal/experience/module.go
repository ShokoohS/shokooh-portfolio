package experience

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/transport/experiencehttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Cache         cache.Cache
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *experiencehttp.Handlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger)

	return &Module{
		Service:  service,
		handlers: experiencehttp.NewHandlers(service, deps.DefaultLocale),
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminRoutes() http.Handler { return m.handlers.AdminRoutes() }
