package sessioncache

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
)

const keyPrefix = "session:"

type entry struct {
	UserID      uuid.UUID `json:"user_id"`
	SessionID   uuid.UUID `json:"session_id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
}

type Cache struct {
	store cache.Cache
	log   *slog.Logger
}

func New(store cache.Cache, log *slog.Logger) *Cache {
	return &Cache{store: store, log: log}
}

func key(tokenHash []byte) string {
	return keyPrefix + hex.EncodeToString(tokenHash)
}

func (c *Cache) Principal(ctx context.Context, tokenHash []byte) (domain.Principal, bool) {
	raw, found := c.store.Get(ctx, key(tokenHash))
	if !found {
		return domain.Principal{}, false
	}

	var cached entry
	if err := json.Unmarshal(raw, &cached); err != nil {
		c.log.Warn("discarding unreadable cached session",
			slog.String("error", err.Error()))
		c.store.Delete(ctx, key(tokenHash))
		return domain.Principal{}, false
	}

	role, err := domain.ParseRole(cached.Role)
	if err != nil {
		c.store.Delete(ctx, key(tokenHash))
		return domain.Principal{}, false
	}

	return domain.Principal{
		UserID:      cached.UserID,
		SessionID:   cached.SessionID,
		Email:       cached.Email,
		DisplayName: cached.DisplayName,
		Role:        role,
	}, true
}

func (c *Cache) Remember(ctx context.Context, tokenHash []byte, principal domain.Principal, ttl time.Duration) {
	if ttl <= 0 {
		return
	}

	encoded, err := json.Marshal(entry{
		UserID:      principal.UserID,
		SessionID:   principal.SessionID,
		Email:       principal.Email,
		DisplayName: principal.DisplayName,
		Role:        principal.Role.String(),
	})
	if err != nil {
		c.log.Warn("encoding session for cache failed", slog.String("error", err.Error()))
		return
	}

	c.store.Set(ctx, key(tokenHash), encoded, ttl)
}

func (c *Cache) Forget(ctx context.Context, tokenHashes ...[]byte) {
	if len(tokenHashes) == 0 {
		return
	}

	keys := make([]string, 0, len(tokenHashes))
	for _, hash := range tokenHashes {
		keys = append(keys, key(hash))
	}
	c.store.Delete(ctx, keys...)
}
