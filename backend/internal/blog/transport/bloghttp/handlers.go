package bloghttp

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type ActorResolver func(r *http.Request) *uuid.UUID

type Handlers struct {
	service       *app.Service
	defaultLocale kernel.Locale
	actorOf       ActorResolver
}

func NewHandlers(service *app.Service, defaultLocale kernel.Locale, actorOf ActorResolver) *Handlers {
	if actorOf == nil {
		actorOf = func(*http.Request) *uuid.UUID { return nil }
	}
	return &Handlers{service: service, defaultLocale: defaultLocale, actorOf: actorOf}
}

func (h *Handlers) PublicRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/posts", h.listPublic)
	r.Get("/posts/{slug}", h.detail)
	r.Get("/categories", h.publicCategories)
	r.Get("/tags", h.publicTags)
	return r
}

func (h *Handlers) AdminPostRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listAdmin)
	r.Post("/", h.create)
	r.Get("/{id}", h.get)
	r.Put("/{id}", h.update)
	r.Delete("/{id}", h.remove)
	return r
}

func (h *Handlers) AdminCategoryRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.adminCategories)
	r.Post("/", h.createCategory)
	r.Put("/{id}", h.updateCategory)
	r.Delete("/{id}", h.deleteCategory)
	return r
}

func (h *Handlers) AdminTagRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.adminTags)
	r.Post("/", h.createTag)
	r.Delete("/{id}", h.deleteTag)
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

	result, err := h.service.ListPublished(r.Context(), app.PublicQuery{
		Locale:       locale,
		CategorySlug: httpx.QueryString(r, "category"),
		TagSlug:      httpx.QueryString(r, "tag"),
		Page:         page,
		PerPage:      perPage,
	})
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	httpx.WritePage(w, r, result.Items, httpx.Meta{
		Page:       result.Page,
		PerPage:    result.PerPage,
		Total:      result.Total,
		TotalPages: totalPages(result.Total, result.PerPage),
	})
}

func (h *Handlers) detail(w http.ResponseWriter, r *http.Request) {
	locale, err := h.resolveLocale(r)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	slug, err := kernel.NewSlug(chi.URLParam(r, "slug"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	detail, err := h.service.GetPublishedBySlug(r.Context(), locale, slug.String())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, detail)
}

func (h *Handlers) publicCategories(w http.ResponseWriter, r *http.Request) {
	locale, err := h.resolveLocale(r)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	value := locale.String()

	categories, err := h.service.ListCategories(r.Context(), &value, true)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, categories)
}

func (h *Handlers) publicTags(w http.ResponseWriter, r *http.Request) {
	tags, err := h.service.ListTags(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, tags)
}

type translationPayload struct {
	Slug           string          `json:"slug"`
	Title          string          `json:"title"`
	Excerpt        string          `json:"excerpt"`
	Content        json.RawMessage `json:"content"`
	SEOTitle       *string         `json:"seo_title"`
	SEODescription *string         `json:"seo_description"`
	OGMediaID      *string         `json:"og_media_id"`
	Status         string          `json:"status"`
	ScheduledFor   *string         `json:"scheduled_for"`
}

type postPayload struct {
	CategoryID   *string                       `json:"category_id"`
	CoverMediaID *string                       `json:"cover_media_id"`
	IsFeatured   bool                          `json:"is_featured"`
	TagIDs       []string                      `json:"tag_ids"`
	Translations map[string]translationPayload `json:"translations"`
}

func (p postPayload) toCommand(id uuid.UUID, actor *uuid.UUID) (app.SaveCommand, error) {
	var problemList kernel.ValidationErrors

	cmd := app.SaveCommand{
		ID:           id,
		IsFeatured:   p.IsFeatured,
		AuthorUserID: actor,
		ActorUserID:  actor,
	}

	cmd.CategoryID = parseOptionalUUID(&problemList, "category_id", p.CategoryID)
	cmd.CoverMediaID = parseOptionalUUID(&problemList, "cover_media_id", p.CoverMediaID)

	for _, raw := range p.TagIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			problemList.Add("tag_ids", "invalid_uuid", "One of the tag identifiers is not a valid UUID.")
			continue
		}
		cmd.TagIDs = append(cmd.TagIDs, parsed)
	}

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
			problemList.Add(field+".slug", "invalid_format", err.Error())
			continue
		}

		status, err := domain.ParseStatus(payload.Status)
		if err != nil {
			problemList.Add(field+".status", "unsupported",
				"The status must be one of: draft, scheduled, published, archived.")
			continue
		}

		input := app.TranslationInput{
			Locale:         locale,
			Slug:           slug,
			Title:          payload.Title,
			Excerpt:        payload.Excerpt,
			Content:        payload.Content,
			SEOTitle:       payload.SEOTitle,
			SEODescription: payload.SEODescription,
			Status:         status,
		}

		input.OGMediaID = parseOptionalUUID(&problemList, field+".og_media_id", payload.OGMediaID)

		if payload.ScheduledFor != nil && *payload.ScheduledFor != "" {
			scheduled, err := time.Parse(time.RFC3339, *payload.ScheduledFor)
			if err != nil {
				problemList.Add(field+".scheduled_for", "invalid_time",
					"The time must be an RFC 3339 timestamp.")
			} else {
				input.ScheduledFor = &scheduled
			}
		}

		cmd.Translations = append(cmd.Translations, input)
	}

	if err := problemList.OrNil(); err != nil {
		return app.SaveCommand{}, err
	}
	return cmd, nil
}

