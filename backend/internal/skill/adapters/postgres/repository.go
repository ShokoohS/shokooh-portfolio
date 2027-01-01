package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/adapters/postgres/skilldb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill/domain"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *skilldb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: skilldb.New(pool)}
}

func (r *Repository) ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]app.CategoryView, error) {
	visibility := pgtype.Bool{Bool: onlyVisible, Valid: true}

	categoryRows, err := r.queries.ListSkillCategoriesForLocale(ctx, skilldb.ListSkillCategoriesForLocaleParams{
		Locale:      locale.String(),
		OnlyVisible: visibility,
	})
	if err != nil {
		return nil, fmt.Errorf("select skill categories: %w", err)
	}

	categories := make([]app.CategoryView, 0, len(categoryRows))
	byID := make(map[uuid.UUID]*app.CategoryView, len(categoryRows))
	for i := range categoryRows {
		categories = append(categories, app.CategoryView{
			ID:     categoryRows[i].ID,
			Slug:   categoryRows[i].Slug,
			Name:   categoryRows[i].Name,
			Skills: []app.SkillView{},
		})
	}
	for i := range categories {
		byID[categories[i].ID] = &categories[i]
	}

	skillRows, err := r.queries.ListSkillsForLocale(ctx, skilldb.ListSkillsForLocaleParams{
		Locale:      locale.String(),
		OnlyVisible: visibility,
	})
	if err != nil {
		return nil, fmt.Errorf("select skills: %w", err)
	}

	for i := range skillRows {
		category, found := byID[skillRows[i].CategoryID]
		if !found {
			continue
		}
		category.Skills = append(category.Skills, app.SkillView{
			ID:               skillRows[i].ID,
			Name:             skillRows[i].Name,
			Description:      skillRows[i].Description,
			ProficiencyLabel: skillRows[i].ProficiencyLabel,
			TechnologySlug:   skillRows[i].TechnologySlug,
			TechnologyUsage:  skillRows[i].TechnologyUsage,
		})
	}

	return categories, nil
}

func (r *Repository) ListCategoriesForAdmin(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.queries.ListSkillCategoriesForAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("select skill categories: %w", err)
	}

	categories := make([]domain.Category, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		category, err := toCategory(rows[i])
		if err != nil {
			return nil, err
		}
		categories = append(categories, category)
		ids = append(ids, rows[i].ID)
	}

	if len(ids) == 0 {
		return categories, nil
	}

	translations, err := r.queries.ListSkillTranslationsForCategories(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select skill category translations: %w", err)
	}

	byID := make(map[uuid.UUID]*domain.Category, len(categories))
	for i := range categories {
		byID[categories[i].ID] = &categories[i]
	}
	for i := range translations {
		locale, err := kernel.ParseLocale(translations[i].Locale)
		if err != nil {
			return nil, fmt.Errorf("skill category %s: %w", translations[i].CategoryID, err)
		}
		if target, found := byID[translations[i].CategoryID]; found {
			target.Translations = append(target.Translations, domain.Translation{
				Locale: locale,
				Name:   translations[i].Name,
			})
		}
	}

	return categories, nil
}

func (r *Repository) CategoryByID(ctx context.Context, id uuid.UUID) (domain.Category, error) {
	row, err := r.queries.GetSkillCategoryByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Category{}, kernel.ErrNotFound
		}
		return domain.Category{}, fmt.Errorf("select skill category: %w", err)
	}
	return toCategory(row)
}

