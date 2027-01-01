package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/adapters/postgres/projectdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
)

const uniqueViolation = "23505"

type Repository struct {
	pool    *pgxpool.Pool
	queries *projectdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: projectdb.New(pool)}
}

func (r *Repository) ListPublished(ctx context.Context, query app.PublicQuery) ([]app.ProjectSummary, int64, error) {
	params := projectdb.ListPublishedProjectsParams{
		Locale:         query.Locale.String(),
		CategorySlug:   query.CategorySlug,
		TechnologySlug: query.TechnologySlug,
		Featured:       optionalBool(query.Featured),
		PageLimit:      query.Limit(),
		PageOffset:     query.Offset(),
	}

	rows, err := r.queries.ListPublishedProjects(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("select published projects: %w", err)
	}

	total, err := r.queries.CountPublishedProjects(ctx, projectdb.CountPublishedProjectsParams{
		Locale:         params.Locale,
		CategorySlug:   params.CategorySlug,
		TechnologySlug: params.TechnologySlug,
		Featured:       params.Featured,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count published projects: %w", err)
	}

	summaries := make([]app.ProjectSummary, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		summaries = append(summaries, toSummary(rows[i]))
		ids = append(ids, rows[i].ID)
	}

	byProject, err := r.technologiesByProject(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range summaries {
		summaries[i].Technologies = byProject[summaries[i].ID]
	}

	return summaries, total, nil
}

func (r *Repository) GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (app.ProjectDetail, error) {
	row, err := r.queries.GetPublishedProjectBySlug(ctx, projectdb.GetPublishedProjectBySlugParams{
		Locale: locale.String(),
		Slug:   slug,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ProjectDetail{}, kernel.ErrNotFound
		}
		return app.ProjectDetail{}, fmt.Errorf("select published project: %w", err)
	}

	detail := app.ProjectDetail{
		ProjectSummary: app.ProjectSummary{
			ID:            row.ID,
			Slug:          row.Slug,
			Title:         row.Title,
			Summary:       row.Summary,
			IsFeatured:    row.IsFeatured,
			RepositoryURL: row.RepositoryUrl,
			LiveDemoURL:   row.LiveDemoUrl,
			StartedOn:     row.StartedOn,
			EndedOn:       row.EndedOn,
			PublishedAt:   row.PublishedAt,
			Category:      toCategoryRef(row.CategorySlug, row.CategoryName),
		},
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		Sections:       []app.SectionView{},
		Related:        []app.RelatedProjectView{},
	}

	sections, err := r.queries.ListSectionsForTranslations(ctx, []uuid.UUID{row.TranslationID})
	if err != nil {
		return app.ProjectDetail{}, fmt.Errorf("select case study sections: %w", err)
	}
	for i := range sections {
		detail.Sections = append(detail.Sections, app.SectionView{
			Kind:         sections[i].Kind,
			DisplayOrder: int(sections[i].DisplayOrder),
			Body:         sections[i].Body,
		})
	}

	byProject, err := r.technologiesByProject(ctx, []uuid.UUID{row.ID})
	if err != nil {
		return app.ProjectDetail{}, err
	}
	detail.Technologies = byProject[row.ID]

	related, err := r.queries.ListRelatedPublishedProjects(ctx, projectdb.ListRelatedPublishedProjectsParams{
		Locale:    locale.String(),
		ProjectID: row.ID,
	})
	if err != nil {
		return app.ProjectDetail{}, fmt.Errorf("select related projects: %w", err)
	}
	for i := range related {
		detail.Related = append(detail.Related, app.RelatedProjectView{
			Slug:    related[i].Slug,
			Title:   related[i].Title,
			Summary: related[i].Summary,
		})
	}

	return detail, nil
}

func (r *Repository) technologiesByProject(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID][]app.TechnologyView, error) {
	byProject := make(map[uuid.UUID][]app.TechnologyView, len(projectIDs))
	if len(projectIDs) == 0 {
		return byProject, nil
	}

	rows, err := r.queries.ListTechnologiesForProjects(ctx, projectIDs)
	if err != nil {
		return nil, fmt.Errorf("select project technologies: %w", err)
	}

	for i := range rows {
		byProject[rows[i].ProjectID] = append(byProject[rows[i].ProjectID], app.TechnologyView{
			ID:      rows[i].ID,
			Slug:    rows[i].Slug,
			Name:    rows[i].Name,
			IconKey: rows[i].IconKey,
			Usage:   rows[i].UsageContext,
		})
	}

	for _, id := range projectIDs {
		if _, found := byProject[id]; !found {
			byProject[id] = []app.TechnologyView{}
		}
	}
	return byProject, nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.Project, error) {
	row, err := r.queries.GetProjectByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Project{}, kernel.ErrNotFound
		}
		return domain.Project{}, fmt.Errorf("select project: %w", err)
	}

	projects, err := r.hydrate(ctx, []projectdb.Project{row})
	if err != nil {
		return domain.Project{}, err
	}
	return projects[0], nil
}

