package mediahttp

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/transport/problems"
)

const multipartMemoryLimit = 8 << 20

type PrincipalResolver func(r *http.Request) *uuid.UUID

type Handlers struct {
	service       *app.Service
	defaultLocale kernel.Locale
	maxUpload     int64
	principalOf   PrincipalResolver
}

func NewHandlers(service *app.Service, defaultLocale kernel.Locale, maxUpload int64, principalOf PrincipalResolver) *Handlers {
	return &Handlers{
		service:       service,
		defaultLocale: defaultLocale,
		maxUpload:     maxUpload,
		principalOf:   principalOf,
	}
}

func (h *Handlers) AdminRoutes() http.Handler {
	r := chi.NewRouter()
	r.Post("/upload", h.upload)
	r.Get("/", h.list)
	r.Get("/{id}", h.get)
	r.Patch("/{id}", h.updateMetadata)
	r.Delete("/{id}", h.remove)
	return r
}

func (h *Handlers) AdminResumeRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.listResumes)
	r.Post("/", h.publishResume)
	return r
}

func (h *Handlers) PublicMediaRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/{id}", h.stream)
	return r
}

func (h *Handlers) stream(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	asset, err := h.service.ByID(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	object, err := h.service.Open(r.Context(), asset.StorageKey)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	defer func() { _ = object.Body.Close() }()

	w.Header().Set("Content-Type", asset.MIMEType)
	w.Header().Set("Content-Length", strconv.FormatInt(asset.SizeBytes, 10))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("ETag", `"`+asset.Checksum+`"`)

	if match := r.Header.Get("If-None-Match"); match != "" && match == `"`+asset.Checksum+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, object.Body); err != nil {
		httpx.LoggerFrom(r.Context()).Warn("streaming a media object failed")
	}
}

func (h *Handlers) PublicResumeRoutes() http.Handler {
	r := chi.NewRouter()
	r.Get("/", h.downloadResume)
	return r
}

func (h *Handlers) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxUpload+(1<<20))

	if err := r.ParseMultipartForm(multipartMemoryLimit); err != nil {
		httpx.BadRequest(w, r, "The request must be a multipart form containing a 'file' part.")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.BadRequest(w, r, "The request is missing the 'file' part.")
		return
	}
	defer func() { _ = file.Close() }()

	cmd := app.UploadCommand{
		Filename:    header.Filename,
		ContentType: header.Header.Get("Content-Type"),
		Body:        file,
		UploadedBy:  h.principalOf(r),
	}

	if raw := r.FormValue("kind"); raw != "" {
		kind, err := domain.ParseKind(raw)
		if err != nil {
			problems.Write(w, r, err)
			return
		}
		cmd.Kind = &kind
	}

	asset, err := h.service.Upload(r.Context(), cmd)
	if err != nil {
		h.writeUploadError(w, r, err)
		return
	}

	httpx.WriteData(w, r, http.StatusCreated, asset)
}

func (h *Handlers) writeUploadError(w http.ResponseWriter, r *http.Request, err error) {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		p := httpx.NewProblem("payload-too-large", "File too large", http.StatusRequestEntityTooLarge)
		p.Detail = "The upload exceeds the configured size limit."
		httpx.WriteProblem(w, r, p)
		return
	}
	problems.Write(w, r, err)
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.QueryInt(r, "page", 1)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	perPage, err := httpx.QueryInt(r, "per_page", 24)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	assets, total, err := h.service.List(r.Context(), httpx.QueryString(r, "kind"), page, perPage)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	httpx.WritePage(w, r, assets, httpx.Meta{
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

	asset, err := h.service.ByID(r.Context(), id)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, asset)
}

type metadataPayload struct {
	Translations map[string]struct {
		AltText string `json:"alt_text"`
		Caption string `json:"caption"`
	} `json:"translations"`
}

func (h *Handlers) updateMetadata(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.NotFound(w, r)
		return
	}

	var payload metadataPayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	var problemList kernel.ValidationErrors
	translations := make([]domain.Translation, 0, len(payload.Translations))

	for rawLocale, entry := range payload.Translations {
		locale, err := kernel.ParseLocale(rawLocale)
		if err != nil {
			problemList.Add("translations."+rawLocale, "unsupported_locale", "The locale must be one of: en, fa.")
			continue
		}
		translations = append(translations, domain.Translation{
			Locale:  locale,
			AltText: entry.AltText,
			Caption: entry.Caption,
		})
	}

	if err := problemList.OrNil(); err != nil {
		problems.Write(w, r, err)
		return
	}

	asset, err := h.service.UpdateMetadata(r.Context(), id, translations)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, asset)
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

type resumePayload struct {
	MediaID string `json:"media_id"`
	Locale  string `json:"locale"`
}

func (h *Handlers) publishResume(w http.ResponseWriter, r *http.Request) {
	var payload resumePayload
	if err := httpx.DecodeJSON(w, r, &payload); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	var problemList kernel.ValidationErrors

	mediaID, err := uuid.Parse(payload.MediaID)
	if err != nil {
		problemList.Add("media_id", "invalid_uuid", "The media id is not a valid UUID.")
	}

	locale := h.defaultLocale
	if payload.Locale != "" {
		parsed, err := kernel.ParseLocale(payload.Locale)
		if err != nil {
			problemList.Add("locale", "unsupported_locale", "The locale must be one of: en, fa.")
		} else {
			locale = parsed
		}
	}

	if err := problemList.OrNil(); err != nil {
		problems.Write(w, r, err)
		return
	}

	resume, err := h.service.PublishResume(r.Context(), mediaID, locale)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusCreated, resume)
}

func (h *Handlers) listResumes(w http.ResponseWriter, r *http.Request) {
	resumes, err := h.service.ListResumes(r.Context())
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, resumes)
}

func (h *Handlers) downloadResume(w http.ResponseWriter, r *http.Request) {
	locale := h.defaultLocale
	if raw := httpx.QueryString(r, "locale"); raw != nil {
		parsed, err := kernel.ParseLocale(*raw)
		if err != nil {
			problems.Write(w, r, err)
			return
		}
		locale = parsed
	}

	resume, err := h.service.CurrentResume(r.Context(), locale)
	if err != nil {
		problems.Write(w, r, err)
		return
	}

	object, err := h.service.Open(r.Context(), resume.Asset.StorageKey)
	if err != nil {
		problems.Write(w, r, err)
		return
	}
	defer func() { _ = object.Body.Close() }()

	filename := resume.Asset.OriginalFilename
	disposition := mime.FormatMediaType("inline", map[string]string{"filename": filename})

	w.Header().Set("Content-Type", resume.Asset.MIMEType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.FormatInt(resume.Asset.SizeBytes, 10))
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, object.Body); err != nil {
		httpx.LoggerFrom(r.Context()).Warn("streaming the resume failed")
	}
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
