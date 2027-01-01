package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
)

type ProjectRepository interface {
	ListPublished(ctx context.Context, query PublicQuery) ([]ProjectSummary, int64, error)
	GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (ProjectDetail, error)

	ByID(ctx context.Context, id uuid.UUID) (domain.Project, error)
	ListForAdmin(ctx context.Context, limit, offset int32) ([]domain.Project, int64, error)
	Save(ctx context.Context, project domain.Project, isNew bool) error
	Delete(ctx context.Context, id uuid.UUID) error
	SlugTakenByAnother(ctx context.Context, locale kernel.Locale, slug string, projectID uuid.UUID) (bool, error)
}

type TechnologyRepository interface {
	List(ctx context.Context, usage *string, onlyVisible bool) ([]TechnologyView, error)
	TechnologyByID(ctx context.Context, id uuid.UUID) (domain.Technology, error)
	SaveTechnology(ctx context.Context, technology domain.Technology, isNew bool) error
	DeleteTechnology(ctx context.Context, id uuid.UUID) error
	AllTechnologiesExist(ctx context.Context, ids []uuid.UUID) (bool, error)
}

type CategoryRepository interface {
	ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]CategoryView, error)
	CategoryExists(ctx context.Context, id uuid.UUID) (bool, error)
	SaveCategory(ctx context.Context, category CategoryView, isNew bool) error
	DeleteCategory(ctx context.Context, id uuid.UUID) error
}

type Cache interface {
	GetJSON(ctx context.Context, key string, target any) bool
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration)
	InvalidatePrefix(ctx context.Context, prefix string)
}

type Revalidator interface {
	ContentChanged(ctx context.Context, kind string, locales []kernel.Locale)
}
