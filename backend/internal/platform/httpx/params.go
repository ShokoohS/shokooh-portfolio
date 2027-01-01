package httpx

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

func QueryString(r *http.Request, name string) *string {
	value := strings.TrimSpace(r.URL.Query().Get(name))
	if value == "" {
		return nil
	}
	return &value
}

func QueryBool(r *http.Request, name string) (*bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, FieldProblem(name, "invalid_boolean", "The value must be true or false.")
	}
	return &parsed, nil
}

func QueryInt(r *http.Request, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, FieldProblem(name, "invalid_integer", "The value must be a whole number.")
	}
	return parsed, nil
}

type fieldProblem struct {
	field   string
	code    string
	message string
}

func (e fieldProblem) Error() string { return e.field + ": " + e.message }

func FieldProblem(field, code, message string) error {
	return fieldProblem{field: field, code: code, message: message}
}

func AsFieldError(err error) (FieldError, bool) {
	var problem fieldProblem
	if !errors.As(err, &problem) {
		return FieldError{}, false
	}
	return FieldError{Field: problem.field, Code: problem.code, Message: problem.message}, true
}
