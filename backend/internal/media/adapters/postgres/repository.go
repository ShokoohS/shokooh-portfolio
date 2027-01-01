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
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/adapters/postgres/mediadb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/domain"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *mediadb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: mediadb.New(pool)}
}

func (r *Repository) Create(ctx context.Context, asset domain.Asset) (domain.Asset, error) {
	row, err := r.queries.CreateMediaAsset(ctx, mediadb.CreateMediaAssetParams{
		ID:               asset.ID,
		Bucket:           asset.Bucket,
		StorageKey:       asset.StorageKey,
		OriginalFilename: asset.OriginalFilename,
		MimeType:         asset.MIMEType,
		SizeBytes:        asset.SizeBytes,
		Width:            optionalInt32(asset.Width),
		Height:           optionalInt32(asset.Height),
		ChecksumSha256:   asset.ChecksumSHA256,
		Kind:             asset.Kind.String(),
		UploadedBy:       asset.UploadedBy,
	})
	if err != nil {
		return domain.Asset{}, fmt.Errorf("insert media asset: %w", err)
	}
	return toAsset(row)
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.Asset, error) {
	row, err := r.queries.GetMediaAssetByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Asset{}, kernel.ErrNotFound
		}
		return domain.Asset{}, fmt.Errorf("select media asset: %w", err)
	}

	asset, err := toAsset(row)
	if err != nil {
		return domain.Asset{}, err
	}

	translations, err := r.translationsFor(ctx, []uuid.UUID{id})
	if err != nil {
		return domain.Asset{}, err
	}
	asset.Translations = translations[id]
	return asset, nil
}

func (r *Repository) ByChecksum(ctx context.Context, checksum []byte) (domain.Asset, error) {
	row, err := r.queries.FindMediaAssetByChecksum(ctx, checksum)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Asset{}, kernel.ErrNotFound
		}
		return domain.Asset{}, fmt.Errorf("select media asset by checksum: %w", err)
	}
	return toAsset(row)
}