func parseOptionalUUID(problemList *kernel.ValidationErrors, field string, raw *string) *uuid.UUID {
	if raw == nil || *raw == "" {
		return nil
	}
	parsed, err := uuid.Parse(*raw)
	if err != nil {
		problemList.Add(field, "invalid_uuid", "The identifier is not a valid UUID.")
		return nil
	}
	return &parsed
}

func (h *Handlers) listAdmin(w http.ResponseWriter, r *http.Request) {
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

	views := make([]adminPostView, 0, len(result.Items))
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

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	post, err := h.service.GetForAdmin(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(post))
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var payload postPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(uuid.Nil, h.actorOf(r))
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	post, err := h.service.Create(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, toAdminView(post))
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload postPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	cmd, err := payload.toCommand(id, h.actorOf(r))
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	post, err := h.service.Update(r.Context(), cmd)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toAdminView(post))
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

func (h *Handlers) adminCategories(w http.ResponseWriter, r *http.Request) {
	categories, err := h.service.ListCategories(r.Context(), nil, false)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, categories)
}

type categoryPayload struct {
	DisplayOrder int                          `json:"display_order"`
	IsVisible    bool                         `json:"is_visible"`
	Translations map[string]categoryLocalised `json:"translations"`
}

type categoryLocalised struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (p categoryPayload) toView(id uuid.UUID) (app.CategoryView, error) {
	var problemList kernel.ValidationErrors

	view := app.CategoryView{
		ID:           id,
		DisplayOrder: p.DisplayOrder,
		IsVisible:    p.IsVisible,
		Slugs:        map[string]string{},
		Names:        map[string]string{},
		Descriptions: map[string]string{},
	}

	if len(p.Translations) == 0 {
		problemList.Add("translations", "required", "At least one translation is required.")
	}

	for rawLocale, entry := range p.Translations {
		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add("translations."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}
		slug, err := kernel.NewSlug(entry.Slug)
		if err != nil {
			problemList.Add("translations."+rawLocale+".slug", "invalid_format", err.Error())
			continue
		}
		if entry.Name == "" {
			problemList.Add("translations."+rawLocale+".name", "required", "The name cannot be empty.")
		}

		view.Slugs[locale.String()] = slug.String()
		view.Names[locale.String()] = entry.Name
		view.Descriptions[locale.String()] = entry.Description
	}

	if err := problemList.OrNil(); err != nil {
		return app.CategoryView{}, err
	}
	return view, nil
}

func (h *Handlers) createCategory(w http.ResponseWriter, r *http.Request) {
	h.saveCategory(w, r, uuid.Must(uuid.NewV7()), true)
}

func (h *Handlers) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	h.saveCategory(w, r, id, false)
}

func (h *Handlers) saveCategory(w http.ResponseWriter, r *http.Request, id uuid.UUID, isNew bool) {
	var payload categoryPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	view, err := payload.toView(id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	if err := h.service.SaveCategory(r.Context(), view, isNew); err != nil {
		problems.Write(w, r, err)
		return
	}

	status := http.StatusOK
	if isNew {
		status = http.StatusCreated
	}
	httpx.WriteData(w, r, status, view)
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

func (h *Handlers) adminTags(w http.ResponseWriter, r *http.Request) {
	tags, err := h.service.ListTags(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, tags)
}

type tagPayload struct {
	Slug  string            `json:"slug"`
	Names map[string]string `json:"names"`
}

func (h *Handlers) createTag(w http.ResponseWriter, r *http.Request) {
	var payload tagPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	var problemList kernel.ValidationErrors

	slug, err := kernel.NewSlug(payload.Slug)
	if err != nil {
		problemList.Add("slug", "invalid_format", err.Error())
	}
	if len(payload.Names) == 0 {
		problemList.Add("names", "required", "At least one localised name is required.")
	}
	for rawLocale := range payload.Names {
		if _, err := kernel.ParseLocale(rawLocale); err != nil {
			problemList.Add("names."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
		}
	}

	if err := problemList.OrNil(); err != nil {
		problems.Write(w, r, err)
		return
	}

	tag := app.TagDetail{ID: uuid.Must(uuid.NewV7()), Slug: slug.String(), Names: payload.Names}
	if err := h.service.SaveTag(r.Context(), tag); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, tag)
}

func (h *Handlers) deleteTag(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}
	if err := h.service.DeleteTag(r.Context(), id); err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.NoContent(w)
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
