package project

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/transport/projecthttp"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Cache         cache.Cache
	Revalidator   app.Revalidator
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service *app.Service
	public  *projecthttp.PublicHandlers
	admin   *projecthttp.AdminHandlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)

	service := app.NewService(
		repository,
		repository,
		repository,
		cache.NewJSON(deps.Cache, deps.Logger),
		deps.Revalidator,
		deps.Logger,
	)

	return &Module{
		Service: service,
		public:  projecthttp.NewPublicHandlers(service, deps.DefaultLocale),
		admin:   projecthttp.NewAdminHandlers(service),
	}
}

func (m *Module) PublicProjectRoutes() http.Handler { return m.public.Routes() }

func (m *Module) PublicTaxonomyRoutes() (categories, technologies http.Handler) {
	return m.public.TaxonomyRoutes()
}

func (m *Module) AdminProjectRoutes() http.Handler { return m.admin.ProjectRoutes() }

func (m *Module) AdminTechnologyRoutes() http.Handler { return m.admin.TechnologyRoutes() }

func (m *Module) AdminCategoryRoutes() http.Handler { return m.admin.CategoryRoutes() }
