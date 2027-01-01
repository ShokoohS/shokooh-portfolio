package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
)

const (
	cachePrefix      = "public:projects:"
	listCacheTTL     = 10 * time.Minute
	detailCacheTTL   = 30 * time.Minute
	taxonomyCacheTTL = 30 * time.Minute

	DefaultPerPage = 12
	MaxPerPage     = 100
)

type Service struct {
	projects     ProjectRepository
	technologies TechnologyRepository
	categories   CategoryRepository
	cache        Cache
	revalidator  Revalidator
	log          *slog.Logger
	now          func() time.Time
}

func NewService(
	projects ProjectRepository,
	technologies TechnologyRepository,
	categories CategoryRepository,
	cache Cache,
	revalidator Revalidator,
	log *slog.Logger,
) *Service {
	return &Service{
		projects:     projects,
		technologies: technologies,
		categories:   categories,
		cache:        cache,
		revalidator:  revalidator,
		log:          log,
		now:          time.Now,
	}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) ListPublished(ctx context.Context, query PublicQuery) (Page[ProjectSummary], error) {
	query = normalise(query)
	key := listCacheKey(query)

	var cached Page[ProjectSummary]
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	items, total, err := s.projects.ListPublished(ctx, query)
	if err != nil {
		return Page[ProjectSummary]{}, fmt.Errorf("list published projects: %w", err)
	}

	page := Page[ProjectSummary]{Items: items, Total: total, Page: query.Page, PerPage: query.PerPage}
	s.cache.SetJSON(ctx, key, page, listCacheTTL)
	return page, nil
}

func (s *Service) GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (ProjectDetail, error) {
	key := cachePrefix + "detail:" + locale.String() + ":" + slug

	var cached ProjectDetail
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	detail, err := s.projects.GetPublishedBySlug(ctx, locale, slug)
	if err != nil {
		return ProjectDetail{}, err
	}

	s.cache.SetJSON(ctx, key, detail, detailCacheTTL)
	return detail, nil
}

func (s *Service) ListTechnologies(ctx context.Context, usage *string, onlyVisible bool) ([]TechnologyView, error) {
	key := cachePrefix + "technologies:" + derefOr(usage, "all") + ":" + strconv.FormatBool(onlyVisible)

	var cached []TechnologyView
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	technologies, err := s.technologies.List(ctx, usage, onlyVisible)
	if err != nil {
		return nil, fmt.Errorf("list technologies: %w", err)
	}

	s.cache.SetJSON(ctx, key, technologies, taxonomyCacheTTL)
	return technologies, nil
}

func (s *Service) ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]CategoryView, error) {
	key := cachePrefix + "categories:" + derefOr(locale, "all") + ":" + strconv.FormatBool(onlyVisible)

	var cached []CategoryView
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	categories, err := s.categories.ListCategories(ctx, locale, onlyVisible)
	if err != nil {
		return nil, fmt.Errorf("list project categories: %w", err)
	}

	s.cache.SetJSON(ctx, key, categories, taxonomyCacheTTL)
	return categories, nil
}

func (s *Service) ListForAdmin(ctx context.Context, page, perPage int) (Page[domain.Project], error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > MaxPerPage {
		perPage = DefaultPerPage
	}

	items, total, err := s.projects.ListForAdmin(ctx, kernel.ToInt32(perPage), kernel.ToInt32((page-1)*perPage))
	if err != nil {
		return Page[domain.Project]{}, fmt.Errorf("list projects for administration: %w", err)
	}
	return Page[domain.Project]{Items: items, Total: total, Page: page, PerPage: perPage}, nil
}

func (s *Service) GetForAdmin(ctx context.Context, id uuid.UUID) (domain.Project, error) {
	return s.projects.ByID(ctx, id)
}

