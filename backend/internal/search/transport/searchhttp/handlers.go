package searchhttp

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

type Handlers struct {
	service       *app.Service
	defaultLocale kernel.Locale
}

func NewHandlers(service *app.Service, defaultLocale kernel.Locale) *Handlers {
	return &Handlers{service: service, defaultLocale: defaultLocale}
}

func (h *Handlers) Routes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.search)
	return r
}

func (h *Handlers) search(w http.ResponseWriter, r *http.Request) {
	locale := h.defaultLocale
	if raw := httpx.QueryString(r, "locale"); raw != nil {
		parsed, err := kernel.ParseLocale(*raw)
		if err != nil {
			problems.Write(w, r, err)
			return
		}
		locale = parsed
	}

	term := httpx.QueryString(r, "q")
	if term == nil {
		problems.Write(w, r, kernel.ValidationError{
			Field: "q", Code: "required", Message: "a search term is required",
		})
		return
	}

	kind := ""
	if raw := httpx.QueryString(r, "type"); raw != nil {
		if *raw != "project" && *raw != "post" {
			problems.Write(w, r, kernel.ValidationError{
				Field: "type", Code: "unsupported", Message: "the type must be project or post",
			})
			return
		}
		kind = *raw
	}

	limit, err := httpx.QueryInt(r, "limit", app.DefaultLimit)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	results, err := h.service.Search(r.Context(), app.Query{
		Raw:    *term,
		Locale: locale,
		Kind:   kind,
		Limit:  limit,
	})
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	httpx.WriteData(w, r, http.StatusOK, results)
}
