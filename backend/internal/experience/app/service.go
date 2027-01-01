package app

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	cachePrefix  = "public:experiences:"
	listCacheTTL = 15 * time.Minute
)

type TechnologyView struct {
	ID      uuid.UUID `json:"id"`
	Slug    string    `json:"slug"`
	Name    string    `json:"name"`
	IconKey *string   `json:"icon_key,omitempty"`
	Usage   string    `json:"usage_context"`
}

type HighlightView struct {
	Kind string `json:"kind"`
	Body string `json:"body"`
}

type ExperienceView struct {
	ID                 uuid.UUID        `json:"id"`
	CompanyName        string           `json:"company_name"`
	CompanyURL         *string          `json:"company_url,omitempty"`
	Location           string           `json:"location"`
	JobTitle           string           `json:"job_title"`
	CompanyDescription string           `json:"company_description"`
	Summary            string           `json:"summary"`
	StartedOn          time.Time        `json:"started_on"`
	EndedOn            *time.Time       `json:"ended_on,omitempty"`
	IsCurrent          bool             `json:"is_current"`
	Responsibilities   []string         `json:"responsibilities"`
	Achievements       []string         `json:"achievements"`
	Technologies       []TechnologyView `json:"technologies"`
}

type Repository interface {
	ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]ExperienceView, error)
	ListForAdmin(ctx context.Context) ([]domain.Experience, error)
	ByID(ctx context.Context, id uuid.UUID) (domain.Experience, error)
	Save(ctx context.Context, experience domain.Experience, isNew bool) error
	Delete(ctx context.Context, id uuid.UUID) error
	AllTechnologiesExist(ctx context.Context, ids []uuid.UUID) (bool, error)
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

func (s *Service) ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]ExperienceView, error) {
	key := cachePrefix + locale.String() + ":" + strconv.FormatBool(onlyVisible)

	var cached []ExperienceView
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	experiences, err := s.repository.ListForLocale(ctx, locale, onlyVisible)
	if err != nil {
		return nil, fmt.Errorf("list experiences: %w", err)
	}

	s.cache.SetJSON(ctx, key, experiences, listCacheTTL)
	return experiences, nil
}

func (s *Service) ListForAdmin(ctx context.Context) ([]domain.Experience, error) {
	return s.repository.ListForAdmin(ctx)
}

func (s *Service) GetForAdmin(ctx context.Context, id uuid.UUID) (domain.Experience, error) {
	return s.repository.ByID(ctx, id)
}

type SaveCommand struct {
	ID            uuid.UUID
	CompanyName   string
	CompanyURL    *string
	Location      string
	StartedOn     *time.Time
	EndedOn       *time.Time
	DisplayOrder  int
	IsVisible     bool
	TechnologyIDs []uuid.UUID
	Translations  []TranslationInput
}

type TranslationInput struct {
	Locale             kernel.Locale
	JobTitle           string
	CompanyDescription string
	Summary            string
	Responsibilities   []string
	Achievements       []string
}

func (s *Service) Create(ctx context.Context, cmd SaveCommand) (domain.Experience, error) {
	cmd.ID = uuid.Must(uuid.NewV7())
	return s.save(ctx, cmd, true)
}

func (s *Service) Update(ctx context.Context, cmd SaveCommand) (domain.Experience, error) {
	if _, err := s.repository.ByID(ctx, cmd.ID); err != nil {
		return domain.Experience{}, err
	}
	return s.save(ctx, cmd, false)
}

func (s *Service) save(ctx context.Context, cmd SaveCommand, isNew bool) (domain.Experience, error) {
	period, err := kernel.NewDateRange(cmd.StartedOn, cmd.EndedOn)
	if err != nil {
		return domain.Experience{}, err
	}

	experience := domain.Experience{
		ID:            cmd.ID,
		CompanyName:   cmd.CompanyName,
		CompanyURL:    cmd.CompanyURL,
		Location:      cmd.Location,
		Period:        period,
		DisplayOrder:  cmd.DisplayOrder,
		IsVisible:     cmd.IsVisible,
		TechnologyIDs: cmd.TechnologyIDs,
	}

	for _, input := range cmd.Translations {
		experience.Translations = append(experience.Translations, domain.Translation{
			Locale:             input.Locale,
			JobTitle:           input.JobTitle,
			CompanyDescription: input.CompanyDescription,
			Summary:            input.Summary,
		})

		experience.Highlights = append(experience.Highlights,
			buildHighlights(input.Locale, domain.HighlightResponsibility, input.Responsibilities)...)
		experience.Highlights = append(experience.Highlights,
			buildHighlights(input.Locale, domain.HighlightAchievement, input.Achievements)...)
	}

	if err := experience.Validate(); err != nil {
		return domain.Experience{}, err
	}

	if len(experience.TechnologyIDs) > 0 {
		allExist, err := s.repository.AllTechnologiesExist(ctx, experience.TechnologyIDs)
		if err != nil {
			return domain.Experience{}, fmt.Errorf("verify technologies: %w", err)
		}
		if !allExist {
			var problems kernel.ValidationErrors
			problems.Add("technology_ids", "not_found", "one or more technologies do not exist")
			return domain.Experience{}, problems
		}
	}

	if err := s.repository.Save(ctx, experience, isNew); err != nil {
		return domain.Experience{}, fmt.Errorf("save experience: %w", err)
	}

	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return experience, nil
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.repository.Delete(ctx, id); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, cachePrefix)
	return nil
}

func buildHighlights(locale kernel.Locale, kind domain.HighlightKind, bodies []string) []domain.Highlight {
	highlights := make([]domain.Highlight, 0, len(bodies))
	for index, body := range bodies {
		highlights = append(highlights, domain.Highlight{
			ID:           uuid.Must(uuid.NewV7()),
			Locale:       locale,
			Kind:         kind,
			Body:         body,
			DisplayOrder: index,
		})
	}
	return highlights
}
