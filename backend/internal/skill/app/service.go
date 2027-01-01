package app

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/domain"
)

const (
	cachePrefix  = "public:skills:"
	listCacheTTL = 30 * time.Minute
)

type SkillView struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	ProficiencyLabel *string   `json:"proficiency_label,omitempty"`
	TechnologySlug   *string   `json:"technology_slug,omitempty"`
	TechnologyUsage  *string   `json:"technology_usage,omitempty"`
}

type CategoryView struct {
	ID     uuid.UUID   `json:"id"`
	Slug   string      `json:"slug"`
	Name   string      `json:"name"`
	Skills []SkillView `json:"skills"`
}

type Repository interface {
	ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]CategoryView, error)

	ListCategoriesForAdmin(ctx context.Context) ([]domain.Category, error)
	CategoryByID(ctx context.Context, id uuid.UUID) (domain.Category, error)
	SaveCategory(ctx context.Context, category domain.Category, isNew bool) error
	DeleteCategory(ctx context.Context, id uuid.UUID) error

	ListSkillsForAdmin(ctx context.Context) ([]domain.Skill, error)
	SkillByID(ctx context.Context, id uuid.UUID) (domain.Skill, error)
	SaveSkill(ctx context.Context, skill domain.Skill, isNew bool) error
	DeleteSkill(ctx context.Context, id uuid.UUID) error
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
}

func NewService(repository Repository, cache Cache, log *slog.Logger) *Service {
	return &Service{repository: repository, cache: cache, log: log}
}

func (s *Service) ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]CategoryView, error) {
	key := cachePrefix + locale.String() + ":" + strconv.FormatBool(onlyVisible)

	var cached []CategoryView
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	categories, err := s.repository.ListForLocale(ctx, locale, onlyVisible)
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}

	s.cache.SetJSON(ctx, key, categories, listCacheTTL)
	return categories, nil
}

func (s *Service) ListCategoriesForAdmin(ctx context.Context) ([]domain.Category, error) {
	return s.repository.ListCategoriesForAdmin(ctx)
}

func (s *Service) ListSkillsForAdmin(ctx context.Context) ([]domain.Skill, error) {
	return s.repository.ListSkillsForAdmin(ctx)
}

func (s *Service) SaveCategory(ctx context.Context, category domain.Category, isNew bool) error {
	if err := category.Validate(); err != nil {
		return err
	}
	if err := s.repository.SaveCategory(ctx, category, isNew); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return nil
}

func (s *Service) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.DeleteCategory(ctx, id); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return nil
}

func (s *Service) SaveSkill(ctx context.Context, skill domain.Skill, isNew bool) error {
	if err := skill.Validate(); err != nil {
		return err
	}
	if _, err := s.repository.CategoryByID(ctx, skill.CategoryID); err != nil {
		var problems kernel.ValidationErrors
		problems.Add("category_id", "not_found", "the skill category does not exist")
		return problems
	}
	if err := s.repository.SaveSkill(ctx, skill, isNew); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return nil
}

func (s *Service) DeleteSkill(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.DeleteSkill(ctx, id); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return nil
}
