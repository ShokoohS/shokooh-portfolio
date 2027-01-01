package domain

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type TechnologyUsage string

const (
	UsageProfessional TechnologyUsage = "professional"
	UsagePortfolio    TechnologyUsage = "portfolio"
	UsageLearning     TechnologyUsage = "learning"
)

var technologyUsages = []TechnologyUsage{UsageProfessional, UsagePortfolio, UsageLearning}

func ParseTechnologyUsage(raw string) (TechnologyUsage, error) {
	candidate := TechnologyUsage(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(technologyUsages, candidate) {
		return "", kernel.ValidationError{
			Field:   "usage_context",
			Code:    "unsupported",
			Message: "the usage context must be one of: professional, portfolio, learning",
		}
	}
	return candidate, nil
}

func (u TechnologyUsage) String() string { return string(u) }

type Technology struct {
	ID           uuid.UUID
	Slug         kernel.Slug
	Name         string
	IconKey      *string
	Usage        TechnologyUsage
	DisplayOrder int
	IsVisible    bool
}

func NewTechnology(id uuid.UUID, slug kernel.Slug, name string, iconKey *string, usage TechnologyUsage, displayOrder int, isVisible bool) (Technology, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Technology{}, kernel.ValidationError{
			Field:   "name",
			Code:    "required",
			Message: "a technology name is required",
		}
	}
	if len(trimmed) > 120 {
		return Technology{}, kernel.ValidationError{
			Field:   "name",
			Code:    "too_long",
			Message: "the technology name is too long",
		}
	}

	return Technology{
		ID:           id,
		Slug:         slug,
		Name:         trimmed,
		IconKey:      iconKey,
		Usage:        usage,
		DisplayOrder: displayOrder,
		IsVisible:    isVisible,
	}, nil
}
