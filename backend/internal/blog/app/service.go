package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	cachePrefix    = "public:blog:"
	listCacheTTL   = 10 * time.Minute
	detailCacheTTL = 30 * time.Minute

	DefaultPerPage = 10
	MaxPerPage     = 50
)

type TagView struct {
	ID   uuid.UUID `json:"id"`
	Slug string    `json:"slug"`
	Name string    `json:"name"`
}

type CategoryRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type PostSummary struct {
	ID             uuid.UUID    `json:"id"`
	Slug           string       `json:"slug"`
	Title          string       `json:"title"`
	Excerpt        string       `json:"excerpt"`
	IsFeatured     bool         `json:"is_featured"`
	ReadingMinutes int          `json:"reading_minutes"`
	WordCount      int          `json:"word_count"`
	PublishedAt    *time.Time   `json:"published_at,omitempty"`
	Category       *CategoryRef `json:"category,omitempty"`
	Tags           []TagView    `json:"tags"`
}

type RelatedPost struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
}

type PostDetail struct {
	PostSummary
	ContentHTML    string        `json:"content_html"`
	SEOTitle       *string       `json:"seo_title,omitempty"`
	SEODescription *string       `json:"seo_description,omitempty"`
	AuthorName     string        `json:"author_name,omitempty"`
	Related        []RelatedPost `json:"related"`
}

type CategoryView struct {
	ID           uuid.UUID         `json:"id"`
	DisplayOrder int               `json:"display_order"`
	IsVisible    bool              `json:"is_visible"`
	Slugs        map[string]string `json:"slugs"`
	Names        map[string]string `json:"names"`
	Descriptions map[string]string `json:"descriptions"`
}

type TagDetail struct {
	ID    uuid.UUID         `json:"id"`
	Slug  string            `json:"slug"`
	Names map[string]string `json:"names"`
}

type Page[T any] struct {
	Items   []T   `json:"items"`
	Total   int64 `json:"total"`
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
}

type PublicQuery struct {
	Locale       kernel.Locale
	CategorySlug *string
	TagSlug      *string
	Page         int
	PerPage      int
}

type Repository interface {
	ListPublished(ctx context.Context, query PublicQuery) ([]PostSummary, int64, error)
	GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (PostDetail, error)

	ByID(ctx context.Context, id uuid.UUID) (domain.Post, error)
	ListForAdmin(ctx context.Context, limit, offset int32) ([]domain.Post, int64, error)
	Save(ctx context.Context, post domain.Post, isNew bool, revisionBy *uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error
	SlugTakenByAnother(ctx context.Context, locale kernel.Locale, slug string, postID uuid.UUID) (bool, error)
	CategoryExists(ctx context.Context, id uuid.UUID) (bool, error)
	AllTagsExist(ctx context.Context, ids []uuid.UUID) (bool, error)

	ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]CategoryView, error)
	SaveCategory(ctx context.Context, category CategoryView, isNew bool) error
	DeleteCategory(ctx context.Context, id uuid.UUID) error

	ListTags(ctx context.Context) ([]TagDetail, error)
	SaveTag(ctx context.Context, tag TagDetail) error
	DeleteTag(ctx context.Context, id uuid.UUID) error

	PublishDue(ctx context.Context) (int, error)
}

type Cache interface {
	GetJSON(ctx context.Context, key string, target any) bool
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration)
	InvalidatePrefix(ctx context.Context, prefix string)
}

type Service struct {
	repository Repository
	cache      Cache
	log        *slog.Logger
	now        func() time.Time
}

func NewService(repository Repository, cache Cache, log *slog.Logger) *Service {
	return &Service{repository: repository, cache: cache, log: log, now: time.Now}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) ListPublished(ctx context.Context, query PublicQuery) (Page[PostSummary], error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PerPage < 1 || query.PerPage > MaxPerPage {
		query.PerPage = DefaultPerPage
	}

	key := listCacheKey(query)

	var cached Page[PostSummary]
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	items, total, err := s.repository.ListPublished(ctx, query)
	if err != nil {
		return Page[PostSummary]{}, fmt.Errorf("list published posts: %w", err)
	}

	page := Page[PostSummary]{Items: items, Total: total, Page: query.Page, PerPage: query.PerPage}
	s.cache.SetJSON(ctx, key, page, listCacheTTL)
	return page, nil
}

