package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/adapters/postgres/experiencedb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *experiencedb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: experiencedb.New(pool)}
}

func (r *Repository) ListForLocale(ctx context.Context, locale kernel.Locale, onlyVisible bool) ([]app.ExperienceView, error) {
	rows, err := r.queries.ListExperiencesForLocale(ctx, experiencedb.ListExperiencesForLocaleParams{
		Locale:      locale.String(),
		OnlyVisible: pgtype.Bool{Bool: onlyVisible, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("select experiences: %w", err)
	}

	views := make([]app.ExperienceView, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		views = append(views, app.ExperienceView{
			ID:                 rows[i].ID,
			CompanyName:        rows[i].CompanyName,
			CompanyURL:         rows[i].CompanyUrl,
			Location:           rows[i].Location,
			JobTitle:           rows[i].JobTitle,
			CompanyDescription: rows[i].CompanyDescription,
			Summary:            rows[i].Summary,
			StartedOn:          rows[i].StartedOn,
			EndedOn:            rows[i].EndedOn,
			IsCurrent:          rows[i].EndedOn == nil,
			Responsibilities:   []string{},
			Achievements:       []string{},
			Technologies:       []app.TechnologyView{},
		})
		ids = append(ids, rows[i].ID)
	}

	if len(ids) == 0 {
		return views, nil
	}

	highlights, err := r.queries.ListHighlightsForExperiences(ctx, experiencedb.ListHighlightsForExperiencesParams{
		ExperienceIds: ids,
		Locale:        locale.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("select experience highlights: %w", err)
	}

	byExperience := make(map[uuid.UUID]*app.ExperienceView, len(views))
	for i := range views {
		byExperience[views[i].ID] = &views[i]
	}

	for i := range highlights {
		view, found := byExperience[highlights[i].ExperienceID]
		if !found {
			continue
		}
		if highlights[i].Kind == domain.HighlightAchievement.String() {
			view.Achievements = append(view.Achievements, highlights[i].Body)
			continue
		}
		view.Responsibilities = append(view.Responsibilities, highlights[i].Body)
	}

	technologies, err := r.queries.ListTechnologiesForExperiences(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select experience technologies: %w", err)
	}
	for i := range technologies {
		view, found := byExperience[technologies[i].ExperienceID]
		if !found {
			continue
		}
		view.Technologies = append(view.Technologies, app.TechnologyView{
			ID:      technologies[i].ID,
			Slug:    technologies[i].Slug,
			Name:    technologies[i].Name,
			IconKey: technologies[i].IconKey,
			Usage:   technologies[i].UsageContext,
		})
	}

	return views, nil
}

func (r *Repository) ListForAdmin(ctx context.Context) ([]domain.Experience, error) {
	rows, err := r.queries.ListExperiencesForAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("select experiences: %w", err)
	}
	return r.hydrate(ctx, rows)
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.Experience, error) {
	row, err := r.queries.GetExperienceByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Experience{}, kernel.ErrNotFound
		}
		return domain.Experience{}, fmt.Errorf("select experience: %w", err)
	}

	experiences, err := r.hydrate(ctx, []experiencedb.Experience{row})
	if err != nil {
		return domain.Experience{}, err
	}
	return experiences[0], nil
}

func (r *Repository) hydrate(ctx context.Context, rows []experiencedb.Experience) ([]domain.Experience, error) {
	experiences := make([]domain.Experience, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))

	for i := range rows {
		period, err := kernel.NewDateRange(&rows[i].StartedOn, rows[i].EndedOn)
		if err != nil {
			return nil, fmt.Errorf("experience %s: %w", rows[i].ID, err)
		}
		experiences = append(experiences, domain.Experience{
			ID:            rows[i].ID,
			CompanyName:   rows[i].CompanyName,
			CompanyURL:    rows[i].CompanyUrl,
			Location:      rows[i].Location,
			Period:        period,
			DisplayOrder:  int(rows[i].DisplayOrder),
			IsVisible:     rows[i].IsVisible,
			Translations:  []domain.Translation{},
			Highlights:    []domain.Highlight{},
			TechnologyIDs: []uuid.UUID{},
			CreatedAt:     rows[i].CreatedAt,
			UpdatedAt:     rows[i].UpdatedAt,
		})
		ids = append(ids, rows[i].ID)
	}

	if len(ids) == 0 {
		return experiences, nil
	}

	byID := make(map[uuid.UUID]*domain.Experience, len(experiences))
	for i := range experiences {
		byID[experiences[i].ID] = &experiences[i]
	}

	translations, err := r.queries.ListTranslationsForExperiences(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select experience translations: %w", err)
	}
	for i := range translations {
		locale, err := kernel.ParseLocale(translations[i].Locale)
		if err != nil {
			return nil, fmt.Errorf("experience %s: %w", translations[i].ExperienceID, err)
		}
		if target, found := byID[translations[i].ExperienceID]; found {
			target.Translations = append(target.Translations, domain.Translation{
				Locale:             locale,
				JobTitle:           translations[i].JobTitle,
				CompanyDescription: translations[i].CompanyDescription,
				Summary:            translations[i].Summary,
			})
		}
	}

	highlights, err := r.queries.ListAllHighlightsForExperiences(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select experience highlights: %w", err)
	}
	for i := range highlights {
		locale, err := kernel.ParseLocale(highlights[i].Locale)
		if err != nil {
			return nil, fmt.Errorf("highlight %s: %w", highlights[i].ID, err)
		}
		kind, err := domain.ParseHighlightKind(highlights[i].Kind)
		if err != nil {
			return nil, fmt.Errorf("highlight %s: %w", highlights[i].ID, err)
		}
		if target, found := byID[highlights[i].ExperienceID]; found {
			target.Highlights = append(target.Highlights, domain.Highlight{
				ID:           highlights[i].ID,
				Locale:       locale,
				Kind:         kind,
				Body:         highlights[i].Body,
				DisplayOrder: int(highlights[i].DisplayOrder),
			})
		}
	}

	technologies, err := r.queries.ListTechnologiesForExperiences(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select experience technologies: %w", err)
	}
	for i := range technologies {
		if target, found := byID[technologies[i].ExperienceID]; found {
			target.TechnologyIDs = append(target.TechnologyIDs, technologies[i].ID)
		}
	}

	return experiences, nil
}

