package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/adapters/postgres/settingsdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings/app"
)

type Repository struct {
	queries *settingsdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{queries: settingsdb.New(pool)}
}

func (r *Repository) List(ctx context.Context) ([]app.Setting, error) {
	rows, err := r.queries.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("select settings: %w", err)
	}

	settings := make([]app.Setting, 0, len(rows))
	for i := range rows {
		settings = append(settings, app.Setting{
			Key:       rows[i].Key,
			Value:     json.RawMessage(rows[i].Value),
			UpdatedAt: rows[i].UpdatedAt,
		})
	}
	return settings, nil
}

func (r *Repository) Upsert(ctx context.Context, key string, value []byte, actor *uuid.UUID) error {
	err := r.queries.UpsertSetting(ctx, settingsdb.UpsertSettingParams{
		Key:       key,
		Value:     value,
		UpdatedBy: actor,
	})
	if err != nil {
		return fmt.Errorf("upsert setting: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, key string) error {
	removed, err := r.queries.DeleteSetting(ctx, key)
	if err != nil {
		return fmt.Errorf("delete setting: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}
