package domain

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	maxTitleLength   = 200
	maxSummaryLength = 600
	maxSEOTitle      = 70
	maxSEODesc       = 200
)

type SectionKind string

const (
	SectionOverview       SectionKind = "overview"
	SectionProblem        SectionKind = "problem"
	SectionContext        SectionKind = "context"
	SectionArchitecture   SectionKind = "architecture"
	SectionDomainDesign   SectionKind = "domain_design"
	SectionDecisions      SectionKind = "decisions"
	SectionChallenges     SectionKind = "challenges"
	SectionImplementation SectionKind = "implementation"
	SectionResults        SectionKind = "results"
)

var sectionKinds = []SectionKind{
	SectionOverview, SectionProblem, SectionContext, SectionArchitecture,
	SectionDomainDesign, SectionDecisions, SectionChallenges,
	SectionImplementation, SectionResults,
}

func ParseSectionKind(raw string) (SectionKind, error) {
	candidate := SectionKind(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(sectionKinds, candidate) {
		return "", kernel.ValidationError{
			Field:   "kind",
			Code:    "unsupported",
			Message: "the section kind is not one of the nine case-study sections",
		}
	}
	return candidate, nil
}

func SectionKinds() []SectionKind { return slices.Clone(sectionKinds) }

func (k SectionKind) String() string { return string(k) }

type Section struct {
	ID           uuid.UUID
	Kind         SectionKind
	DisplayOrder int
	Body         string
}

type Translation struct {
	ID             uuid.UUID
	Locale         kernel.Locale
	Slug           kernel.Slug
	Title          string
	Summary        string
	SEOTitle       *string
	SEODescription *string
	Status         kernel.PublicationStatus
	PublishedAt    *time.Time
	Sections       []Section
}

type Project struct {
	ID                uuid.UUID
	CategoryID        *uuid.UUID
	IsFeatured        bool
	DisplayOrder      int
	RepositoryURL     *string
	LiveDemoURL       *string
	Period            kernel.DateRange
	Translations      []Translation
	TechnologyIDs     []uuid.UUID
	RelatedProjectIDs []uuid.UUID
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (p Project) Validate() error {
	var problems kernel.ValidationErrors

	if len(p.Translations) == 0 {
		problems.Add("translations", "required", "a project needs at least one translation")
	}

	if problem := kernel.ValidateDisplayOrder("display_order", p.DisplayOrder); problem != nil {
		problems = append(problems, *problem)
	}

	seenLocales := make(map[kernel.Locale]struct{}, len(p.Translations))
	for i := range p.Translations {
		locale := p.Translations[i].Locale
		if _, duplicate := seenLocales[locale]; duplicate {
			problems.Add("translations."+locale.String(), "duplicate",
				"the same locale appears more than once")
		}
		seenLocales[locale] = struct{}{}

		problems.Addf("translations."+locale.String(), p.Translations[i].validate())
	}

	if duplicates(p.TechnologyIDs) {
		problems.Add("technology_ids", "duplicate", "the same technology is listed more than once")
	}
	if duplicates(p.RelatedProjectIDs) {
		problems.Add("related_project_ids", "duplicate", "the same related project is listed more than once")
	}
	if slices.Contains(p.RelatedProjectIDs, p.ID) {
		problems.Add("related_project_ids", "self_reference", "a project cannot be related to itself")
	}

	return problems.OrNil()
}

func (t Translation) validate() kernel.ValidationErrors {
	var problems kernel.ValidationErrors

	title := strings.TrimSpace(t.Title)
	switch {
	case title == "":
		problems.Add("title", "required", "a title is required")
	case utf8.RuneCountInString(title) > maxTitleLength:
		problems.Add("title", "too_long", "the title is too long")
	}

	if utf8.RuneCountInString(t.Summary) > maxSummaryLength {
		problems.Add("summary", "too_long", "the summary is too long")
	}
	if t.SEOTitle != nil && utf8.RuneCountInString(*t.SEOTitle) > maxSEOTitle {
		problems.Add("seo_title", "too_long", "the SEO title is too long")
	}
	if t.SEODescription != nil && utf8.RuneCountInString(*t.SEODescription) > maxSEODesc {
		problems.Add("seo_description", "too_long", "the SEO description is too long")
	}

	seenKinds := make(map[SectionKind]struct{}, len(t.Sections))
	for _, section := range t.Sections {
		if _, duplicate := seenKinds[section.Kind]; duplicate {
			problems.Add("sections", "duplicate",
				"the section "+section.Kind.String()+" appears more than once")
		}
		seenKinds[section.Kind] = struct{}{}

		if strings.TrimSpace(section.Body) == "" {
			problems.Add("sections."+section.Kind.String(), "required",
				"a section cannot be empty; remove it instead")
		}
	}

	if t.Status.IsPublic() {
		if _, hasOverview := seenKinds[SectionOverview]; !hasOverview {
			problems.Add("sections", "overview_required",
				"a published case study must include an overview section")
		}
		if strings.TrimSpace(t.Summary) == "" {
			problems.Add("summary", "required",
				"a published project needs a summary for listings and social previews")
		}
	}

	return problems
}

func (p Project) PublishedLocales() []kernel.Locale {
	locales := make([]kernel.Locale, 0, len(p.Translations))
	for i := range p.Translations {
		if p.Translations[i].Status.IsPublic() {
			locales = append(locales, p.Translations[i].Locale)
		}
	}
	return locales
}

func duplicates(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, found := seen[id]; found {
			return true
		}
		seen[id] = struct{}{}
	}
	return false
}