func (r *Repository) SaveCategory(ctx context.Context, category domain.Category, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin skill category transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := skilldb.CreateSkillCategoryParams{
		ID:           category.ID,
		Slug:         category.Slug.String(),
		DisplayOrder: kernel.ToInt32(category.DisplayOrder),
		IsVisible:    category.IsVisible,
	}

	if isNew {
		if _, err := queries.CreateSkillCategory(ctx, params); err != nil {
			return wrapUnique(err, "insert skill category")
		}
	} else {
		if _, err := queries.UpdateSkillCategory(ctx, skilldb.UpdateSkillCategoryParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return wrapUnique(err, "update skill category")
		}
	}

	keepLocales := make([]string, 0, len(category.Translations))
	for _, translation := range category.Translations {
		if err := queries.UpsertSkillCategoryTranslation(ctx, skilldb.UpsertSkillCategoryTranslationParams{
			CategoryID: category.ID,
			Locale:     translation.Locale.String(),
			Name:       translation.Name,
		}); err != nil {
			return fmt.Errorf("upsert skill category translation: %w", err)
		}
		keepLocales = append(keepLocales, translation.Locale.String())
	}

	if err := queries.DeleteSkillCategoryTranslationsExcept(ctx, skilldb.DeleteSkillCategoryTranslationsExceptParams{
		CategoryID:  category.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune skill category translations: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit skill category transaction: %w", err)
	}
	return nil
}

func (r *Repository) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteSkillCategory(ctx, id)
	if err != nil {
		return fmt.Errorf("delete skill category: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) ListSkillsForAdmin(ctx context.Context) ([]domain.Skill, error) {
	rows, err := r.queries.ListSkillsForAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("select skills: %w", err)
	}

	skills := make([]domain.Skill, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		skill, err := toSkill(rows[i])
		if err != nil {
			return nil, err
		}
		skills = append(skills, skill)
		ids = append(ids, rows[i].ID)
	}

	if len(ids) == 0 {
		return skills, nil
	}

	translations, err := r.queries.ListTranslationsForSkills(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select skill translations: %w", err)
	}

	byID := make(map[uuid.UUID]*domain.Skill, len(skills))
	for i := range skills {
		byID[skills[i].ID] = &skills[i]
	}
	for i := range translations {
		locale, err := kernel.ParseLocale(translations[i].Locale)
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", translations[i].SkillID, err)
		}
		if target, found := byID[translations[i].SkillID]; found {
			target.Translations = append(target.Translations, domain.Translation{
				Locale:      locale,
				Name:        translations[i].Name,
				Description: translations[i].Description,
			})
		}
	}

	return skills, nil
}

func (r *Repository) SkillByID(ctx context.Context, id uuid.UUID) (domain.Skill, error) {
	row, err := r.queries.GetSkillByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Skill{}, kernel.ErrNotFound
		}
		return domain.Skill{}, fmt.Errorf("select skill: %w", err)
	}
	return toSkill(row)
}

func (r *Repository) SaveSkill(ctx context.Context, skill domain.Skill, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin skill transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	var label *string
	if skill.ProficiencyLabel != nil {
		value := skill.ProficiencyLabel.String()
		label = &value
	}

	params := skilldb.CreateSkillParams{
		ID:               skill.ID,
		CategoryID:       skill.CategoryID,
		TechnologyID:     skill.TechnologyID,
		ProficiencyLabel: label,
		DisplayOrder:     kernel.ToInt32(skill.DisplayOrder),
		IsVisible:        skill.IsVisible,
	}

	if isNew {
		if _, err := queries.CreateSkill(ctx, params); err != nil {
			return wrapUnique(err, "insert skill")
		}
	} else {
		if _, err := queries.UpdateSkill(ctx, skilldb.UpdateSkillParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return wrapUnique(err, "update skill")
		}
	}

	keepLocales := make([]string, 0, len(skill.Translations))
	for _, translation := range skill.Translations {
		if err := queries.UpsertSkillTranslation(ctx, skilldb.UpsertSkillTranslationParams{
			SkillID:     skill.ID,
			Locale:      translation.Locale.String(),
			Name:        translation.Name,
			Description: translation.Description,
		}); err != nil {
			return fmt.Errorf("upsert skill translation: %w", err)
		}
		keepLocales = append(keepLocales, translation.Locale.String())
	}

	if err := queries.DeleteSkillTranslationsExcept(ctx, skilldb.DeleteSkillTranslationsExceptParams{
		SkillID:     skill.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune skill translations: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit skill transaction: %w", err)
	}
	return nil
}

func (r *Repository) DeleteSkill(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteSkill(ctx, id)
	if err != nil {
		return fmt.Errorf("delete skill: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func toCategory(row skilldb.SkillCategory) (domain.Category, error) {
	slug, err := kernel.NewSlug(row.Slug)
	if err != nil {
		return domain.Category{}, fmt.Errorf("skill category %s: %w", row.ID, err)
	}
	return domain.Category{
		ID:           row.ID,
		Slug:         slug,
		DisplayOrder: int(row.DisplayOrder),
		IsVisible:    row.IsVisible,
		Translations: []domain.Translation{},
	}, nil
}

func toSkill(row skilldb.Skill) (domain.Skill, error) {
	skill := domain.Skill{
		ID:           row.ID,
		CategoryID:   row.CategoryID,
		TechnologyID: row.TechnologyID,
		DisplayOrder: int(row.DisplayOrder),
		IsVisible:    row.IsVisible,
		Translations: []domain.Translation{},
	}

	if row.ProficiencyLabel != nil {
		label, err := domain.ParseProficiencyLabel(*row.ProficiencyLabel)
		if err != nil {
			return domain.Skill{}, fmt.Errorf("skill %s: %w", row.ID, err)
		}
		skill.ProficiencyLabel = &label
	}

	return skill, nil
}

func wrapUnique(err error, action string) error {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
		return kernel.ErrAlreadyExists
	}
	return fmt.Errorf("%s: %w", action, err)
}
