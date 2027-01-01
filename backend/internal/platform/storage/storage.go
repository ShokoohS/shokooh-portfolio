package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrNotFound      = errors.New("storage: object not found")
	ErrTooLarge      = errors.New("storage: object exceeds the configured size limit")
	ErrUnsupported   = errors.New("storage: the content type is not allowed")
	ErrNotConfigured = errors.New("storage: object storage is not configured")
)

type Object struct {
	Key         string
	ContentType string
	Size        int64
	Body        io.ReadCloser
}

type PutRequest struct {
	Key          string
	ContentType  string
	Size         int64
	Body         io.Reader
	CacheControl string
}

type Store interface {
	Put(ctx context.Context, request PutRequest) error
	Get(ctx context.Context, key string) (Object, error)
	Delete(ctx context.Context, key string) error
	Exists(ctx context.Context, key string) (bool, error)
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
	PublicURL(key string) string
	Ping(ctx context.Context) error
}
