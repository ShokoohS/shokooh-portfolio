package skillhttp

import (
	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/domain"
)

type translationView struct {
	Locale      string `json:"locale"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type categoryView struct {
	ID           uuid.UUID         `json:"id"`
	Slug         string            `json:"slug"`
	DisplayOrder int               `json:"display_order"`
	IsVisible    bool              `json:"is_visible"`
	Translations []translationView `json:"translations"`
}

type skillView struct {
	ID               uuid.UUID         `json:"id"`
	CategoryID       uuid.UUID         `json:"category_id"`
	TechnologyID     *uuid.UUID        `json:"technology_id,omitempty"`
	ProficiencyLabel *string           `json:"proficiency_label,omitempty"`
	DisplayOrder     int               `json:"display_order"`
	IsVisible        bool              `json:"is_visible"`
	Translations     []translationView `json:"translations"`
}

func toCategoryView(category domain.Category) categoryView {
	return categoryView{
		ID:           category.ID,
		Slug:         category.Slug.String(),
		DisplayOrder: category.DisplayOrder,
		IsVisible:    category.IsVisible,
		Translations: toTranslationViews(category.Translations),
	}
}

func toCategoryViews(categories []domain.Category) []categoryView {
	views := make([]categoryView, 0, len(categories))
	for i := range categories {
		views = append(views, toCategoryView(categories[i]))
	}
	return views
}

func toSkillView(skill domain.Skill) skillView {
	var label *string
	if skill.ProficiencyLabel != nil {
		value := skill.ProficiencyLabel.String()
		label = &value
	}

	return skillView{
		ID:               skill.ID,
		CategoryID:       skill.CategoryID,
		TechnologyID:     skill.TechnologyID,
		ProficiencyLabel: label,
		DisplayOrder:     skill.DisplayOrder,
		IsVisible:        skill.IsVisible,
		Translations:     toTranslationViews(skill.Translations),
	}
}

func toSkillViews(skills []domain.Skill) []skillView {
	views := make([]skillView, 0, len(skills))
	for i := range skills {
		views = append(views, toSkillView(skills[i]))
	}
	return views
}

func toTranslationViews(translations []domain.Translation) []translationView {
	views := make([]translationView, 0, len(translations))
	for _, translation := range translations {
		views = append(views, translationView{
			Locale:      translation.Locale.String(),
			Name:        translation.Name,
			Description: translation.Description,
		})
	}
	return views
}
