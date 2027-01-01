package contact

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/transport/contacthttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/email"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

const deliveryInterval = 30 * time.Second

type Dependencies struct {
	Pool          *pgxpool.Pool
	Sender        email.Sender
	Limiter       *security.Limiter
	PerHour       int
	IPHashSecret  []byte
	DefaultLocale kernel.Locale
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *contacthttp.Handlers
	log      *slog.Logger
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)

	service := app.NewService(repository, deps.Sender, deps.Limiter, app.Config{
		PerHour:      deps.PerHour,
		IPHashSecret: deps.IPHashSecret,
	}, deps.Logger)

	return &Module{
		Service:  service,
		handlers: contacthttp.NewHandlers(service, deps.DefaultLocale),
		log:      deps.Logger,
	}
}

func (m *Module) PublicRoutes() http.Handler { return m.handlers.PublicRoutes() }

func (m *Module) AdminRoutes() http.Handler { return m.handlers.AdminRoutes() }

func (m *Module) RunDeliveryWorker(ctx context.Context) {
	ticker := time.NewTicker(deliveryInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			m.log.Info("contact notification worker stopped")
			return
		case <-ticker.C:
			if _, err := m.Service.DeliverPending(ctx); err != nil {
				m.log.Error("delivering contact notifications failed",
					slog.String("error", err.Error()))
			}
		}
	}
}
