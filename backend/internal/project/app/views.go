package app

import (
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type TechnologyView struct {
	ID      uuid.UUID `json:"id"`
	Slug    string    `json:"slug"`
	Name    string    `json:"name"`
	IconKey *string   `json:"icon_key,omitempty"`
	Usage   string    `json:"usage_context"`
}

type CategoryView struct {
	ID           uuid.UUID         `json:"id"`
	Slug         string            `json:"slug"`
	DisplayOrder int               `json:"display_order"`
	IsVisible    bool              `json:"is_visible"`
	Names        map[string]string `json:"names"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
}

type CategoryRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type ProjectSummary struct {
	ID            uuid.UUID        `json:"id"`
	Slug          string           `json:"slug"`
	Title         string           `json:"title"`
	Summary       string           `json:"summary"`
	IsFeatured    bool             `json:"is_featured"`
	RepositoryURL *string          `json:"repository_url,omitempty"`
	LiveDemoURL   *string          `json:"live_demo_url,omitempty"`
	StartedOn     *time.Time       `json:"started_on,omitempty"`
	EndedOn       *time.Time       `json:"ended_on,omitempty"`
	PublishedAt   *time.Time       `json:"published_at,omitempty"`
	Category      *CategoryRef     `json:"category,omitempty"`
	Technologies  []TechnologyView `json:"technologies"`
}

type SectionView struct {
	Kind         string `json:"kind"`
	DisplayOrder int    `json:"display_order"`
	Body         string `json:"body"`
}

type RelatedProjectView struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

type ProjectDetail struct {
	ProjectSummary
	SEOTitle       *string              `json:"seo_title,omitempty"`
	SEODescription *string              `json:"seo_description,omitempty"`
	Sections       []SectionView        `json:"sections"`
	Related        []RelatedProjectView `json:"related"`
}

type Page[T any] struct {
	Items   []T   `json:"items"`
	Total   int64 `json:"total"`
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
}

type PublicQuery struct {
	Locale         kernel.Locale
	CategorySlug   *string
	TechnologySlug *string
	Featured       *bool
	Page           int
	PerPage        int
}

func (q PublicQuery) Offset() int32 {
	return kernel.ToInt32((q.Page - 1) * q.PerPage)
}

func (q PublicQuery) Limit() int32 {
	return kernel.ToInt32(q.PerPage)
}