func (s *Service) GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (PostDetail, error) {
	key := cachePrefix + "detail:" + locale.String() + ":" + slug

	var cached PostDetail
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	detail, err := s.repository.GetPublishedBySlug(ctx, locale, slug)
	if err != nil {
		return PostDetail{}, err
	}

	s.cache.SetJSON(ctx, key, detail, detailCacheTTL)
	return detail, nil
}

func (s *Service) ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]CategoryView, error) {
	return s.repository.ListCategories(ctx, locale, onlyVisible)
}

func (s *Service) ListTags(ctx context.Context) ([]TagDetail, error) {
	return s.repository.ListTags(ctx)
}

func (s *Service) SaveCategory(ctx context.Context, category CategoryView, isNew bool) error {
	if err := s.repository.SaveCategory(ctx, category, isNew); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.DeleteCategory(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) SaveTag(ctx context.Context, tag TagDetail) error {
	if err := s.repository.SaveTag(ctx, tag); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) DeleteTag(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.DeleteTag(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) ListForAdmin(ctx context.Context, page, perPage int) (Page[domain.Post], error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > MaxPerPage {
		perPage = DefaultPerPage
	}

	items, total, err := s.repository.ListForAdmin(ctx,
		kernel.ToInt32(perPage), kernel.ToInt32((page-1)*perPage))
	if err != nil {
		return Page[domain.Post]{}, fmt.Errorf("list posts: %w", err)
	}
	return Page[domain.Post]{Items: items, Total: total, Page: page, PerPage: perPage}, nil
}

func (s *Service) GetForAdmin(ctx context.Context, id uuid.UUID) (domain.Post, error) {
	return s.repository.ByID(ctx, id)
}

type TranslationInput struct {
	Locale         kernel.Locale
	Slug           kernel.Slug
	Title          string
	Excerpt        string
	Content        []byte
	SEOTitle       *string
	SEODescription *string
	OGMediaID      *uuid.UUID
	Status         domain.Status
	ScheduledFor   *time.Time
}

type SaveCommand struct {
	ID           uuid.UUID
	CategoryID   *uuid.UUID
	CoverMediaID *uuid.UUID
	AuthorUserID *uuid.UUID
	IsFeatured   bool
	TagIDs       []uuid.UUID
	Translations []TranslationInput
	ActorUserID  *uuid.UUID
}

func (s *Service) Create(ctx context.Context, cmd SaveCommand) (domain.Post, error) {
	cmd.ID = uuid.Must(uuid.NewV7())
	return s.save(ctx, cmd, nil, true)
}

func (s *Service) Update(ctx context.Context, cmd SaveCommand) (domain.Post, error) {
	existing, err := s.repository.ByID(ctx, cmd.ID)
	if err != nil {
		return domain.Post{}, err
	}
	return s.save(ctx, cmd, &existing, false)
}

func (s *Service) save(ctx context.Context, cmd SaveCommand, existing *domain.Post, isNew bool) (domain.Post, error) {
	now := s.now()

	post := domain.Post{
		ID:           cmd.ID,
		CategoryID:   cmd.CategoryID,
		CoverMediaID: cmd.CoverMediaID,
		AuthorUserID: cmd.AuthorUserID,
		IsFeatured:   cmd.IsFeatured,
		TagIDs:       cmd.TagIDs,
	}

	for i := range cmd.Translations {
		input := &cmd.Translations[i]

		document, err := domain.ParseDocument(input.Content)
		if err != nil {
			return domain.Post{}, err
		}

		translation := domain.Translation{
			ID:             translationID(existing, input.Locale),
			Locale:         input.Locale,
			Slug:           input.Slug,
			Title:          input.Title,
			Excerpt:        input.Excerpt,
			Document:       document,
			ContentHTML:    document.RenderHTML(),
			ReadingMinutes: document.ReadingMinutes(),
			WordCount:      document.WordCount(),
			SEOTitle:       input.SEOTitle,
			SEODescription: input.SEODescription,
			OGMediaID:      input.OGMediaID,
			Status:         input.Status,
			ScheduledFor:   input.ScheduledFor,
			PublishedAt:    publishedAt(input.Status, existingPublishedAt(existing, input.Locale), now),
		}

		post.Translations = append(post.Translations, translation)
	}

	if err := post.Validate(now); err != nil {
		return domain.Post{}, err
	}
	if err := s.checkReferences(ctx, post); err != nil {
		return domain.Post{}, err
	}

	if err := s.repository.Save(ctx, post, isNew, cmd.ActorUserID); err != nil {
		return domain.Post{}, fmt.Errorf("save post: %w", err)
	}

	s.invalidate(ctx)
	return post, nil
}

func (s *Service) checkReferences(ctx context.Context, post domain.Post) error {
	var problems kernel.ValidationErrors

	if post.CategoryID != nil {
		exists, err := s.repository.CategoryExists(ctx, *post.CategoryID)
		if err != nil {
			return fmt.Errorf("verify category: %w", err)
		}
		if !exists {
			problems.Add("category_id", "not_found", "the category does not exist")
		}
	}

	if len(post.TagIDs) > 0 {
		allExist, err := s.repository.AllTagsExist(ctx, post.TagIDs)
		if err != nil {
			return fmt.Errorf("verify tags: %w", err)
		}
		if !allExist {
			problems.Add("tag_ids", "not_found", "one or more tags do not exist")
		}
	}

	for i := range post.Translations {
		locale := post.Translations[i].Locale
		slug := post.Translations[i].Slug.String()

		taken, err := s.repository.SlugTakenByAnother(ctx, locale, slug, post.ID)
		if err != nil {
			return fmt.Errorf("verify slug uniqueness: %w", err)
		}
		if taken {
			problems.Add("translations."+locale.String()+".slug", "taken",
				"another post already uses this slug in this locale")
		}
	}

	return problems.OrNil()
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.Delete(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *Service) PublishDue(ctx context.Context) (int, error) {
	published, err := s.repository.PublishDue(ctx)
	if err != nil {
		return 0, fmt.Errorf("publish scheduled posts: %w", err)
	}
	if published > 0 {
		s.invalidate(ctx)
		s.log.Info("scheduled posts published", slog.Int("count", published))
	}
	return published, nil
}

func (s *Service) invalidate(ctx context.Context) {
	s.cache.InvalidatePrefix(ctx, cachePrefix)
}

func listCacheKey(query PublicQuery) string {
	fingerprint := fmt.Sprintf("%s|%s|%s|%d|%d",
		query.Locale,
		derefOr(query.CategorySlug),
		derefOr(query.TagSlug),
		query.Page,
		query.PerPage)
	sum := sha256.Sum256([]byte(fingerprint))
	return cachePrefix + "list:" + query.Locale.String() + ":" + hex.EncodeToString(sum[:8])
}

func derefOr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func translationID(existing *domain.Post, locale kernel.Locale) uuid.UUID {
	if existing != nil {
		for i := range existing.Translations {
			if existing.Translations[i].Locale == locale {
				return existing.Translations[i].ID
			}
		}
	}
	return uuid.Must(uuid.NewV7())
}

func existingPublishedAt(existing *domain.Post, locale kernel.Locale) *time.Time {
	if existing == nil {
		return nil
	}
	for i := range existing.Translations {
		if existing.Translations[i].Locale == locale {
			return existing.Translations[i].PublishedAt
		}
	}
	return nil
}

func publishedAt(status domain.Status, existing *time.Time, now time.Time) *time.Time {
	if !status.IsPublic() {
		return existing
	}
	if existing != nil {
		return existing
	}
	stamped := now
	return &stamped
}

func FormatPerPage(value int) string { return strconv.Itoa(value) }
