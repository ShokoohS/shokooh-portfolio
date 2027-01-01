package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

type RouteMounter interface {
	Routes() http.Handler
}

type Dependencies struct {
	Config         *config.Config
	Logger         *slog.Logger
	Health         *httpx.Health
	TrustedProxies *httpx.TrustedProxies
	Identity       RouteMounter
}

func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()

	r.Use(httpx.RequestID)
	r.Use(httpx.ClientIP(deps.TrustedProxies))
	r.Use(httpx.WithLogger(deps.Logger))
	r.Use(httpx.Recoverer)
	r.Use(httpx.AccessLog)
	r.Use(httpx.SecurityHeaders)
	r.Use(chimw.Compress(5))
	r.Use(chimw.Timeout(30 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   deps.Config.Security.AllowedOrigins,
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Accept", "Accept-Language", "Content-Type", "X-CSRF-Token", "X-Request-Id"},
		ExposedHeaders:   []string{"X-Request-Id"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/live", deps.Health.Live)
	r.Get("/ready", deps.Health.Ready)
	r.Get("/health", deps.Health.Ready)

	r.Route("/api/v1", func(v1 chi.Router) {
		v1.NotFound(httpx.NotFound)
		v1.MethodNotAllowed(httpx.MethodNotAllowed)

		if deps.Identity != nil {
			v1.Route("/admin", func(admin chi.Router) {
				admin.Mount("/auth", deps.Identity.Routes())
			})
		}
	})

	return r
}
