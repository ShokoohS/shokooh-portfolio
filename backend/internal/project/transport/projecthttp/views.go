package projecthttp

import (
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
)

type adminSectionView struct {
	Kind         string `json:"kind"`
	DisplayOrder int    `json:"display_order"`
	Body         string `json:"body"`
}

type adminTranslationView struct {
	Locale         string             `json:"locale"`
	Slug           string             `json:"slug"`
	Title          string             `json:"title"`
	Summary        string             `json:"summary"`
	SEOTitle       *string            `json:"seo_title,omitempty"`
	SEODescription *string            `json:"seo_description,omitempty"`
	Status         string             `json:"status"`
	PublishedAt    *time.Time         `json:"published_at,omitempty"`
	Sections       []adminSectionView `json:"sections"`
}

type adminProjectView struct {
	ID                uuid.UUID              `json:"id"`
	CategoryID        *uuid.UUID             `json:"category_id,omitempty"`
	IsFeatured        bool                   `json:"is_featured"`
	DisplayOrder      int                    `json:"display_order"`
	RepositoryURL     *string                `json:"repository_url,omitempty"`
	LiveDemoURL       *string                `json:"live_demo_url,omitempty"`
	StartedOn         *time.Time             `json:"started_on,omitempty"`
	EndedOn           *time.Time             `json:"ended_on,omitempty"`
	TechnologyIDs     []uuid.UUID            `json:"technology_ids"`
	RelatedProjectIDs []uuid.UUID            `json:"related_project_ids"`
	Translations      []adminTranslationView `json:"translations"`
	CreatedAt         time.Time              `json:"created_at,omitempty"`
	UpdatedAt         time.Time              `json:"updated_at,omitempty"`
}

func toAdminView(project domain.Project) adminProjectView {
	translations := make([]adminTranslationView, 0, len(project.Translations))
	for i := range project.Translations {
		translation := &project.Translations[i]
		sections := make([]adminSectionView, 0, len(translation.Sections))
		for _, section := range translation.Sections {
			sections = append(sections, adminSectionView{
				Kind:         section.Kind.String(),
				DisplayOrder: section.DisplayOrder,
				Body:         section.Body,
			})
		}

		translations = append(translations, adminTranslationView{
			Locale:         translation.Locale.String(),
			Slug:           translation.Slug.String(),
			Title:          translation.Title,
			Summary:        translation.Summary,
			SEOTitle:       translation.SEOTitle,
			SEODescription: translation.SEODescription,
			Status:         translation.Status.String(),
			PublishedAt:    translation.PublishedAt,
			Sections:       sections,
		})
	}

	technologyIDs := project.TechnologyIDs
	if technologyIDs == nil {
		technologyIDs = []uuid.UUID{}
	}
	relatedIDs := project.RelatedProjectIDs
	if relatedIDs == nil {
		relatedIDs = []uuid.UUID{}
	}

	return adminProjectView{
		ID:                project.ID,
		CategoryID:        project.CategoryID,
		IsFeatured:        project.IsFeatured,
		DisplayOrder:      project.DisplayOrder,
		RepositoryURL:     project.RepositoryURL,
		LiveDemoURL:       project.LiveDemoURL,
		StartedOn:         project.Period.Start,
		EndedOn:           project.Period.End,
		TechnologyIDs:     technologyIDs,
		RelatedProjectIDs: relatedIDs,
		Translations:      translations,
		CreatedAt:         project.CreatedAt,
		UpdatedAt:         project.UpdatedAt,
	}
}
