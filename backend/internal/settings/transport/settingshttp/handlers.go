package settingshttp

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type ActorResolver func(r *http.Request) *uuid.UUID

type Handlers struct {
	service *app.Service
	actorOf ActorResolver
}

func NewHandlers(service *app.Service, actorOf ActorResolver) *Handlers {
	if actorOf == nil {
		actorOf = func(*http.Request) *uuid.UUID { return nil }
	}
	return &Handlers{service: service, actorOf: actorOf}
}

func (h *Handlers) PublicRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/public", h.public)
	return r
}

func (h *Handlers) AdminRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.all)
	r.Put("/", h.replace)
	r.Delete("/{key}", h.remove)
	return r
}

func (h *Handlers) public(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.Public(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, settings)
}

func (h *Handlers) all(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.All(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, settings)
}

func (h *Handlers) replace(w http.ResponseWriter, r *http.Request) {
	var payload map[string]json.RawMessage
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	if err := h.service.Replace(r.Context(), payload, h.actorOf(r)); err != nil {
		problems.Write(w, r, err)
		return
	}

	settings, err := h.service.All(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, settings)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if key == "" {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.Delete(r.Context(), key); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
}
