package experiencehttp

import (
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/domain"
)

type adminTranslationView struct {
	Locale             string   `json:"locale"`
	JobTitle           string   `json:"job_title"`
	CompanyDescription string   `json:"company_description"`
	Summary            string   `json:"summary"`
	Responsibilities   []string `json:"responsibilities"`
	Achievements       []string `json:"achievements"`
}

type adminView struct {
	ID            uuid.UUID              `json:"id"`
	CompanyName   string                 `json:"company_name"`
	CompanyURL    *string                `json:"company_url,omitempty"`
	Location      string                 `json:"location"`
	StartedOn     *time.Time             `json:"started_on,omitempty"`
	EndedOn       *time.Time             `json:"ended_on,omitempty"`
	IsCurrent     bool                   `json:"is_current"`
	DisplayOrder  int                    `json:"display_order"`
	IsVisible     bool                   `json:"is_visible"`
	TechnologyIDs []uuid.UUID            `json:"technology_ids"`
	Translations  []adminTranslationView `json:"translations"`
}

func toAdminView(experience domain.Experience) adminView {
	translations := make([]adminTranslationView, 0, len(experience.Translations))

	for _, translation := range experience.Translations {
		view := adminTranslationView{
			Locale:             translation.Locale.String(),
			JobTitle:           translation.JobTitle,
			CompanyDescription: translation.CompanyDescription,
			Summary:            translation.Summary,
			Responsibilities:   []string{},
			Achievements:       []string{},
		}

		for _, highlight := range experience.Highlights {
			if highlight.Locale != translation.Locale {
				continue
			}
			if highlight.Kind == domain.HighlightAchievement {
				view.Achievements = append(view.Achievements, highlight.Body)
				continue
			}
			view.Responsibilities = append(view.Responsibilities, highlight.Body)
		}

		translations = append(translations, view)
	}

	technologyIDs := experience.TechnologyIDs
	if technologyIDs == nil {
		technologyIDs = []uuid.UUID{}
	}

	return adminView{
		ID:            experience.ID,
		CompanyName:   experience.CompanyName,
		CompanyURL:    experience.CompanyURL,
		Location:      experience.Location,
		StartedOn:     experience.Period.Start,
		EndedOn:       experience.Period.End,
		IsCurrent:     experience.IsCurrent(),
		DisplayOrder:  experience.DisplayOrder,
		IsVisible:     experience.IsVisible,
		TechnologyIDs: technologyIDs,
		Translations:  translations,
	}
}
