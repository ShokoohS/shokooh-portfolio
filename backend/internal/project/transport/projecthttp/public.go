package projecthttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type PublicHandlers struct {
	service       *app.Service
	defaultLocale kernel.Locale
}

func NewPublicHandlers(service *app.Service, defaultLocale kernel.Locale) *PublicHandlers {
	return &PublicHandlers{service: service, defaultLocale: defaultLocale}
}

func (h *PublicHandlers) Routes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.list)
	r.Get("/{slug}", h.detail)
	return r
}

func (h *PublicHandlers) TaxonomyRoutes() (categories, technologies http.Handler) {
	categoryRouter := chi.NewRouter()
	categoryRouter.Get("/", h.categories)

	technologyRouter := chi.NewRouter()
	technologyRouter.Get("/", h.technologies)

	return categoryRouter, technologyRouter
}

func (h *PublicHandlers) resolveLocale(r *http.Request) (kernel.Locale, error) {
	raw := httpx.QueryString(r, "locale")
	if raw == nil {
		if header := r.Header.Get("Accept-Language"); header != "" {
			if locale, err := kernel.ParseLocale(firstLanguageTag(header)); err == nil {
				return locale, nil
			}
		}
		return h.defaultLocale, nil
	}
	return kernel.ParseLocale(*raw)
}

func firstLanguageTag(header string) string {
	for index := range len(header) {
		if header[index] == ',' || header[index] == ';' || header[index] == '-' {
			return header[:index]
		}
	}
	return header
}

func (h *PublicHandlers) list(w http.ResponseWriter, r *http.Request) {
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
	featured, err := httpx.QueryBool(r, "featured")
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	result, err := h.service.ListPublished(r.Context(), app.PublicQuery{
		Locale:         locale,
		CategorySlug:   httpx.QueryString(r, "category"),
		TechnologySlug: httpx.QueryString(r, "tech"),
		Featured:       featured,
		Page:           page,
		PerPage:        perPage,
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

func (h *PublicHandlers) detail(w http.ResponseWriter, r *http.Request) {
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

func (h *PublicHandlers) categories(w http.ResponseWriter, r *http.Request) {
	locale, err := h.resolveLocale(r)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	localeFilter := locale.String()

	categories, err := h.service.ListCategories(r.Context(), &localeFilter, true)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, categories)
}

func (h *PublicHandlers) technologies(w http.ResponseWriter, r *http.Request) {
	technologies, err := h.service.ListTechnologies(r.Context(), httpx.QueryString(r, "usage"), true)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, technologies)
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
