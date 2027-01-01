package identityhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

type contextKey int

const principalKey contextKey = iota

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (domain.Principal, error)
}

type Guard struct {
	auth       Authenticator
	cookieName string
}

func NewGuard(auth Authenticator, cookieName string) *Guard {
	return &Guard{auth: auth, cookieName: cookieName}
}

func (g *Guard) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(g.cookieName)
		if err != nil || cookie.Value == "" {
			httpx.Unauthorized(w, r)
			return
		}

		principal, err := g.auth.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, domain.ErrSessionNotFound) || errors.Is(err, domain.ErrAccountInactive) {
				httpx.Unauthorized(w, r)
				return
			}
			httpx.Internal(w, r, err)
			return
		}

		ctx := context.WithValue(r.Context(), principalKey, principal)
		ctx = context.WithValue(ctx, httpx.LoggerContextKey(), httpx.LoggerFrom(r.Context()).With(
			slog.String("user_id", principal.UserID.String()),
			slog.String("session_id", principal.SessionID.String()),
		))

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func RequirePermission(permission domain.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, found := PrincipalFrom(r.Context())
			if !found {
				httpx.Unauthorized(w, r)
				return
			}
			if !principal.Grants(permission) {
				httpx.LoggerFrom(r.Context()).Warn("permission denied",
					slog.String("permission", string(permission)),
					slog.String("role", principal.Role.String()))
				httpx.Forbidden(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func PrincipalFrom(ctx context.Context) (domain.Principal, bool) {
	principal, found := ctx.Value(principalKey).(domain.Principal)
	return principal, found
}
