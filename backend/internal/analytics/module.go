package analytics

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/transport/analyticshttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const maintenanceInterval = time.Hour

type Dependencies struct {
	Pool          *pgxpool.Pool
	Config        app.Config
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *analyticshttp.Handlers
	log      *slog.Logger
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)
	service := app.NewService(repository, deps.Config, deps.Logger)

	return &Module{
		Service:  service,
		handlers: analyticshttp.NewHandlers(service, deps.DefaultLocale),
		log:      deps.Logger,
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminRoutes() http.Handler { return m.handlers.AdminRoutes() }

func (m *Module) RunMaintenance(ctx context.Context) {
	if !m.Service.Enabled() {
		return
	}

	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			m.log.Info("analytics maintenance stopped")
			return
		case <-ticker.C:
			if err := m.Service.Maintain(ctx); err != nil {
				m.log.Error("analytics maintenance failed", slog.String("error", err.Error()))
			}
		}
	}
}
