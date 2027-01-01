package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

const (
	problemContentType = "application/problem+json"
	problemBaseURI     = "https://github.com/ShokoohS/shokooh-portfolio/blob/main/docs/api/errors.md#"
)

type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Problem struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	TraceID  string       `json:"traceId,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
}

func NewProblem(code, title string, status int) *Problem {
	return &Problem{Type: problemBaseURI + code, Title: title, Status: status}
}

func WriteProblem(w http.ResponseWriter, r *http.Request, p *Problem) {
	p.Instance = r.URL.Path
	p.TraceID = RequestIDFrom(r.Context())

	w.Header().Set("Content-Type", problemContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)

	if err := json.NewEncoder(w).Encode(p); err != nil {
		LoggerFrom(r.Context()).Error("writing problem response failed",
			slog.String("error", err.Error()))
	}
}

func BadRequest(w http.ResponseWriter, r *http.Request, detail string) {
	p := NewProblem("bad-request", "Malformed request", http.StatusBadRequest)
	p.Detail = detail
	WriteProblem(w, r, p)
}

func ValidationFailed(w http.ResponseWriter, r *http.Request, fields []FieldError) {
	p := NewProblem("validation", "Validation failed", http.StatusUnprocessableEntity)
	p.Detail = "One or more fields are invalid."
	p.Errors = fields
	WriteProblem(w, r, p)
}

func Unauthorized(w http.ResponseWriter, r *http.Request) {
	p := NewProblem("unauthorized", "Authentication required", http.StatusUnauthorized)
	WriteProblem(w, r, p)
}

func Forbidden(w http.ResponseWriter, r *http.Request) {
	p := NewProblem("forbidden", "Insufficient permissions", http.StatusForbidden)
	WriteProblem(w, r, p)
}

func NotFound(w http.ResponseWriter, r *http.Request) {
	p := NewProblem("not-found", "Resource not found", http.StatusNotFound)
	WriteProblem(w, r, p)
}

func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	p := NewProblem("method-not-allowed", "Method not allowed", http.StatusMethodNotAllowed)
	WriteProblem(w, r, p)
}

func TooManyRequests(w http.ResponseWriter, r *http.Request, retryAfterSeconds int) {
	if retryAfterSeconds > 0 {
		w.Header().Set("Retry-After", itoa(retryAfterSeconds))
	}
	p := NewProblem("rate-limited", "Too many requests", http.StatusTooManyRequests)
	p.Detail = "Slow down and try again shortly."
	WriteProblem(w, r, p)
}

func Internal(w http.ResponseWriter, r *http.Request, err error) {
	LoggerFrom(r.Context()).Error("unhandled request failure",
		slog.String("error", err.Error()),
		slog.String("path", r.URL.Path))

	p := NewProblem("internal", "Internal server error", http.StatusInternalServerError)
	p.Detail = "The request could not be completed. Quote the traceId when reporting this."
	WriteProblem(w, r, p)
}

var errInvalidOrigin = errors.New("the request origin is not allowed")
