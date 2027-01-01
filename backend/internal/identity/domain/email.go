package domain

import (
	"net/mail"
	"strings"
)

const maxEmailLength = 254

type Email struct {
	value string
}

func NewEmail(raw string) (Email, error) {
	normalised := strings.ToLower(strings.TrimSpace(raw))

	if normalised == "" {
		return Email{}, ValidationError{Field: "email", Code: "required", Message: "an email address is required"}
	}
	if len(normalised) > maxEmailLength {
		return Email{}, ValidationError{Field: "email", Code: "too_long", Message: "the email address is too long"}
	}

	parsed, err := mail.ParseAddress(normalised)
	if err != nil || parsed.Address != normalised {
		return Email{}, ValidationError{Field: "email", Code: "invalid_format", Message: "the email address is not valid"}
	}

	return Email{value: normalised}, nil
}

func (e Email) String() string { return e.value }

func (e Email) IsZero() bool { return e.value == "" }
