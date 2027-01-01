package cache

import (
	"context"
	"errors"
	"time"
)

var ErrDisabled = errors.New("cache is disabled")

type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	Delete(ctx context.Context, keys ...string)
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, bool)
	DeleteByPrefix(ctx context.Context, prefix string)
	Ping(ctx context.Context) error
	Enabled() bool
	Close() error
}

type noop struct{}

func NewNoop() Cache { return noop{} }

func (noop) Get(context.Context, string) ([]byte, bool)         { return nil, false }
func (noop) Set(context.Context, string, []byte, time.Duration) {}
func (noop) Delete(context.Context, ...string)                  {}
func (noop) Increment(context.Context, string, time.Duration) (int64, bool) {
	return 0, false
}
func (noop) DeleteByPrefix(context.Context, string) {}
func (noop) Ping(context.Context) error             { return ErrDisabled }
func (noop) Enabled() bool                          { return false }
func (noop) Close() error                           { return nil }
