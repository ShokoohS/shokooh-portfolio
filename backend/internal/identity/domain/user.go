package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const maxDisplayNameLength = 120

type User struct {
	ID           uuid.UUID
	Email        Email
	PasswordHash string
	DisplayName  string
	Role         Role
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
}

func NewUser(id uuid.UUID, email Email, passwordHash, displayName string, role Role) (User, error) {
	name, err := normaliseDisplayName(displayName)
	if err != nil {
		return User{}, err
	}
	if passwordHash == "" {
		return User{}, ValidationError{
			Field:   "password",
			Code:    "required",
			Message: "a password hash is required",
		}
	}

	return User{
		ID:           id,
		Email:        email,
		PasswordHash: passwordHash,
		DisplayName:  name,
		Role:         role,
		IsActive:     true,
	}, nil
}

func normaliseDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)

	if name == "" {
		return "", ValidationError{
			Field:   "display_name",
			Code:    "required",
			Message: "a display name is required",
		}
	}
	if utf8.RuneCountInString(name) > maxDisplayNameLength {
		return "", ValidationError{
			Field:   "display_name",
			Code:    "too_long",
			Message: "the display name is too long",
		}
	}
	return name, nil
}

func (u User) CanSignIn() error {
	if !u.IsActive {
		return ErrAccountInactive
	}
	return nil
}

func (u User) Grants(permission Permission) bool {
	return u.IsActive && u.Role.Grants(permission)
}
