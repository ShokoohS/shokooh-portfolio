package projecthttp

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type AdminHandlers struct {
	service *app.Service
}

func NewAdminHandlers(service *app.Service) *AdminHandlers {
	return &AdminHandlers{service: service}
}

func (h *AdminHandlers) ProjectRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.list)
	r.Post("/", h.create)
	r.Get("/{id}", h.get)
	r.Put("/{id}", h.update)
	r.Delete("/{id}", h.remove)
	return r
}

func (h *AdminHandlers) TechnologyRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listTechnologies)
	r.Post("/", h.createTechnology)
	r.Put("/{id}", h.updateTechnology)
	r.Delete("/{id}", h.deleteTechnology)
	return r
}

func (h *AdminHandlers) CategoryRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listCategories)
	r.Post("/", h.createCategory)
	r.Put("/{id}", h.updateCategory)
	r.Delete("/{id}", h.deleteCategory)
	return r
}

type sectionPayload struct {
	Kind         string `json:"kind"`
	DisplayOrder int    `json:"display_order"`
	Body         string `json:"body"`
}

type translationPayload struct {
	Slug           string           `json:"slug"`
	Title          string           `json:"title"`
	Summary        string           `json:"summary"`
	SEOTitle       *string          `json:"seo_title"`
	SEODescription *string          `json:"seo_description"`
	Status         string           `json:"status"`
	Sections       []sectionPayload `json:"sections"`
}

type projectPayload struct {
	CategoryID        *string                       `json:"category_id"`
	IsFeatured        bool                          `json:"is_featured"`
	DisplayOrder      int                           `json:"display_order"`
	RepositoryURL     *string                       `json:"repository_url"`
	LiveDemoURL       *string                       `json:"live_demo_url"`
	StartedOn         *string                       `json:"started_on"`
	EndedOn           *string                       `json:"ended_on"`
	TechnologyIDs     []string                      `json:"technology_ids"`
	RelatedProjectIDs []string                      `json:"related_project_ids"`
	Translations      map[string]translationPayload `json:"translations"`
}

func (p projectPayload) toCommand(id uuid.UUID) (app.SaveProjectCommand, error) {
	var problemList kernel.ValidationErrors

	cmd := app.SaveProjectCommand{
		ID:            id,
		IsFeatured:    p.IsFeatured,
		DisplayOrder:  p.DisplayOrder,
		RepositoryURL: p.RepositoryURL,
		LiveDemoURL:   p.LiveDemoURL,
	}

	if p.CategoryID != nil && *p.CategoryID != "" {
		categoryID, err := uuid.Parse(*p.CategoryID)
		if err != nil {
			problemList.Add("category_id", "invalid_uuid", "The category id is not a valid UUID.")
		} else {
			cmd.CategoryID = &categoryID
		}
	}

	cmd.StartedOn = parseDate(&problemList, "started_on", p.StartedOn)
	cmd.EndedOn = parseDate(&problemList, "ended_on", p.EndedOn)
	cmd.TechnologyIDs = parseUUIDs(&problemList, "technology_ids", p.TechnologyIDs)
	cmd.RelatedProjectIDs = parseUUIDs(&problemList, "related_project_ids", p.RelatedProjectIDs)

	if len(p.Translations) == 0 {
		problemList.Add("translations", "required", "At least one translation is required.")
	}

	for rawLocale, payload := range p.Translations {
		field := "translations." + rawLocale

		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add(field, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}

		slug, err := kernel.NewSlug(payload.Slug)
		if err != nil {
			problemList.Addf(field, kernel.ValidationErrors{{
				Field: "slug", Code: "invalid_format", Message: err.Error(),
			}})
			continue
		}

		status, err := kernel.ParsePublicationStatus(payload.Status)
		if err != nil {
			problemList.Add(field+".status", "unsupported",
				"The status must be one of: draft, published, archived.")
			continue
		}

		sections := make([]app.SectionInput, 0, len(payload.Sections))
		for _, section := range payload.Sections {
			kind, err := domain.ParseSectionKind(section.Kind)
			if err != nil {
				problemList.Add(field+".sections", "unsupported_kind",
					"Unknown case-study section: "+section.Kind+".")
				continue
			}
			sections = append(sections, app.SectionInput{
				Kind:         kind,
				DisplayOrder: section.DisplayOrder,
				Body:         section.Body,
			})
		}

		cmd.Translations = append(cmd.Translations, app.TranslationInput{
			Locale:         locale,
			Slug:           slug,
			Title:          payload.Title,
			Summary:        payload.Summary,
			SEOTitle:       payload.SEOTitle,
			SEODescription: payload.SEODescription,
			Status:         status,
			Sections:       sections,
		})
	}

	if err := problemList.OrNil(); err != nil {
		return app.SaveProjectCommand{}, err
	}
	return cmd, nil
}

func parseDate(problemList *kernel.ValidationErrors, field string, raw *string) *time.Time {
	if raw == nil || *raw == "" {
		return nil
	}
	parsed, err := time.Parse(time.DateOnly, *raw)
	if err != nil {
		problemList.Add(field, "invalid_date", "The date must be in YYYY-MM-DD format.")
		return nil
	}
	return &parsed
}

func parseUUIDs(problemList *kernel.ValidationErrors, field string, raw []string) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, value := range raw {
		parsed, err := uuid.Parse(value)
		if err != nil {
			problemList.Add(field, "invalid_uuid", "One of the identifiers is not a valid UUID.")
			continue
		}
		ids = append(ids, parsed)
	}
	return ids
}

func (h *AdminHandlers) list(w http.ResponseWriter, r *http.Request) {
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

	result, err := h.service.ListForAdmin(r.Context(), page, perPage)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	views := make([]adminProjectView, 0, len(result.Items))
	for i := range result.Items {
		views = append(views, toAdminView(result.Items[i]))
	}

	httpx.WritePage(w, r, views, httpx.Meta{
		Page:       result.Page,
		PerPage:    result.PerPage,
		Total:      result.Total,
		TotalPages: totalPages(result.Total, result.PerPage),
	})
}

func (h *AdminHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	project, err := h.service.GetForAdmin(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(project))
}

func (h *AdminHandlers) create(w http.ResponseWriter, r *http.Request) {
	var payload projectPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(uuid.Nil)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	project, err := h.service.Create(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toAdminView(project))
}

func (h *AdminHandlers) update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload projectPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	project, err := h.service.Update(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(project))
}

func (h *AdminHandlers) remove(w http.ResponseWriter, r *http.Request) {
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