func (r *Repository) List(ctx context.Context, kind *string, limit, offset int32) ([]domain.Asset, int64, error) {
	rows, err := r.queries.ListMediaAssets(ctx, mediadb.ListMediaAssetsParams{
		Kind:       kind,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("select media assets: %w", err)
	}

	total, err := r.queries.CountMediaAssets(ctx, kind)
	if err != nil {
		return nil, 0, fmt.Errorf("count media assets: %w", err)
	}

	assets := make([]domain.Asset, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		asset, err := toAsset(rows[i])
		if err != nil {
			return nil, 0, err
		}
		assets = append(assets, asset)
		ids = append(ids, rows[i].ID)
	}

	translations, err := r.translationsFor(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range assets {
		assets[i].Translations = translations[assets[i].ID]
	}

	return assets, total, nil
}

func (r *Repository) translationsFor(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]domain.Translation, error) {
	byAsset := make(map[uuid.UUID][]domain.Translation, len(ids))
	if len(ids) == 0 {
		return byAsset, nil
	}

	rows, err := r.queries.ListTranslationsForMediaAssets(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select media translations: %w", err)
	}

	for i := range rows {
		locale, err := kernel.ParseLocale(rows[i].Locale)
		if err != nil {
			return nil, fmt.Errorf("media asset %s: %w", rows[i].MediaAssetID, err)
		}
		byAsset[rows[i].MediaAssetID] = append(byAsset[rows[i].MediaAssetID], domain.Translation{
			Locale:  locale,
			AltText: rows[i].AltText,
			Caption: rows[i].Caption,
		})
	}

	for _, id := range ids {
		if _, found := byAsset[id]; !found {
			byAsset[id] = []domain.Translation{}
		}
	}
	return byAsset, nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteMediaAsset(ctx, id)
	if err != nil {
		return fmt.Errorf("delete media asset: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) ReplaceTranslations(ctx context.Context, id uuid.UUID, translations []domain.Translation) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin media transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	keepLocales := make([]string, 0, len(translations))
	for _, translation := range translations {
		if err := queries.UpsertMediaAssetTranslation(ctx, mediadb.UpsertMediaAssetTranslationParams{
			MediaAssetID: id,
			Locale:       translation.Locale.String(),
			AltText:      translation.AltText,
			Caption:      translation.Caption,
		}); err != nil {
			return fmt.Errorf("upsert media translation: %w", err)
		}
		keepLocales = append(keepLocales, translation.Locale.String())
	}

	if err := queries.DeleteMediaAssetTranslationsExcept(ctx, mediadb.DeleteMediaAssetTranslationsExceptParams{
		MediaAssetID: id,
		KeepLocales:  keepLocales,
	}); err != nil {
		return fmt.Errorf("prune media translations: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit media transaction: %w", err)
	}
	return nil
}

func (r *Repository) PublishResume(ctx context.Context, assetID uuid.UUID, locale kernel.Locale) (app.ResumeView, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return app.ResumeView{}, fmt.Errorf("begin resume transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	version, err := queries.NextResumeVersion(ctx, locale.String())
	if err != nil {
		return app.ResumeView{}, fmt.Errorf("determine resume version: %w", err)
	}

	if err := queries.ClearCurrentResume(ctx, locale.String()); err != nil {
		return app.ResumeView{}, fmt.Errorf("retire the previous resume: %w", err)
	}

	_, err = queries.InsertResumeFile(ctx, mediadb.InsertResumeFileParams{
		ID:           uuid.Must(uuid.NewV7()),
		MediaAssetID: assetID,
		Locale:       locale.String(),
		Version:      kernel.ToInt32(int(version)),
	})
	if err != nil {
		return app.ResumeView{}, fmt.Errorf("insert resume: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return app.ResumeView{}, fmt.Errorf("commit resume transaction: %w", err)
	}

	return r.CurrentResume(ctx, locale)
}

func (r *Repository) CurrentResume(ctx context.Context, locale kernel.Locale) (app.ResumeView, error) {
	row, err := r.queries.GetCurrentResume(ctx, locale.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ResumeView{}, kernel.ErrNotFound
		}
		return app.ResumeView{}, fmt.Errorf("select current resume: %w", err)
	}

	asset, err := toAsset(row.MediaAsset)
	if err != nil {
		return app.ResumeView{}, err
	}

	return app.ResumeView{
		ID:        row.ID,
		Locale:    row.Locale,
		Version:   int(row.Version),
		IsCurrent: true,
		Asset:     toAssetView(asset),
		CreatedAt: row.CreatedAt,
	}, nil
}

func (r *Repository) ListResumes(ctx context.Context) ([]app.ResumeView, error) {
	rows, err := r.queries.ListResumeFiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("select resumes: %w", err)
	}

	views := make([]app.ResumeView, 0, len(rows))
	for i := range rows {
		asset, err := toAsset(rows[i].MediaAsset)
		if err != nil {
			return nil, err
		}
		views = append(views, app.ResumeView{
			ID:        rows[i].ID,
			Locale:    rows[i].Locale,
			Version:   int(rows[i].Version),
			IsCurrent: rows[i].IsCurrent,
			Asset:     toAssetView(asset),
			CreatedAt: rows[i].CreatedAt,
		})
	}
	return views, nil
}

func toAsset(row mediadb.MediaAsset) (domain.Asset, error) {
	kind, err := domain.ParseKind(row.Kind)
	if err != nil {
		return domain.Asset{}, fmt.Errorf("media asset %s: %w", row.ID, err)
	}

	return domain.Asset{
		ID:               row.ID,
		Bucket:           row.Bucket,
		StorageKey:       row.StorageKey,
		OriginalFilename: row.OriginalFilename,
		MIMEType:         row.MimeType,
		SizeBytes:        row.SizeBytes,
		Width:            optionalInt(row.Width),
		Height:           optionalInt(row.Height),
		ChecksumSHA256:   row.ChecksumSha256,
		Kind:             kind,
		UploadedBy:       row.UploadedBy,
		Translations:     []domain.Translation{},
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}, nil
}

func toAssetView(asset domain.Asset) app.AssetView {
	return app.AssetView{
		ID:               asset.ID,
		StorageKey:       asset.StorageKey,
		OriginalFilename: asset.OriginalFilename,
		MIMEType:         asset.MIMEType,
		SizeBytes:        asset.SizeBytes,
		Width:            asset.Width,
		Height:           asset.Height,
		Kind:             asset.Kind.String(),
		AltText:          map[string]string{},
		Caption:          map[string]string{},
		CreatedAt:        asset.CreatedAt,
	}
}

func optionalInt32(value *int) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: kernel.ToInt32(*value), Valid: true}
}

func optionalInt(value pgtype.Int4) *int {
	if !value.Valid {
		return nil
	}
	converted := int(value.Int32)
	return &converted
}
