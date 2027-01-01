package kernel

import "errors"

var (
	ErrNotFound      = errors.New("kernel: resource not found")
	ErrAlreadyExists = errors.New("kernel: resource already exists")
	ErrConflict      = errors.New("kernel: the resource changed since it was read")
)

type ValidationError struct {
	Field   string
	Code    string
	Message string
}

func (e ValidationError) Error() string { return e.Field + ": " + e.Message }

type ValidationErrors []ValidationError

func (e ValidationErrors) Error() string {
	message := "validation failed"
	for _, item := range e {
		message += "; " + item.Error()
	}
	return message
}

func (e ValidationErrors) OrNil() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

func (e *ValidationErrors) Add(field, code, message string) {
	*e = append(*e, ValidationError{Field: field, Code: code, Message: message})
}

func (e *ValidationErrors) Addf(prefix string, nested ValidationErrors) {
	for _, item := range nested {
		*e = append(*e, ValidationError{
			Field:   prefix + "." + item.Field,
			Code:    item.Code,
			Message: item.Message,
		})
	}
}
