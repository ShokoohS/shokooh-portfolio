package analyticshttp

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type Handlers struct {
	service       *app.Service
	defaultLocale kernel.Locale
}

func NewHandlers(service *app.Service, defaultLocale kernel.Locale) *Handlers {
	return &Handlers{service: service, defaultLocale: defaultLocale}
}

func (h *Handlers) PublicRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.NoStore)
	r.Post("/collect", h.collect)
	return r
}

func (h *Handlers) AdminRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.summary)
	return r
}

type collectPayload struct {
	Path       string  `json:"path"`
	Locale     string  `json:"locale"`
	Referrer   string  `json:"referrer"`
	EntityType *string `json:"entity_type"`
	EntitySlug *string `json:"entity_slug"`
}

func (h *Handlers) collect(w http.ResponseWriter, r *http.Request) {
	var payload collectPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	locale := h.defaultLocale
	if payload.Locale != "" {
		parsed, err := kernel.ParseLocale(payload.Locale)
		if err == nil {
			locale = parsed
		}
	}

	err := h.service.Record(r.Context(), app.Event{
		Path:       payload.Path,
		Locale:     locale,
		EntityType: payload.EntityType,
		EntitySlug: payload.EntitySlug,
		Referrer:   payload.Referrer,
		UserAgent:  r.UserAgent(),
		ClientIP:   httpx.ClientIPFrom(r.Context()),
	})
	if err != nil {
		httpx.LoggerFrom(r.Context()).Warn("discarding an unrecordable page view")
	}

	w.WriteHeader(http.StatusAccepted)
}

func (h *Handlers) summary(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -30)
	to := now

	if raw := httpx.QueryString(r, "from"); raw != nil {
		parsed, err := time.Parse(time.DateOnly, *raw)
		if err != nil {
			problems.Write(w, r, httpx.FieldProblem("from", "invalid_date", "The date must be in YYYY-MM-DD format."))
			return
		}
		from = parsed
	}

	if raw := httpx.QueryString(r, "to"); raw != nil {
		parsed, err := time.Parse(time.DateOnly, *raw)
		if err != nil {
			problems.Write(w, r, httpx.FieldProblem("to", "invalid_date", "The date must be in YYYY-MM-DD format."))
			return
		}
		to = parsed.AddDate(0, 0, 1)
	}

	topPaths, err := httpx.QueryInt(r, "top", app.DefaultTopPaths)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	summary, err := h.service.Summarise(r.Context(), from, to, topPaths)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	httpx.WriteData(w, r, http.StatusOK, summary)
}