func (r *Repository) Save(ctx context.Context, experience domain.Experience, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin experience transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := experiencedb.CreateExperienceParams{
		ID:           experience.ID,
		CompanyName:  experience.CompanyName,
		CompanyUrl:   experience.CompanyURL,
		Location:     experience.Location,
		StartedOn:    *experience.Period.Start,
		EndedOn:      experience.Period.End,
		DisplayOrder: kernel.ToInt32(experience.DisplayOrder),
		IsVisible:    experience.IsVisible,
	}

	if isNew {
		if _, err := queries.CreateExperience(ctx, params); err != nil {
			return fmt.Errorf("insert experience: %w", err)
		}
	} else {
		if _, err := queries.UpdateExperience(ctx, experiencedb.UpdateExperienceParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return fmt.Errorf("update experience: %w", err)
		}
	}

	keepLocales := make([]string, 0, len(experience.Translations))
	for _, translation := range experience.Translations {
		if err := queries.UpsertExperienceTranslation(ctx, experiencedb.UpsertExperienceTranslationParams{
			ExperienceID:       experience.ID,
			Locale:             translation.Locale.String(),
			JobTitle:           translation.JobTitle,
			CompanyDescription: translation.CompanyDescription,
			Summary:            translation.Summary,
		}); err != nil {
			return fmt.Errorf("upsert experience translation: %w", err)
		}
		keepLocales = append(keepLocales, translation.Locale.String())
	}

	if err := queries.DeleteExperienceTranslationsExcept(ctx, experiencedb.DeleteExperienceTranslationsExceptParams{
		ExperienceID: experience.ID,
		KeepLocales:  keepLocales,
	}); err != nil {
		return fmt.Errorf("prune experience translations: %w", err)
	}

	if err := queries.DeleteHighlightsForExperience(ctx, experience.ID); err != nil {
		return fmt.Errorf("clear experience highlights: %w", err)
	}
	for _, highlight := range experience.Highlights {
		if err := queries.InsertExperienceHighlight(ctx, experiencedb.InsertExperienceHighlightParams{
			ID:           highlight.ID,
			ExperienceID: experience.ID,
			Locale:       highlight.Locale.String(),
			Kind:         highlight.Kind.String(),
			Body:         highlight.Body,
			DisplayOrder: kernel.ToInt32(highlight.DisplayOrder),
		}); err != nil {
			return fmt.Errorf("insert experience highlight: %w", err)
		}
	}

	if err := queries.DeleteExperienceTechnologies(ctx, experience.ID); err != nil {
		return fmt.Errorf("clear experience technologies: %w", err)
	}
	for index, technologyID := range experience.TechnologyIDs {
		if err := queries.InsertExperienceTechnology(ctx, experiencedb.InsertExperienceTechnologyParams{
			ExperienceID: experience.ID,
			TechnologyID: technologyID,
			DisplayOrder: kernel.ToInt32(index),
		}); err != nil {
			return fmt.Errorf("link experience technology: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit experience transaction: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteExperience(ctx, id)
	if err != nil {
		return fmt.Errorf("delete experience: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) AllTechnologiesExist(ctx context.Context, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}

	var found int64
	err := r.pool.QueryRow(ctx,
		"SELECT count(*) FROM technologies WHERE id = ANY($1::uuid[])", ids).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("count technologies: %w", err)
	}
	return found == int64(len(ids)), nil
}
