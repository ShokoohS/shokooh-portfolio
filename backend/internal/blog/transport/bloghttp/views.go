package bloghttp

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/domain"
)

type adminTranslationView struct {
	Locale         string          `json:"locale"`
	Slug           string          `json:"slug"`
	Title          string          `json:"title"`
	Excerpt        string          `json:"excerpt"`
	Content        json.RawMessage `json:"content"`
	ContentHTML    string          `json:"content_html"`
	ReadingMinutes int             `json:"reading_minutes"`
	WordCount      int             `json:"word_count"`
	SEOTitle       *string         `json:"seo_title,omitempty"`
	SEODescription *string         `json:"seo_description,omitempty"`
	Status         string          `json:"status"`
	ScheduledFor   *time.Time      `json:"scheduled_for,omitempty"`
	PublishedAt    *time.Time      `json:"published_at,omitempty"`
}

type adminPostView struct {
	ID           uuid.UUID              `json:"id"`
	CategoryID   *uuid.UUID             `json:"category_id,omitempty"`
	CoverMediaID *uuid.UUID             `json:"cover_media_id,omitempty"`
	AuthorUserID *uuid.UUID             `json:"author_user_id,omitempty"`
	IsFeatured   bool                   `json:"is_featured"`
	TagIDs       []uuid.UUID            `json:"tag_ids"`
	Translations []adminTranslationView `json:"translations"`
	CreatedAt    time.Time              `json:"created_at,omitempty"`
	UpdatedAt    time.Time              `json:"updated_at,omitempty"`
}

func toAdminView(post domain.Post) adminPostView {
	translations := make([]adminTranslationView, 0, len(post.Translations))

	for i := range post.Translations {
		translation := &post.Translations[i]

		encoded, err := translation.Document.Encode()
		if err != nil {
			encoded = []byte(`{"type":"doc"}`)
		}

		translations = append(translations, adminTranslationView{
			Locale:         translation.Locale.String(),
			Slug:           translation.Slug.String(),
			Title:          translation.Title,
			Excerpt:        translation.Excerpt,
			Content:        encoded,
			ContentHTML:    translation.ContentHTML,
			ReadingMinutes: translation.ReadingMinutes,
			WordCount:      translation.WordCount,
			SEOTitle:       translation.SEOTitle,
			SEODescription: translation.SEODescription,
			Status:         translation.Status.String(),
			ScheduledFor:   translation.ScheduledFor,
			PublishedAt:    translation.PublishedAt,
		})
	}

	tagIDs := post.TagIDs
	if tagIDs == nil {
		tagIDs = []uuid.UUID{}
	}

	return adminPostView{
		ID:           post.ID,
		CategoryID:   post.CategoryID,
		CoverMediaID: post.CoverMediaID,
		AuthorUserID: post.AuthorUserID,
		IsFeatured:   post.IsFeatured,
		TagIDs:       tagIDs,
		Translations: translations,
		CreatedAt:    post.CreatedAt,
		UpdatedAt:    post.UpdatedAt,
	}
}
