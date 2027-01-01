package cache

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

type JSON struct {
	store Cache
	log   *slog.Logger
}

func NewJSON(store Cache, log *slog.Logger) *JSON {
	return &JSON{store: store, log: log}
}

func (c *JSON) GetJSON(ctx context.Context, key string, target any) bool {
	raw, found := c.store.Get(ctx, key)
	if !found {
		return false
	}

	if err := json.Unmarshal(raw, target); err != nil {
		c.log.Warn("discarding unreadable cache entry",
			slog.String("key", key),
			slog.String("error", err.Error()))
		c.store.Delete(ctx, key)
		return false
	}
	return true
}

func (c *JSON) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) {
	encoded, err := json.Marshal(value)
	if err != nil {
		c.log.Warn("encoding value for cache failed",
			slog.String("key", key),
			slog.String("error", err.Error()))
		return
	}
	c.store.Set(ctx, key, encoded, ttl)
}

func (c *JSON) InvalidatePrefix(ctx context.Context, prefix string) {
	c.store.DeleteByPrefix(ctx, prefix)
}
