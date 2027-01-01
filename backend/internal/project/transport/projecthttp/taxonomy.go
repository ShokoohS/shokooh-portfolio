package projecthttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type technologyPayload struct {
	Slug         string  `json:"slug"`
	Name         string  `json:"name"`
	IconKey      *string `json:"icon_key"`
	UsageContext string  `json:"usage_context"`
	DisplayOrder int     `json:"display_order"`
	IsVisible    bool    `json:"is_visible"`
}

func (p technologyPayload) toDomain(id uuid.UUID) (domain.Technology, error) {
	var problemList kernel.ValidationErrors

	slug, err := kernel.NewSlug(p.Slug)
	if err != nil {
		problemList.Add("slug", "invalid_format",
			"The slug may contain letters, digits and single hyphens; spaces, punctuation and URL separators are not allowed.")
	}

	usage, err := domain.ParseTechnologyUsage(p.UsageContext)
	if err != nil {
		problemList.Add("usage_context", "unsupported",
			"The usage context must be one of: professional, portfolio, learning.")
	}

	if err := problemList.OrNil(); err != nil {
		return domain.Technology{}, err
	}

	return domain.NewTechnology(id, slug, p.Name, p.IconKey, usage, p.DisplayOrder, p.IsVisible)
}

func (h *AdminHandlers) listTechnologies(w http.ResponseWriter, r *http.Request) {
	technologies, err := h.service.ListTechnologies(r.Context(), httpx.QueryString(r, "usage"), false)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, technologies)
}

func (h *AdminHandlers) createTechnology(w http.ResponseWriter, r *http.Request) {
	var payload technologyPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	technology, err := payload.toDomain(uuid.Must(uuid.NewV7()))
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	if err := h.service.SaveTechnology(r.Context(), technology, true); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toTechnologyView(technology))
}

func (h *AdminHandlers) updateTechnology(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload technologyPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	technology, err := payload.toDomain(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	if err := h.service.SaveTechnology(r.Context(), technology, false); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toTechnologyView(technology))
}

func (h *AdminHandlers) deleteTechnology(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.DeleteTechnology(r.Context(), id); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
}

type categoryPayload struct {
	Slug         string            `json:"slug"`
	DisplayOrder int               `json:"display_order"`
	IsVisible    bool              `json:"is_visible"`
	Names        map[string]string `json:"names"`
	Descriptions map[string]string `json:"descriptions"`
}

func (p categoryPayload) toView(id uuid.UUID) (app.CategoryView, error) {
	var problemList kernel.ValidationErrors

	slug, err := kernel.NewSlug(p.Slug)
	if err != nil {
		problemList.Add("slug", "invalid_format",
			"The slug may contain letters, digits and single hyphens; spaces, punctuation and URL separators are not allowed.")
	}

	if len(p.Names) == 0 {
		problemList.Add("names", "required", "At least one localised name is required.")
	}
	for rawLocale, name := range p.Names {
		if _, err := kernel.ParseLocale(rawLocale); err != nil {
			problemList.Add("names."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
		}
		if name == "" {
			problemList.Add("names."+rawLocale, "required", "The name cannot be empty.")
		}
	}

	if err := problemList.OrNil(); err != nil {
		return app.CategoryView{}, err
	}

	descriptions := p.Descriptions
	if descriptions == nil {
		descriptions = map[string]string{}
	}

	return app.CategoryView{
		ID:           id,
		Slug:         slug.String(),
		DisplayOrder: p.DisplayOrder,
		IsVisible:    p.IsVisible,
		Names:        p.Names,
		Descriptions: descriptions,
	}, nil
}

func (h *AdminHandlers) listCategories(w http.ResponseWriter, r *http.Request) {
	categories, err := h.service.ListCategories(r.Context(), nil, false)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, categories)
}

func (h *AdminHandlers) createCategory(w http.ResponseWriter, r *http.Request) {
	var payload categoryPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	category, err := payload.toView(uuid.Must(uuid.NewV7()))
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	if err := h.service.SaveCategory(r.Context(), category, true); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, category)
}

func (h *AdminHandlers) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload categoryPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	category, err := payload.toView(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	if err := h.service.SaveCategory(r.Context(), category, false); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, category)
}

func (h *AdminHandlers) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.DeleteCategory(r.Context(), id); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func toTechnologyView(technology domain.Technology) app.TechnologyView {
	return app.TechnologyView{
		ID:      technology.ID,
		Slug:    technology.Slug.String(),
		Name:    technology.Name,
		IconKey: technology.IconKey,
		Usage:   technology.Usage.String(),
	}
}