type SaveProjectCommand struct {
	ID                uuid.UUID
	CategoryID        *uuid.UUID
	IsFeatured        bool
	DisplayOrder      int
	RepositoryURL     *string
	LiveDemoURL       *string
	StartedOn         *time.Time
	EndedOn           *time.Time
	TechnologyIDs     []uuid.UUID
	RelatedProjectIDs []uuid.UUID
	Translations      []TranslationInput
}

type TranslationInput struct {
	Locale         kernel.Locale
	Slug           kernel.Slug
	Title          string
	Summary        string
	SEOTitle       *string
	SEODescription *string
	Status         kernel.PublicationStatus
	Sections       []SectionInput
}

type SectionInput struct {
	Kind         domain.SectionKind
	DisplayOrder int
	Body         string
}

func (s *Service) Create(ctx context.Context, cmd SaveProjectCommand) (domain.Project, error) {
	cmd.ID = uuid.Must(uuid.NewV7())
	return s.save(ctx, cmd, nil, true)
}

func (s *Service) Update(ctx context.Context, cmd SaveProjectCommand) (domain.Project, error) {
	existing, err := s.projects.ByID(ctx, cmd.ID)
	if err != nil {
		return domain.Project{}, err
	}
	return s.save(ctx, cmd, &existing, false)
}

func (s *Service) save(ctx context.Context, cmd SaveProjectCommand, existing *domain.Project, isNew bool) (domain.Project, error) {
	period, err := kernel.NewDateRange(cmd.StartedOn, cmd.EndedOn)
	if err != nil {
		return domain.Project{}, err
	}

	project := domain.Project{
		ID:                cmd.ID,
		CategoryID:        cmd.CategoryID,
		IsFeatured:        cmd.IsFeatured,
		DisplayOrder:      cmd.DisplayOrder,
		RepositoryURL:     cmd.RepositoryURL,
		LiveDemoURL:       cmd.LiveDemoURL,
		Period:            period,
		TechnologyIDs:     cmd.TechnologyIDs,
		RelatedProjectIDs: cmd.RelatedProjectIDs,
	}

	now := s.now()
	for _, input := range cmd.Translations {
		project.Translations = append(project.Translations, domain.Translation{
			ID:             translationID(existing, input.Locale),
			Locale:         input.Locale,
			Slug:           input.Slug,
			Title:          input.Title,
			Summary:        input.Summary,
			SEOTitle:       input.SEOTitle,
			SEODescription: input.SEODescription,
			Status:         input.Status,
			PublishedAt:    kernel.PublishedAtFor(input.Status, existingPublishedAt(existing, input.Locale), now),
			Sections:       toSections(input.Sections),
		})
	}

	if err := project.Validate(); err != nil {
		return domain.Project{}, err
	}
	if err := s.checkReferences(ctx, project); err != nil {
		return domain.Project{}, err
	}

	if err := s.projects.Save(ctx, project, isNew); err != nil {
		return domain.Project{}, fmt.Errorf("save project: %w", err)
	}

	s.invalidate(ctx, affectedLocales(project, existing))
	return project, nil
}

func (s *Service) checkReferences(ctx context.Context, project domain.Project) error {
	var problems kernel.ValidationErrors

	if project.CategoryID != nil {
		exists, err := s.categories.CategoryExists(ctx, *project.CategoryID)
		if err != nil {
			return fmt.Errorf("verify category: %w", err)
		}
		if !exists {
			problems.Add("category_id", "not_found", "the category does not exist")
		}
	}

	if len(project.TechnologyIDs) > 0 {
		allExist, err := s.technologies.AllTechnologiesExist(ctx, project.TechnologyIDs)
		if err != nil {
			return fmt.Errorf("verify technologies: %w", err)
		}
		if !allExist {
			problems.Add("technology_ids", "not_found", "one or more technologies do not exist")
		}
	}

	for i := range project.Translations {
		locale := project.Translations[i].Locale
		slug := project.Translations[i].Slug.String()

		taken, err := s.projects.SlugTakenByAnother(ctx, locale, slug, project.ID)
		if err != nil {
			return fmt.Errorf("verify slug uniqueness: %w", err)
		}
		if taken {
			problems.Add("translations."+locale.String()+".slug", "taken",
				"another project already uses this slug in this locale")
		}
	}

	return problems.OrNil()
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	existing, err := s.projects.ByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.projects.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	s.invalidate(ctx, existing.PublishedLocales())
	return nil
}

