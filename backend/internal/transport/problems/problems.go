package problems

import (
	"errors"
	"net/http"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

func Write(w http.ResponseWriter, r *http.Request, err error) {
	var validation kernel.ValidationErrors
	if errors.As(err, &validation) {
		httpx.ValidationFailed(w, r, toFieldErrors(validation))
		return
	}

	var single kernel.ValidationError
	if errors.As(err, &single) {
		httpx.ValidationFailed(w, r, toFieldErrors(kernel.ValidationErrors{single}))
		return
	}

	if fieldError, ok := httpx.AsFieldError(err); ok {
		httpx.ValidationFailed(w, r, []httpx.FieldError{fieldError})
		return
	}

	switch {
	case errors.Is(err, kernel.ErrNotFound):
		httpx.NotFound(w, r)
	case errors.Is(err, kernel.ErrAlreadyExists):
		p := httpx.NewProblem("conflict", "Resource already exists", http.StatusConflict)
		p.Detail = "Another record already uses one of these unique values."
		httpx.WriteProblem(w, r, p)
	case errors.Is(err, kernel.ErrConflict):
		p := httpx.NewProblem("conflict", "Concurrent modification", http.StatusConflict)
		p.Detail = "The resource changed since it was read. Reload and try again."
		httpx.WriteProblem(w, r, p)
	default:
		httpx.Internal(w, r, err)
	}
}

func toFieldErrors(problems kernel.ValidationErrors) []httpx.FieldError {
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
