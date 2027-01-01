package domain

import "errors"

var (
	ErrInvalidCredentials = errors.New("identity: invalid email or password")
	ErrAccountInactive    = errors.New("identity: account is not active")
	ErrUserNotFound       = errors.New("identity: user not found")
	ErrUserAlreadyExists  = errors.New("identity: a user with that email already exists")
	ErrSessionNotFound    = errors.New("identity: session not found or expired")
	ErrPasswordReused     = errors.New("identity: the new password must differ from the current one")
)

type ValidationError struct {
	Field   string
	Code    string
	Message string
}

func (e ValidationError) Error() string { return e.Field + ": " + e.Message }

type ValidationErrors []ValidationError

func (e ValidationErrors) Error() string {
	if len(e) == 0 {
		return "identity: validation failed"
	}
	message := "identity: validation failed"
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
