package skillhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/domain"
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

func (h *Handlers) AdminCategoryRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listCategories)
	r.Post("/", h.createCategory)
	r.Put("/{id}", h.updateCategory)
	r.Delete("/{id}", h.deleteCategory)
	return r
}

func (h *Handlers) AdminSkillRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listSkills)
	r.Post("/", h.createSkill)
	r.Put("/{id}", h.updateSkill)
	r.Delete("/{id}", h.deleteSkill)
	return r
}

func (h *Handlers) listPublic(w http.ResponseWriter, r *http.Request) {
	locale := h.defaultLocale
	if raw := httpx.QueryString(r, "locale"); raw != nil {
		parsed, err := kernel.ParseLocale(*raw)
		if err != nil {
			problems.Write(w, r, err)
			return
		}
		locale = parsed
	}

	categories, err := h.service.ListForLocale(r.Context(), locale, true)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, categories)
}

type translationPayload struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type categoryPayload struct {
	Slug         string                        `json:"slug"`
	DisplayOrder int                           `json:"display_order"`
	IsVisible    bool                          `json:"is_visible"`
	Translations map[string]translationPayload `json:"translations"`
}

func (p categoryPayload) toDomain(id uuid.UUID) (domain.Category, error) {
	var problemList kernel.ValidationErrors

	slug, err := kernel.NewSlug(p.Slug)
	if err != nil {
		problemList.Add("slug", "invalid_format",
			"The slug may contain letters, digits and single hyphens; spaces, punctuation and URL separators are not allowed.")
	}

	category := domain.Category{
		ID:           id,
		Slug:         slug,
		DisplayOrder: p.DisplayOrder,
		IsVisible:    p.IsVisible,
	}

	for rawLocale, payload := range p.Translations {
		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add("translations."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}
		category.Translations = append(category.Translations, domain.Translation{
			Locale: locale,
			Name:   payload.Name,
		})
	}

	if err := problemList.OrNil(); err != nil {
		return domain.Category{}, err
	}
	return category, nil
}

type skillPayload struct {
	CategoryID       string                        `json:"category_id"`
	TechnologyID     *string                       `json:"technology_id"`
	ProficiencyLabel *string                       `json:"proficiency_label"`
	DisplayOrder     int                           `json:"display_order"`
	IsVisible        bool                          `json:"is_visible"`
	Translations     map[string]translationPayload `json:"translations"`
}

func (p skillPayload) toDomain(id uuid.UUID) (domain.Skill, error) {
	var problemList kernel.ValidationErrors

	skill := domain.Skill{
		ID:           id,
		DisplayOrder: p.DisplayOrder,
		IsVisible:    p.IsVisible,
	}

	categoryID, err := uuid.Parse(p.CategoryID)
	if err != nil {
		problemList.Add("category_id", "invalid_uuid", "The category id is not a valid UUID.")
	} else {
		skill.CategoryID = categoryID
	}

	if p.TechnologyID != nil && *p.TechnologyID != "" {
		technologyID, err := uuid.Parse(*p.TechnologyID)
		if err != nil {
			problemList.Add("technology_id", "invalid_uuid", "The technology id is not a valid UUID.")
		} else {
			skill.TechnologyID = &technologyID
		}
	}

	if p.ProficiencyLabel != nil && *p.ProficiencyLabel != "" {
		label, err := domain.ParseProficiencyLabel(*p.ProficiencyLabel)
		if err != nil {
			problemList.Add("proficiency_label", "unsupported",
				"The proficiency label must be one of: professional, working, exploring.")
		} else {
			skill.ProficiencyLabel = &label
		}
	}

	for rawLocale, payload := range p.Translations {
		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add("translations."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}
		skill.Translations = append(skill.Translations, domain.Translation{
			Locale:      locale,
			Name:        payload.Name,
			Description: payload.Description,
		})
	}

	if err := problemList.OrNil(); err != nil {
		return domain.Skill{}, err
	}
	return skill, nil
}

func (h *Handlers) listCategories(w http.ResponseWriter, r *http.Request) {
	categories, err := h.service.ListCategoriesForAdmin(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toCategoryViews(categories))
}

func (h *Handlers) createCategory(w http.ResponseWriter, r *http.Request) {
	var payload categoryPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	category, err := payload.toDomain(uuid.Must(uuid.NewV7()))
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	if err := h.service.SaveCategory(r.Context(), category, true); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toCategoryView(category))
}

func (h *Handlers) updateCategory(w http.ResponseWriter, r *http.Request) {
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

	category, err := payload.toDomain(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	if err := h.service.SaveCategory(r.Context(), category, false); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toCategoryView(category))
}

func (h *Handlers) deleteCategory(w http.ResponseWriter, r *http.Request) {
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

func (h *Handlers) listSkills(w http.ResponseWriter, r *http.Request) {
	skills, err := h.service.ListSkillsForAdmin(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toSkillViews(skills))
}

func (h *Handlers) createSkill(w http.ResponseWriter, r *http.Request) {
	var payload skillPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	skill, err := payload.toDomain(uuid.Must(uuid.NewV7()))
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	if err := h.service.SaveSkill(r.Context(), skill, true); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toSkillView(skill))
}

func (h *Handlers) updateSkill(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload skillPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	skill, err := payload.toDomain(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	if err := h.service.SaveSkill(r.Context(), skill, false); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toSkillView(skill))
}

func (h *Handlers) deleteSkill(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.DeleteSkill(r.Context(), id); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
}
