package integration

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/integration/github"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type Dependencies struct {
	Config config.GitHub
	Cache  cache.Cache
	Logger *slog.Logger
}

type Module struct {
	GitHub *github.Client
}

func New(deps Dependencies) *Module {
	return &Module{
		GitHub: github.NewClient(deps.Config, cache.NewJSON(deps.Cache, deps.Logger), deps.Logger),
	}
}

func (m *Module) Routes() http.Handler {
	r := chi.NewRouter()
	r.Get("/repositories", m.repositories)
	return r
}

func (m *Module) repositories(w http.ResponseWriter, r *http.Request) {
	response, err := m.GitHub.Repositories(r.Context())
	if err != nil {
		if errors.Is(err, github.ErrNotConfigured) {
			httpx.WriteData(w, r, http.StatusOK, github.Response{
				Repositories: []github.Repository{},
				Degraded:     true,
			})
			return
		}
		problems.Write(w, r, err)
		return
	}

	if response.Stale || response.Degraded {
		w.Header().Set("Cache-Control", "public, max-age=60")
	}

	httpx.WriteData(w, r, http.StatusOK, response)
}
