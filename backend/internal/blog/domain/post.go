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
	maxExcerptLength = 400
	maxSEOTitle      = 70
	maxSEODesc       = 200
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusScheduled Status = "scheduled"
	StatusPublished Status = "published"
	StatusArchived  Status = "archived"
)

var statuses = []Status{StatusDraft, StatusScheduled, StatusPublished, StatusArchived}

func ParseStatus(raw string) (Status, error) {
	candidate := Status(strings.ToLower(strings.TrimSpace(raw)))
	if !slices.Contains(statuses, candidate) {
		return "", kernel.ValidationError{
			Field:   "status",
			Code:    "unsupported",
			Message: "the status must be one of: draft, scheduled, published, archived",
		}
	}
	return candidate, nil
}

func (s Status) String() string { return string(s) }

func (s Status) IsPublic() bool { return s == StatusPublished }

type Translation struct {
	ID             uuid.UUID
	Locale         kernel.Locale
	Slug           kernel.Slug
	Title          string
	Excerpt        string
	Document       Document
	ContentHTML    string
	ReadingMinutes int
	WordCount      int
	SEOTitle       *string
	SEODescription *string
	OGMediaID      *uuid.UUID
	Status         Status
	ScheduledFor   *time.Time
	PublishedAt    *time.Time
}

type Post struct {
	ID           uuid.UUID
	CategoryID   *uuid.UUID
	CoverMediaID *uuid.UUID
	AuthorUserID *uuid.UUID
	IsFeatured   bool
	TagIDs       []uuid.UUID
	Translations []Translation
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (p Post) Validate(now time.Time) error {
	var problems kernel.ValidationErrors

	if len(p.Translations) == 0 {
		problems.Add("translations", "required", "a post needs at least one translation")
	}

	seen := make(map[kernel.Locale]struct{}, len(p.Translations))
	for i := range p.Translations {
		locale := p.Translations[i].Locale
		if _, duplicate := seen[locale]; duplicate {
			problems.Add("translations."+locale.String(), "duplicate",
				"the same locale appears more than once")
		}
		seen[locale] = struct{}{}

		problems.Addf("translations."+locale.String(), p.Translations[i].validate(now))
	}

	if duplicateIDs(p.TagIDs) {
		problems.Add("tag_ids", "duplicate", "the same tag is listed more than once")
	}

	return problems.OrNil()
}

func (t Translation) validate(now time.Time) kernel.ValidationErrors {
	var problems kernel.ValidationErrors

	title := strings.TrimSpace(t.Title)
	switch {
	case title == "":
		problems.Add("title", "required", "a title is required")
	case utf8.RuneCountInString(title) > maxTitleLength:
		problems.Add("title", "too_long", "the title is too long")
	}

	if utf8.RuneCountInString(t.Excerpt) > maxExcerptLength {
		problems.Add("excerpt", "too_long", "the excerpt is too long")
	}
	if t.SEOTitle != nil && utf8.RuneCountInString(*t.SEOTitle) > maxSEOTitle {
		problems.Add("seo_title", "too_long", "the SEO title is too long")
	}
	if t.SEODescription != nil && utf8.RuneCountInString(*t.SEODescription) > maxSEODesc {
		problems.Add("seo_description", "too_long", "the SEO description is too long")
	}

	switch t.Status {
	case StatusPublished:
		if t.WordCount == 0 {
			problems.Add("content", "required", "a published post cannot be empty")
		}
		if strings.TrimSpace(t.Excerpt) == "" {
			problems.Add("excerpt", "required",
				"a published post needs an excerpt for listings and social previews")
		}
	case StatusScheduled:
		if t.ScheduledFor == nil {
			problems.Add("scheduled_for", "required", "a scheduled post needs a publication time")
		} else if !t.ScheduledFor.After(now) {
			problems.Add("scheduled_for", "not_in_future",
				"the scheduled time must be in the future")
		}
		if t.WordCount == 0 {
			problems.Add("content", "required", "a scheduled post cannot be empty")
		}
	case StatusDraft, StatusArchived:
	}

	return problems
}

func (p Post) PublishedLocales() []kernel.Locale {
	locales := make([]kernel.Locale, 0, len(p.Translations))
	for i := range p.Translations {
		if p.Translations[i].Status.IsPublic() {
			locales = append(locales, p.Translations[i].Locale)
		}
	}
	return locales
}

func duplicateIDs(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, found := seen[id]; found {
			return true
		}
		seen[id] = struct{}{}
	}
	return false
}
