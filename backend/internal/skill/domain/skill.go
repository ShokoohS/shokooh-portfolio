package domain

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type ProficiencyLabel string

const (
	ProficiencyProfessional ProficiencyLabel = "professional"
	ProficiencyWorking      ProficiencyLabel = "working"
	ProficiencyExploring    ProficiencyLabel = "exploring"
)

var proficiencyLabels = []ProficiencyLabel{
	ProficiencyProfessional, ProficiencyWorking, ProficiencyExploring,
}

func ParseProficiencyLabel(raw string) (ProficiencyLabel, error) {
	candidate := ProficiencyLabel(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(proficiencyLabels, candidate) {
		return "", kernel.ValidationError{
			Field:   "proficiency_label",
			Code:    "unsupported",
			Message: "the proficiency label must be one of: professional, working, exploring",
		}
	}
	return candidate, nil
}

func (p ProficiencyLabel) String() string { return string(p) }

type Translation struct {
	Locale      kernel.Locale
	Name        string
	Description string
}

type Category struct {
	ID           uuid.UUID
	Slug         kernel.Slug
	DisplayOrder int
	IsVisible    bool
	Translations []Translation
}

type Skill struct {
	ID               uuid.UUID
	CategoryID       uuid.UUID
	TechnologyID     *uuid.UUID
	ProficiencyLabel *ProficiencyLabel
	DisplayOrder     int
	IsVisible        bool
	Translations     []Translation
}

func (c Category) Validate() error {
	return validateTranslations("category", c.Translations)
}

func (s Skill) Validate() error {
	problems := make(kernel.ValidationErrors, 0, len(s.Translations)+1)

	if s.CategoryID == uuid.Nil {
		problems.Add("category_id", "required", "a skill must belong to a category")
	}
	problems = append(problems, collectTranslationProblems("skill", s.Translations)...)

	return problems.OrNil()
}

func validateTranslations(subject string, translations []Translation) error {
	return collectTranslationProblems(subject, translations).OrNil()
}

func collectTranslationProblems(subject string, translations []Translation) kernel.ValidationErrors {
	problems := make(kernel.ValidationErrors, 0, len(translations))

	if len(translations) == 0 {
		problems.Add("translations", "required", "at least one translation is required for the "+subject)
		return problems
	}

	seen := make(map[kernel.Locale]struct{}, len(translations))
	for _, translation := range translations {
		if _, duplicate := seen[translation.Locale]; duplicate {
			problems.Add("translations."+translation.Locale.String(), "duplicate",
				"the same locale appears more than once")
		}
		seen[translation.Locale] = struct{}{}

		if strings.TrimSpace(translation.Name) == "" {
			problems.Add("translations."+translation.Locale.String()+".name", "required",
				"a name is required")
		}
	}

	return problems
}
