package blog

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/transport/bloghttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
)

const schedulerInterval = time.Minute

type Dependencies struct {
	Pool          *pgxpool.Pool
	Cache         cache.Cache
	DefaultLocale kernel.Locale
	ActorOf       func(r *http.Request) *uuid.UUID
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *bloghttp.Handlers
	log      *slog.Logger
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger)

	return &Module{
		Service:  service,
		handlers: bloghttp.NewHandlers(service, deps.DefaultLocale, deps.ActorOf),
		log:      deps.Logger,
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminPostRoutes() http.Handler { return m.handlers.AdminPostRoutes() }

func (m *Module) AdminCategoryRoutes() http.Handler { return m.handlers.AdminCategoryRoutes() }

func (m *Module) AdminTagRoutes() http.Handler { return m.handlers.AdminTagRoutes() }

func (m *Module) RunScheduler(ctx context.Context) {
	ticker := time.NewTicker(schedulerInterval)
	defer ticker.Stop()

	m.publishDue(ctx)

	for {
		select {
		case <-ctx.Done():
			m.log.Info("scheduled publishing stopped")
			return
		case <-ticker.C:
			m.publishDue(ctx)
		}
	}
}

func (m *Module) publishDue(ctx context.Context) {
	if _, err := m.Service.PublishDue(ctx); err != nil {
		m.log.Error("publishing scheduled posts failed", slog.String("error", err.Error()))
	}
}
