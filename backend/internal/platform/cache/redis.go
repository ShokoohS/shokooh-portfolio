package cache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

const scanBatchSize = 256

type redisCache struct {
	client *redis.Client
	prefix string
	log    *slog.Logger
}

func NewRedis(cfg config.Redis, log *slog.Logger) Cache {
	if !cfg.Enabled {
		log.Info("redis disabled by configuration; running without cache")
		return NewNoop()
	}

	client := redis.NewClient(&redis.Options{
		Addr:            cfg.Addr,
		Password:        cfg.Password,
		DB:              cfg.DB,
		DialTimeout:     2 * time.Second,
		ReadTimeout:     time.Second,
		WriteTimeout:    time.Second,
		PoolSize:        10,
		MinIdleConns:    2,
		MaxRetries:      2,
		ConnMaxIdleTime: 5 * time.Minute,
	})

	return &redisCache{client: client, prefix: cfg.KeyPrefix, log: log}
}

func (c *redisCache) key(k string) string {
	if c.prefix == "" {
		return k
	}
	return c.prefix + ":" + k
}

func (c *redisCache) Get(ctx context.Context, key string) ([]byte, bool) {
	value, err := c.client.Get(ctx, c.key(key)).Bytes()
	switch {
	case err == nil:
		return value, true
	case errors.Is(err, redis.Nil):
		return nil, false
	default:
		c.degraded("get", key, err)
		return nil, false
	}
}

func (c *redisCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	if err := c.client.Set(ctx, c.key(key), value, ttl).Err(); err != nil {
		c.degraded("set", key, err)
	}
}

func (c *redisCache) Delete(ctx context.Context, keys ...string) {
	if len(keys) == 0 {
		return
	}
	prefixed := make([]string, len(keys))
	for i, k := range keys {
		prefixed[i] = c.key(k)
	}
	if err := c.client.Del(ctx, prefixed...).Err(); err != nil {
		c.degraded("delete", keys[0], err)
	}
}

func (c *redisCache) Increment(ctx context.Context, key string, ttl time.Duration) (int64, bool) {
	full := c.key(key)

	pipe := c.client.TxPipeline()
	incr := pipe.Incr(ctx, full)
	pipe.ExpireNX(ctx, full, ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		c.degraded("increment", key, err)
		return 0, false
	}
	return incr.Val(), true
}

func (c *redisCache) DeleteByPrefix(ctx context.Context, prefix string) {
	pattern := c.key(prefix) + "*"

	var cursor uint64
	for {
		keys, next, err := c.client.Scan(ctx, cursor, pattern, scanBatchSize).Result()
		if err != nil {
			c.degraded("scan", prefix, err)
			return
		}

		c.unlink(ctx, keys)

		if next == 0 {
			return
		}
		cursor = next
	}
}

func (c *redisCache) unlink(ctx context.Context, keys []string) {
	if len(keys) == 0 {
		return
	}
	if err := c.client.Unlink(ctx, keys...).Err(); err != nil {
		c.degraded("unlink", keys[0], err)
	}
}

func (c *redisCache) Ping(ctx context.Context) error {
	if err := c.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

func (c *redisCache) Enabled() bool { return true }

func (c *redisCache) Close() error { return c.client.Close() }

func (c *redisCache) degraded(op, key string, err error) {
	c.log.Warn("cache unavailable, falling back to origin",
		slog.String("operation", op),
		slog.String("key", key),
		slog.String("error", err.Error()))
}
