package skill

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/transport/skillhttp"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Cache         cache.Cache
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *skillhttp.Handlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger)

	return &Module{
		Service:  service,
		handlers: skillhttp.NewHandlers(service, deps.DefaultLocale),
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminCategoryRoutes() http.Handler { return m.handlers.AdminCategoryRoutes() }

func (m *Module) AdminSkillRoutes() http.Handler { return m.handlers.AdminSkillRoutes() }