func (r *Repository) ListForAdmin(ctx context.Context, limit, offset int32) ([]domain.Project, int64, error) {
	rows, err := r.queries.ListProjectsForAdmin(ctx, projectdb.ListProjectsForAdminParams{
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("select projects: %w", err)
	}

	total, err := r.queries.CountProjects(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count projects: %w", err)
	}

	records := make([]projectdb.Project, 0, len(rows))
	for i := range rows {
		records = append(records, projectdb.Project{
			ID:            rows[i].ID,
			CategoryID:    rows[i].CategoryID,
			IsFeatured:    rows[i].IsFeatured,
			DisplayOrder:  rows[i].DisplayOrder,
			RepositoryUrl: rows[i].RepositoryUrl,
			LiveDemoUrl:   rows[i].LiveDemoUrl,
			StartedOn:     rows[i].StartedOn,
			EndedOn:       rows[i].EndedOn,
			CreatedAt:     rows[i].CreatedAt,
			UpdatedAt:     rows[i].UpdatedAt,
		})
	}

	projects, err := r.hydrate(ctx, records)
	if err != nil {
		return nil, 0, err
	}
	return projects, total, nil
}

func (r *Repository) hydrate(ctx context.Context, records []projectdb.Project) ([]domain.Project, error) {
	projects := make([]domain.Project, 0, len(records))
	ids := make([]uuid.UUID, 0, len(records))

	for i := range records {
		period, err := kernel.NewDateRange(records[i].StartedOn, records[i].EndedOn)
		if err != nil {
			return nil, fmt.Errorf("project %s: %w", records[i].ID, err)
		}
		projects = append(projects, domain.Project{
			ID:            records[i].ID,
			CategoryID:    records[i].CategoryID,
			IsFeatured:    records[i].IsFeatured,
			DisplayOrder:  int(records[i].DisplayOrder),
			RepositoryURL: records[i].RepositoryUrl,
			LiveDemoURL:   records[i].LiveDemoUrl,
			Period:        period,
			Translations:  []domain.Translation{},
			TechnologyIDs: []uuid.UUID{},
			CreatedAt:     records[i].CreatedAt,
			UpdatedAt:     records[i].UpdatedAt,
		})
		ids = append(ids, records[i].ID)
	}

	if len(ids) == 0 {
		return projects, nil
	}

	translations, err := r.queries.ListTranslationsForProjects(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select project translations: %w", err)
	}

	translationIDs := make([]uuid.UUID, 0, len(translations))
	for i := range translations {
		translationIDs = append(translationIDs, translations[i].ID)
	}

	sections, err := r.queries.ListSectionsForTranslations(ctx, translationIDs)
	if err != nil {
		return nil, fmt.Errorf("select case study sections: %w", err)
	}

	sectionsByTranslation := make(map[uuid.UUID][]domain.Section, len(translationIDs))
	for i := range sections {
		kind, err := domain.ParseSectionKind(sections[i].Kind)
		if err != nil {
			return nil, fmt.Errorf("section %s: %w", sections[i].ID, err)
		}
		sectionsByTranslation[sections[i].TranslationID] = append(
			sectionsByTranslation[sections[i].TranslationID],
			domain.Section{
				ID:           sections[i].ID,
				Kind:         kind,
				DisplayOrder: int(sections[i].DisplayOrder),
				Body:         sections[i].Body,
			})
	}

	byProject := make(map[uuid.UUID][]domain.Translation, len(ids))
	for i := range translations {
		translation, err := toTranslation(translations[i])
		if err != nil {
			return nil, err
		}
		translation.Sections = sectionsByTranslation[translations[i].ID]
		if translation.Sections == nil {
			translation.Sections = []domain.Section{}
		}
		byProject[translations[i].ProjectID] = append(byProject[translations[i].ProjectID], translation)
	}

	technologyRows, err := r.queries.ListTechnologiesForProjects(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select project technologies: %w", err)
	}
	technologiesByProject := make(map[uuid.UUID][]uuid.UUID, len(ids))
	for i := range technologyRows {
		technologiesByProject[technologyRows[i].ProjectID] = append(
			technologiesByProject[technologyRows[i].ProjectID], technologyRows[i].ID)
	}

	for i := range projects {
		if found := byProject[projects[i].ID]; found != nil {
			projects[i].Translations = found
		}
		if found := technologiesByProject[projects[i].ID]; found != nil {
			projects[i].TechnologyIDs = found
		}
	}

	return projects, nil
}

func (r *Repository) Save(ctx context.Context, project domain.Project, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin project transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := projectdb.CreateProjectParams{
		ID:            project.ID,
		CategoryID:    project.CategoryID,
		IsFeatured:    project.IsFeatured,
		DisplayOrder:  kernel.ToInt32(project.DisplayOrder),
		RepositoryUrl: project.RepositoryURL,
		LiveDemoUrl:   project.LiveDemoURL,
		StartedOn:     project.Period.Start,
		EndedOn:       project.Period.End,
	}

	if isNew {
		if _, err := queries.CreateProject(ctx, params); err != nil {
			return wrapUnique(err, "insert project")
		}
	} else {
		if _, err := queries.UpdateProject(ctx, projectdb.UpdateProjectParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return wrapUnique(err, "update project")
		}
	}

	keepLocales := make([]string, 0, len(project.Translations))
	for i := range project.Translations {
		keepLocales = append(keepLocales, project.Translations[i].Locale.String())
	}

	if err := queries.DeleteProjectTranslationsExcept(ctx, projectdb.DeleteProjectTranslationsExceptParams{
		ProjectID:   project.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune project translations: %w", err)
	}

	for i := range project.Translations {
		translation := &project.Translations[i]

		stored, err := queries.UpsertProjectTranslation(ctx, projectdb.UpsertProjectTranslationParams{
			ID:             translation.ID,
			ProjectID:      project.ID,
			Locale:         translation.Locale.String(),
			Slug:           translation.Slug.String(),
			Title:          translation.Title,
			Summary:        translation.Summary,
			SeoTitle:       translation.SEOTitle,
			SeoDescription: translation.SEODescription,
			Status:         translation.Status.String(),
			PublishedAt:    translation.PublishedAt,
			SearchText:     projectSearchText(translation),
		})
		if err != nil {
			return wrapUnique(err, "upsert project translation")
		}

		if err := queries.DeleteSectionsForTranslation(ctx, stored.ID); err != nil {
			return fmt.Errorf("clear case study sections: %w", err)
		}
		for _, section := range translation.Sections {
			if err := queries.InsertSection(ctx, projectdb.InsertSectionParams{
				ID:            section.ID,
				TranslationID: stored.ID,
				Kind:          section.Kind.String(),
				DisplayOrder:  kernel.ToInt32(section.DisplayOrder),
				Body:          section.Body,
			}); err != nil {
				return fmt.Errorf("insert case study section: %w", err)
			}
		}
	}

	if err := queries.DeleteProjectTechnologies(ctx, project.ID); err != nil {
		return fmt.Errorf("clear project technologies: %w", err)
	}
	for index, technologyID := range project.TechnologyIDs {
		if err := queries.InsertProjectTechnology(ctx, projectdb.InsertProjectTechnologyParams{
			ProjectID:    project.ID,
			TechnologyID: technologyID,
			DisplayOrder: kernel.ToInt32(index),
		}); err != nil {
			return fmt.Errorf("link project technology: %w", err)
		}
	}

	if err := queries.DeleteRelatedProjects(ctx, project.ID); err != nil {
		return fmt.Errorf("clear related projects: %w", err)
	}
	for index, relatedID := range project.RelatedProjectIDs {
		if err := queries.InsertRelatedProject(ctx, projectdb.InsertRelatedProjectParams{
			ProjectID:        project.ID,
			RelatedProjectID: relatedID,
			DisplayOrder:     kernel.ToInt32(index),
		}); err != nil {
			return fmt.Errorf("link related project: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit project transaction: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteProject(ctx, id)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) SlugTakenByAnother(ctx context.Context, locale kernel.Locale, slug string, projectID uuid.UUID) (bool, error) {
	taken, err := r.queries.SlugOwnedByAnotherProject(ctx, projectdb.SlugOwnedByAnotherProjectParams{
		Locale:    locale.String(),
		Slug:      slug,
		ProjectID: projectID,
	})
	if err != nil {
		return false, fmt.Errorf("check slug uniqueness: %w", err)
	}
	return taken, nil
}

func projectSearchText(translation *domain.Translation) string {
	parts := make([]string, 0, 3+len(translation.Sections))
	parts = append(parts, translation.Title, translation.Summary, translation.Slug.String())
	for i := range translation.Sections {
		parts = append(parts, translation.Sections[i].Body)
	}
	return kernel.NormaliseForSearch(parts...)
}

func toSummary(row projectdb.ListPublishedProjectsRow) app.ProjectSummary {
	return app.ProjectSummary{
		ID:            row.ID,
		Slug:          row.Slug,
		Title:         row.Title,
		Summary:       row.Summary,
		IsFeatured:    row.IsFeatured,
		RepositoryURL: row.RepositoryUrl,
		LiveDemoURL:   row.LiveDemoUrl,
		StartedOn:     row.StartedOn,
		EndedOn:       row.EndedOn,
		PublishedAt:   row.PublishedAt,
		Category:      toCategoryRef(row.CategorySlug, row.CategoryName),
		Technologies:  []app.TechnologyView{},
	}
}

func toCategoryRef(slug, name *string) *app.CategoryRef {
	if slug == nil {
		return nil
	}
	ref := app.CategoryRef{Slug: *slug}
	if name != nil {
		ref.Name = *name
	}
	return &ref
}

func toTranslation(row projectdb.ListTranslationsForProjectsRow) (domain.Translation, error) {
	locale, err := kernel.ParseLocale(row.Locale)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("translation %s: %w", row.ID, err)
	}
	slug, err := kernel.NewSlug(row.Slug)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("translation %s: %w", row.ID, err)
	}
	status, err := kernel.ParsePublicationStatus(row.Status)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("translation %s: %w", row.ID, err)
	}

	return domain.Translation{
		ID:             row.ID,
		Locale:         locale,
		Slug:           slug,
		Title:          row.Title,
		Summary:        row.Summary,
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		Status:         status,
		PublishedAt:    row.PublishedAt,
		Sections:       []domain.Section{},
	}, nil
}

func optionalBool(value *bool) pgtype.Bool {
	if value == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *value, Valid: true}
}

func wrapUnique(err error, action string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return kernel.ErrAlreadyExists
	}
	return fmt.Errorf("%s: %w", action, err)
}
