package domain

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type HighlightKind string

const (
	HighlightResponsibility HighlightKind = "responsibility"
	HighlightAchievement    HighlightKind = "achievement"
)

var highlightKinds = []HighlightKind{HighlightResponsibility, HighlightAchievement}

func ParseHighlightKind(raw string) (HighlightKind, error) {
	candidate := HighlightKind(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(highlightKinds, candidate) {
		return "", kernel.ValidationError{
			Field:   "kind",
			Code:    "unsupported",
			Message: "the highlight kind must be responsibility or achievement",
		}
	}
	return candidate, nil
}

func (k HighlightKind) String() string { return string(k) }

type Highlight struct {
	ID           uuid.UUID
	Locale       kernel.Locale
	Kind         HighlightKind
	Body         string
	DisplayOrder int
}

type Translation struct {
	Locale             kernel.Locale
	JobTitle           string
	CompanyDescription string
	Summary            string
}

type Experience struct {
	ID            uuid.UUID
	CompanyName   string
	CompanyURL    *string
	Location      string
	Period        kernel.DateRange
	DisplayOrder  int
	IsVisible     bool
	Translations  []Translation
	Highlights    []Highlight
	TechnologyIDs []uuid.UUID
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (e Experience) Validate() error {
	var problems kernel.ValidationErrors

	if strings.TrimSpace(e.CompanyName) == "" {
		problems.Add("company_name", "required", "a company name is required")
	}
	if utf8.RuneCountInString(e.CompanyName) > 160 {
		problems.Add("company_name", "too_long", "the company name is too long")
	}
	if e.Period.Start == nil {
		problems.Add("started_on", "required", "a start date is required")
	}
	if len(e.Translations) == 0 {
		problems.Add("translations", "required", "at least one translation is required")
	}

	seen := make(map[kernel.Locale]struct{}, len(e.Translations))
	for _, translation := range e.Translations {
		if _, duplicate := seen[translation.Locale]; duplicate {
			problems.Add("translations."+translation.Locale.String(), "duplicate",
				"the same locale appears more than once")
		}
		seen[translation.Locale] = struct{}{}

		if strings.TrimSpace(translation.JobTitle) == "" {
			problems.Add("translations."+translation.Locale.String()+".job_title", "required",
				"a job title is required")
		}
	}

	for _, highlight := range e.Highlights {
		if _, translated := seen[highlight.Locale]; !translated {
			problems.Add("highlights", "orphan_locale",
				"a highlight exists for "+highlight.Locale.String()+" but that locale has no translation")
		}
		if strings.TrimSpace(highlight.Body) == "" {
			problems.Add("highlights", "required", "a highlight cannot be empty")
		}
	}

	return problems.OrNil()
}

func (e Experience) IsCurrent() bool { return e.Period.IsOngoing() }
