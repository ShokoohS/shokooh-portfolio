package httpx

import (
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

const CSRFHeaderName = "X-CSRF-Token"

var safeMethods = []string{http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace}

type CSRFConfig struct {
	Tokens         *security.CSRFTokens
	CookieName     string
	Secure         bool
	TTL            time.Duration
	AllowedOrigins []string
}

type CSRF struct {
	cfg CSRFConfig
}

func NewCSRF(cfg CSRFConfig) *CSRF {
	if cfg.TTL == 0 {
		cfg.TTL = 12 * time.Hour
	}
	return &CSRF{cfg: cfg}
}

func (c *CSRF) Issue(w http.ResponseWriter) (string, error) {
	token, err := c.cfg.Tokens.Issue()
	if err != nil {
		return "", err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     c.cfg.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(c.cfg.TTL.Seconds()),
		HttpOnly: false,
		Secure:   c.cfg.Secure,
		SameSite: http.SameSiteStrictMode,
	})

	return token, nil
}

func (c *CSRF) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.cfg.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: false,
		Secure:   c.cfg.Secure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (c *CSRF) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(safeMethods, r.Method) {
			next.ServeHTTP(w, r)
			return
		}

		if err := c.verifyOrigin(r); err != nil {
			c.reject(w, r, "origin_rejected", err.Error())
			return
		}

		cookie, err := r.Cookie(c.cfg.CookieName)
		if err != nil || cookie.Value == "" {
			c.reject(w, r, "cookie_missing", "The CSRF cookie is missing.")
			return
		}

		header := r.Header.Get(CSRFHeaderName)
		if header == "" {
			c.reject(w, r, "header_missing", "The "+CSRFHeaderName+" header is missing.")
			return
		}

		if !security.ConstantTimeEqualString(header, cookie.Value) {
			c.reject(w, r, "mismatch", "The CSRF header does not match the CSRF cookie.")
			return
		}

		if err := c.cfg.Tokens.Verify(header); err != nil {
			c.reject(w, r, "invalid", "The CSRF token is not valid.")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (c *CSRF) verifyOrigin(r *http.Request) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return nil
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return errInvalidOrigin
	}

	candidate := parsed.Scheme + "://" + parsed.Host
	if slices.Contains(c.cfg.AllowedOrigins, candidate) {
		return nil
	}
	if strings.EqualFold(parsed.Host, r.Host) {
		return nil
	}

	return errInvalidOrigin
}

func (c *CSRF) reject(w http.ResponseWriter, r *http.Request, code, detail string) {
	LoggerFrom(r.Context()).Warn("csrf rejection",
		slog.String("reason", code),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path))

	p := NewProblem("csrf", "CSRF validation failed", http.StatusForbidden)
	p.Detail = detail
	WriteProblem(w, r, p)
}
