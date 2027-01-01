package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MinPasswordLength = 12
	MaxPasswordLength = 256
)

type Password struct {
	value string
}

func NewPassword(raw string) (Password, error) {
	var problems ValidationErrors

	if utf8.RuneCountInString(raw) < MinPasswordLength {
		problems = append(problems, ValidationError{
			Field:   "password",
			Code:    "too_short",
			Message: "the password must be at least 12 characters long",
		})
	}

	if utf8.RuneCountInString(raw) > MaxPasswordLength {
		problems = append(problems, ValidationError{
			Field:   "password",
			Code:    "too_long",
			Message: "the password must be at most 256 characters long",
		})
	}

	if strings.TrimSpace(raw) == "" {
		problems = append(problems, ValidationError{
			Field:   "password",
			Code:    "blank",
			Message: "the password must contain more than whitespace",
		})
	}

	if variety(raw) < 2 {
		problems = append(problems, ValidationError{
			Field:   "password",
			Code:    "not_varied",
			Message: "the password must combine at least two of: letters, digits, symbols",
		})
	}

	if err := problems.OrNil(); err != nil {
		return Password{}, err
	}
	return Password{value: raw}, nil
}

func variety(raw string) int {
	var hasLetter, hasDigit, hasSymbol bool

	for _, r := range raw {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSymbol = true
		}
	}

	count := 0
	for _, present := range []bool{hasLetter, hasDigit, hasSymbol} {
		if present {
			count++
		}
	}
	return count
}

func (p Password) Expose() string { return p.value }

func (p Password) String() string { return "[redacted]" }

func (p Password) GoString() string { return "domain.Password{[redacted]}" }
