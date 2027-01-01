package contacthttp

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact/domain"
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
	r.Post("/", h.submit)
	return r
}

func (h *Handlers) AdminRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.list)
	r.Get("/{id}", h.get)
	r.Patch("/{id}", h.patch)
	return r
}

type submitPayload struct {
	Name          string `json:"name"`
	Email         string `json:"email"`
	Subject       string `json:"subject"`
	Message       string `json:"message"`
	Locale        string `json:"locale"`
	Website       string `json:"website"`
	SecondsOnForm int    `json:"seconds_on_form"`
}

func (h *Handlers) submit(w http.ResponseWriter, r *http.Request) {
	var payload submitPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	locale := h.defaultLocale
	if payload.Locale != "" {
		parsed, err := kernel.ParseLocale(payload.Locale)
		if err != nil {
			problems.Write(w, r, err)
			return
		}
		locale = parsed
	}

	view, err := h.service.Submit(r.Context(), app.SubmitCommand{
		Submission: domain.Submission{
			Name:          payload.Name,
			Email:         payload.Email,
			Subject:       payload.Subject,
			Body:          payload.Message,
			Locale:        locale,
			Honeypot:      payload.Website,
			SecondsOnForm: payload.SecondsOnForm,
		},
		ClientIP:  httpx.ClientIPFrom(r.Context()),
		UserAgent: r.UserAgent(),
		Referer:   r.Referer(),
	})
	if err != nil {
		if errors.Is(err, app.ErrRateLimited) {
			httpx.TooManyRequests(w, r, 3600)
			return
		}
		problems.Write(w, r, err)
		return
	}

	httpx.WriteData(w, r, http.StatusAccepted, map[string]string{
		"id":     view.ID.String(),
		"status": "received",
	})
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.QueryInt(r, "page", 1)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	perPage, err := httpx.QueryInt(r, "per_page", app.DefaultPerPage)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	status := httpx.QueryString(r, "status")
	if status != nil {
		if _, err := domain.ParseStatus(*status); err != nil {
			problems.Write(w, r, err)
			return
		}
	}

	messages, total, err := h.service.List(r.Context(), status, httpx.QueryString(r, "q"), page, perPage)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	httpx.WritePage(w, r, messages, httpx.Meta{
		Page:       page,
		PerPage:    perPage,
		Total:      total,
		TotalPages: totalPages(total, perPage),
	})
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	message, err := h.service.ByID(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, message)
}

type patchPayload struct {
	Status string `json:"status"`
}

func (h *Handlers) patch(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload patchPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	status, err := domain.ParseStatus(payload.Status)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	message, err := h.service.SetStatus(r.Context(), id, status)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, message)
}

func totalPages(total int64, perPage int) int {
	if perPage <= 0 || total <= 0 {
		return 0
	}
	pages := int(total) / perPage
	if int(total)%perPage != 0 {
		pages++
	}
	return pages
}
