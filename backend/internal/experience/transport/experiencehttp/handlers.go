package experiencehttp

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/app"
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
	r.Get("/", h.listPublic)
	return r
}

func (h *Handlers) AdminRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listAdmin)
	r.Post("/", h.create)
	r.Get("/{id}", h.get)
	r.Put("/{id}", h.update)
	r.Delete("/{id}", h.remove)
	return r
}

func (h *Handlers) resolveLocale(r *http.Request) (kernel.Locale, error) {
	raw := httpx.QueryString(r, "locale")
	if raw == nil {
		return h.defaultLocale, nil
	}
	return kernel.ParseLocale(*raw)
}

func (h *Handlers) listPublic(w http.ResponseWriter, r *http.Request) {
	locale, err := h.resolveLocale(r)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	experiences, err := h.service.ListForLocale(r.Context(), locale, true)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, experiences)
}

func (h *Handlers) listAdmin(w http.ResponseWriter, r *http.Request) {
	experiences, err := h.service.ListForAdmin(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	views := make([]adminView, 0, len(experiences))
	for i := range experiences {
		views = append(views, toAdminView(experiences[i]))
	}
	httpx.WriteData(w, r, http.StatusOK, views)
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	experience, err := h.service.GetForAdmin(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(experience))
}

type translationPayload struct {
	JobTitle           string   `json:"job_title"`
	CompanyDescription string   `json:"company_description"`
	Summary            string   `json:"summary"`
	Responsibilities   []string `json:"responsibilities"`
	Achievements       []string `json:"achievements"`
}

type experiencePayload struct {
	CompanyName   string                        `json:"company_name"`
	CompanyURL    *string                       `json:"company_url"`
	Location      string                        `json:"location"`
	StartedOn     string                        `json:"started_on"`
	EndedOn       *string                       `json:"ended_on"`
	DisplayOrder  int                           `json:"display_order"`
	IsVisible     bool                          `json:"is_visible"`
	TechnologyIDs []string                      `json:"technology_ids"`
	Translations  map[string]translationPayload `json:"translations"`
}

func (p experiencePayload) toCommand(id uuid.UUID) (app.SaveCommand, error) {
	var problemList kernel.ValidationErrors

	cmd := app.SaveCommand{
		ID:           id,
		CompanyName:  p.CompanyName,
		CompanyURL:   p.CompanyURL,
		Location:     p.Location,
		DisplayOrder: p.DisplayOrder,
		IsVisible:    p.IsVisible,
	}

	if started, err := time.Parse(time.DateOnly, p.StartedOn); err != nil {
		problemList.Add("started_on", "invalid_date", "The date must be in YYYY-MM-DD format.")
	} else {
		cmd.StartedOn = &started
	}

	if p.EndedOn != nil && *p.EndedOn != "" {
		ended, err := time.Parse(time.DateOnly, *p.EndedOn)
		if err != nil {
			problemList.Add("ended_on", "invalid_date", "The date must be in YYYY-MM-DD format.")
		} else {
			cmd.EndedOn = &ended
		}
	}

	for _, raw := range p.TechnologyIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			problemList.Add("technology_ids", "invalid_uuid", "One of the identifiers is not a valid UUID.")
			continue
		}
		cmd.TechnologyIDs = append(cmd.TechnologyIDs, parsed)
	}

	if len(p.Translations) == 0 {
		problemList.Add("translations", "required", "At least one translation is required.")
	}

	for rawLocale, payload := range p.Translations {
		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add("translations."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}
		cmd.Translations = append(cmd.Translations, app.TranslationInput{
			Locale:             locale,
			JobTitle:           payload.JobTitle,
			CompanyDescription: payload.CompanyDescription,
			Summary:            payload.Summary,
			Responsibilities:   payload.Responsibilities,
			Achievements:       payload.Achievements,
		})
	}

	if err := problemList.OrNil(); err != nil {
		return app.SaveCommand{}, err
	}
	return cmd, nil
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var payload experiencePayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(uuid.Nil)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	experience, err := h.service.Create(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toAdminView(experience))
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload experiencePayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	experience, err := h.service.Update(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(experience))
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.Delete(r.Context(), id); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
}
