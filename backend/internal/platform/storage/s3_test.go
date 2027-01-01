package storage

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

func newTestStore(t *testing.T) *S3Store {
	t.Helper()

	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT is not set; skipping object storage integration tests")
	}

	store, err := NewS3(t.Context(), config.Storage{
		Endpoint:         endpoint,
		Region:           "us-east-1",
		Bucket:           "portfolio-test",
		AccessKeyID:      envOr("TEST_S3_ACCESS_KEY_ID", "portfolio-local-access-key"),
		SecretAccessKey:  envOr("TEST_S3_SECRET_ACCESS_KEY", "portfolio-local-secret-key"),
		UsePathStyle:     true,
		PublicBaseURL:    endpoint + "/portfolio-test",
		AutoCreateBucket: true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewS3 failed: %v", err)
	}
	return store
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func TestObjectRoundTrip(t *testing.T) {
	store := newTestStore(t)
	key := "test/round-trip.txt"
	payload := []byte("hello from the portfolio platform")

	t.Cleanup(func() { _ = store.Delete(t.Context(), key) })

	err := store.Put(t.Context(), PutRequest{
		Key:         key,
		ContentType: "text/plain",
		Size:        int64(len(payload)),
		Body:        bytes.NewReader(payload),
	})
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	object, err := store.Get(t.Context(), key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	defer func() { _ = object.Body.Close() }()

	got, err := io.ReadAll(object.Body)
	if err != nil {
		t.Fatalf("reading object failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("object body = %q, want %q", got, payload)
	}
	if object.ContentType != "text/plain" {
		t.Errorf("content type = %q, want text/plain", object.ContentType)
	}
}

func TestExistsAndDelete(t *testing.T) {
	store := newTestStore(t)
	key := "test/exists.txt"

	present, err := store.Exists(t.Context(), key)
	if err != nil {
		t.Fatalf("Exists failed: %v", err)
	}
	if present {
		t.Fatal("the object exists before it was written")
	}

	if err := store.Put(t.Context(), PutRequest{
		Key: key, ContentType: "text/plain", Size: 2, Body: strings.NewReader("hi"),
	}); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	present, err = store.Exists(t.Context(), key)
	if err != nil {
		t.Fatalf("Exists failed: %v", err)
	}
	if !present {
		t.Error("the object does not exist after it was written")
	}

	if err := store.Delete(t.Context(), key); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	present, err = store.Exists(t.Context(), key)
	if err != nil {
		t.Fatalf("Exists failed: %v", err)
	}
	if present {
		t.Error("the object still exists after deletion")
	}
}

func TestGetMissingObjectReportsNotFound(t *testing.T) {
	store := newTestStore(t)

	_, err := store.Get(t.Context(), "test/definitely-missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Get error = %v, want ErrNotFound", err)
	}
}

func TestDeletingAMissingObjectIsNotAnError(t *testing.T) {
	store := newTestStore(t)

	if err := store.Delete(t.Context(), "test/definitely-missing"); err != nil {
		t.Errorf("Delete of a missing object failed: %v", err)
	}
}

func TestSignedURLIsProducedAndUsable(t *testing.T) {
	store := newTestStore(t)
	key := "test/signed.txt"

	t.Cleanup(func() { _ = store.Delete(t.Context(), key) })

	if err := store.Put(t.Context(), PutRequest{
		Key: key, ContentType: "text/plain", Size: 6, Body: strings.NewReader("signed"),
	}); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	url, err := store.SignedURL(t.Context(), key, 5*time.Minute)
	if err != nil {
		t.Fatalf("SignedURL failed: %v", err)
	}
	if !strings.Contains(url, key) {
		t.Errorf("signed url %q does not reference the key", url)
	}
	if !strings.Contains(url, "X-Amz-Signature") {
		t.Errorf("signed url %q carries no signature", url)
	}
}

func TestPingReachesTheBucket(t *testing.T) {
	store := newTestStore(t)

	if err := store.Ping(t.Context()); err != nil {
		t.Errorf("Ping failed: %v", err)
	}
}

func TestMissingCredentialsAreRejected(t *testing.T) {
	_, err := NewS3(t.Context(), config.Storage{Endpoint: "http://localhost:1"},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("NewS3 error = %v, want ErrNotConfigured", err)
	}
}
