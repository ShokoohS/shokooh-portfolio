package identityhttp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

type Service interface {
	Authenticator
	Login(ctx context.Context, cmd app.LoginCommand) (app.LoginResult, error)
	Logout(ctx context.Context, token string, principal domain.Principal) error
	ChangePassword(ctx context.Context, principal domain.Principal, cmd app.ChangePasswordCommand) error
}

type CookieConfig struct {
	Name     string
	Secure   bool
	MaxAge   time.Duration
	SameSite http.SameSite
}

type Handlers struct {
	service Service
	cookie  CookieConfig
	csrf    *httpx.CSRF
	guard   *Guard
}

func NewHandlers(service Service, cookie CookieConfig, csrf *httpx.CSRF, guard *Guard) *Handlers {
	if cookie.SameSite == 0 {
		cookie.SameSite = http.SameSiteStrictMode
	}
	return &Handlers{service: service, cookie: cookie, csrf: csrf, guard: guard}
}

func (h *Handlers) Routes() http.Handler {
	r := chi.NewRouter()

	r.Group(func(public chi.Router) {
		public.Use(httpx.NoStore)
		public.Post("/login", h.login)
	})

	r.Group(func(private chi.Router) {
		private.Use(httpx.NoStore)
		private.Use(h.guard.RequireSession)
		private.Use(h.csrf.Protect)
		private.Post("/logout", h.logout)
		private.Post("/password", h.changePassword)
	})

	r.Group(func(private chi.Router) {
		private.Use(httpx.NoStore)
		private.Use(h.guard.RequireSession)
		private.Get("/me", h.me)
	})

	return r
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type principalResponse struct {
	UserID      string   `json:"user_id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

type loginResponse struct {
	User      principalResponse `json:"user"`
	CSRFToken string            `json:"csrf_token"`
	ExpiresAt time.Time         `json:"expires_at"`
}

func (h *Handlers) login(w http.ResponseWriter, r *http.Request) {
	var body loginRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	var problems []httpx.FieldError
	if body.Email == "" {
		problems = append(problems, httpx.FieldError{Field: "email", Code: "required", Message: "An email address is required."})
	}
	if body.Password == "" {
		problems = append(problems, httpx.FieldError{Field: "password", Code: "required", Message: "A password is required."})
	}
	if len(problems) > 0 {
		httpx.ValidationFailed(w, r, problems)
		return
	}

	result, err := h.service.Login(r.Context(), app.LoginCommand{
		Email:     body.Email,
		Password:  body.Password,
		ClientIP:  httpx.ClientIPFrom(r.Context()),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.writeLoginError(w, r, err)
		return
	}

	h.setSessionCookie(w, result.Token)

	csrfToken, err := h.csrf.Issue(w)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	httpx.WriteData(w, r, http.StatusOK, loginResponse{
		User:      toPrincipalResponse(result.Principal),
		CSRFToken: csrfToken,
		ExpiresAt: result.ExpiresAt,
	})
}

func (h *Handlers) writeLoginError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, app.ErrRateLimited):
		httpx.TooManyRequests(w, r, 60)
	case errors.Is(err, domain.ErrInvalidCredentials):
		p := httpx.NewProblem("invalid-credentials", "Invalid email or password", http.StatusUnauthorized)
		p.Detail = "The email address or password is incorrect."
		httpx.WriteProblem(w, r, p)
	default:
		httpx.Internal(w, r, err)
	}
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	principal, found := PrincipalFrom(r.Context())
	if !found {
		httpx.Unauthorized(w, r)
		return
	}

	cookie, err := r.Cookie(h.cookie.Name)
	if err != nil {
		httpx.Unauthorized(w, r)
		return
	}

	if err := h.service.Logout(r.Context(), cookie.Value, principal); err != nil {
		httpx.Internal(w, r, err)
		return
	}

	h.clearSessionCookie(w)
	h.csrf.Clear(w)
	httpx.NoContent(w)
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	principal, found := PrincipalFrom(r.Context())
	if !found {
		httpx.Unauthorized(w, r)
		return
	}
	httpx.WriteData(w, r, http.StatusOK, toPrincipalResponse(principal))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (h *Handlers) changePassword(w http.ResponseWriter, r *http.Request) {
	principal, found := PrincipalFrom(r.Context())
	if !found {
		httpx.Unauthorized(w, r)
		return
	}

	var body changePasswordRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteDecodeError(w, r, err)
		return
	}

	err := h.service.ChangePassword(r.Context(), principal, app.ChangePasswordCommand{
		Current:  body.CurrentPassword,
		Next:     body.NewPassword,
		ClientIP: httpx.ClientIPFrom(r.Context()),
	})
	if err != nil {
		h.writeChangePasswordError(w, r, err)
		return
	}

	h.clearSessionCookie(w)
	h.csrf.Clear(w)
	httpx.NoContent(w)
}

func (h *Handlers) writeChangePasswordError(w http.ResponseWriter, r *http.Request, err error) {
	var validation domain.ValidationErrors
	if errors.As(err, &validation) {
		httpx.ValidationFailed(w, r, toFieldErrors(validation))
		return
	}

	var single domain.ValidationError
	if errors.As(err, &single) {
		httpx.ValidationFailed(w, r, toFieldErrors(domain.ValidationErrors{single}))
		return
	}

	switch {
	case errors.Is(err, domain.ErrInvalidCredentials):
		p := httpx.NewProblem("invalid-credentials", "Current password is incorrect", http.StatusUnauthorized)
		httpx.WriteProblem(w, r, p)
	case errors.Is(err, domain.ErrPasswordReused):
		httpx.ValidationFailed(w, r, []httpx.FieldError{{
			Field:   "new_password",
			Code:    "reused",
			Message: "The new password must differ from the current one.",
		}})
	default:
		httpx.Internal(w, r, err)
	}
}

func (h *Handlers) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    token,
		Path:     "/",
		MaxAge:   int(h.cookie.MaxAge.Seconds()),
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: h.cookie.SameSite,
	})
}

func (h *Handlers) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: h.cookie.SameSite,
	})
}

func toPrincipalResponse(principal domain.Principal) principalResponse {
	permissions := principal.Role.Permissions()
	names := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		names = append(names, string(permission))
	}

	return principalResponse{
		UserID:      principal.UserID.String(),
		Email:       principal.Email,
		DisplayName: principal.DisplayName,
		Role:        principal.Role.String(),
		Permissions: names,
	}
}

func toFieldErrors(problems domain.ValidationErrors) []httpx.FieldError {
	fields := make([]httpx.FieldError, 0, len(problems))
	for _, problem := range problems {
		fields = append(fields, httpx.FieldError{
			Field:   problem.Field,
			Code:    problem.Code,
			Message: problem.Message,
		})
	}
	return fields
}