func (s *Service) SaveTechnology(ctx context.Context, technology domain.Technology, isNew bool) error {
	if err := s.technologies.SaveTechnology(ctx, technology, isNew); err != nil {
		return err
	}
	s.invalidate(ctx, kernel.SupportedLocales())
	return nil
}

func (s *Service) TechnologyByID(ctx context.Context, id uuid.UUID) (domain.Technology, error) {
	return s.technologies.TechnologyByID(ctx, id)
}

func (s *Service) DeleteTechnology(ctx context.Context, id uuid.UUID) error {
	if err := s.technologies.DeleteTechnology(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx, kernel.SupportedLocales())
	return nil
}

func (s *Service) SaveCategory(ctx context.Context, category CategoryView, isNew bool) error {
	if err := s.categories.SaveCategory(ctx, category, isNew); err != nil {
		return err
	}
	s.invalidate(ctx, kernel.SupportedLocales())
	return nil
}

func (s *Service) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	if err := s.categories.DeleteCategory(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx, kernel.SupportedLocales())
	return nil
}

func (s *Service) invalidate(ctx context.Context, locales []kernel.Locale) {
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	if s.revalidator != nil && len(locales) > 0 {
		s.revalidator.ContentChanged(ctx, "project", locales)
	}
}

func normalise(query PublicQuery) PublicQuery {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PerPage < 1 || query.PerPage > MaxPerPage {
		query.PerPage = DefaultPerPage
	}
	return query
}

func listCacheKey(query PublicQuery) string {
	fingerprint := fmt.Sprintf("%s|%s|%s|%s|%d|%d",
		query.Locale,
		derefOr(query.CategorySlug, ""),
		derefOr(query.TechnologySlug, ""),
		boolKey(query.Featured),
		query.Page,
		query.PerPage,
	)
	sum := sha256.Sum256([]byte(fingerprint))
	return cachePrefix + "list:" + query.Locale.String() + ":" + hex.EncodeToString(sum[:8])
}

func translationID(existing *domain.Project, locale kernel.Locale) uuid.UUID {
	if existing != nil {
		for i := range existing.Translations {
			if existing.Translations[i].Locale == locale {
				return existing.Translations[i].ID
			}
		}
	}
	return uuid.Must(uuid.NewV7())
}

func existingPublishedAt(existing *domain.Project, locale kernel.Locale) *time.Time {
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

func affectedLocales(project domain.Project, existing *domain.Project) []kernel.Locale {
	seen := make(map[kernel.Locale]struct{})
	for _, locale := range project.PublishedLocales() {
		seen[locale] = struct{}{}
	}
	if existing != nil {
		for _, locale := range existing.PublishedLocales() {
			seen[locale] = struct{}{}
		}
	}

	locales := make([]kernel.Locale, 0, len(seen))
	for locale := range seen {
		locales = append(locales, locale)
	}
	return locales
}

func toSections(inputs []SectionInput) []domain.Section {
	sections := make([]domain.Section, 0, len(inputs))
	for _, input := range inputs {
		sections = append(sections, domain.Section{
			ID:           uuid.Must(uuid.NewV7()),
			Kind:         input.Kind,
			DisplayOrder: input.DisplayOrder,
			Body:         input.Body,
		})
	}
	return sections
}

func derefOr(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func boolKey(value *bool) string {
	if value == nil {
		return "any"
	}
	return strconv.FormatBool(*value)
}

var ErrNotFound = errors.New("project: not found")
