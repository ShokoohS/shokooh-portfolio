package media

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/transport/mediahttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/storage"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Store         storage.Store
	Config        config.Storage
	DefaultLocale kernel.Locale
	PrincipalOf   func(r *http.Request) *uuid.UUID
	Logger        *slog.Logger
}

type Module struct {
	Service  *app.Service
	handlers *mediahttp.Handlers
}

func New(deps Dependencies) *Module {
	repository := postgres.New(deps.Pool)

	service := app.NewService(repository, deps.Store, app.Config{
		Bucket:           deps.Config.Bucket,
		MaxUploadBytes:   deps.Config.UploadMaxBytes,
		AllowedMIMETypes: deps.Config.AllowedMIMETypes,
	}, deps.Logger)

	resolver := deps.PrincipalOf
	if resolver == nil {
		resolver = func(*http.Request) *uuid.UUID { return nil }
	}

	return &Module{
		Service: service,
		handlers: mediahttp.NewHandlers(service, deps.DefaultLocale,
			deps.Config.UploadMaxBytes, resolver),
	}
}

func (m *Module) AdminRoutes() http.Handler { return m.handlers.AdminRoutes() }

func (m *Module) AdminResumeRoutes() http.Handler { return m.handlers.AdminResumeRoutes() }

func (m *Module) PublicResumeRoutes() http.Handler { return m.handlers.PublicResumeRoutes() }

func (m *Module) PublicMediaRoutes() http.Handler { return m.handlers.PublicMediaRoutes() }

func (m *Module) Ping(ctx context.Context) error { return m.Service.Ping(ctx) }
