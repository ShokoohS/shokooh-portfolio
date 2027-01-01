package identity

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/adapters/postgres"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/adapters/sessioncache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/transport/identityhttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

type Dependencies struct {
	Pool    *pgxpool.Pool
	Cache   cache.Cache
	Limiter *security.Limiter
	CSRF    *httpx.CSRF
	Config  config.Security
	Logger  *slog.Logger
}

type Module struct {
	Service  *app.Service
	Guard    *identityhttp.Guard
	handlers *identityhttp.Handlers
}

func New(deps Dependencies) (*Module, error) {
	hasher, err := security.NewPasswordHasher(security.Argon2Params{
		Time:        deps.Config.Argon2Time,
		MemoryKiB:   deps.Config.Argon2MemoryKiB,
		Parallelism: deps.Config.Argon2Parallelism,
	})
	if err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}

	repository := postgres.New(deps.Pool)
	sessions := sessioncache.New(deps.Cache, deps.Logger)

	service := app.NewService(
		repository,
		repository,
		repository,
		sessions,
		hasher,
		deps.Limiter,
		app.Config{
			Lifetime: domain.SessionLifetime{
				Idle:     deps.Config.SessionIdleTTL,
				Absolute: deps.Config.SessionAbsolute,
			},
			LoginPerMinute: deps.Config.LoginPerMinute,
			IPHashSecret:   []byte(deps.Config.CSRFSecret),
		},
		deps.Logger,
	)

	guard := identityhttp.NewGuard(service, deps.Config.SessionCookieName)

	handlers := identityhttp.NewHandlers(service, identityhttp.CookieConfig{
		Name:     deps.Config.SessionCookieName,
		Secure:   deps.Config.SessionSecure,
		MaxAge:   deps.Config.SessionAbsolute,
		SameSite: http.SameSiteStrictMode,
	}, deps.CSRF, guard)

	return &Module{Service: service, Guard: guard, handlers: handlers}, nil
}

func (m *Module) Routes() http.Handler {
	return m.handlers.Routes()
}
