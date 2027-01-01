package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDefaultsInDevelopment(t *testing.T) {
	t.Setenv("APP_ENV", "development")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned an error for a bare development environment: %v", err)
	}

	if cfg.HTTP.Addr != ":8080" {
		t.Errorf("HTTP.Addr = %q, want \":8080\"", cfg.HTTP.Addr)
	}
	if !cfg.Postgres.MigrateOnStart {
		t.Error("Postgres.MigrateOnStart = false, want true outside production")
	}
	if cfg.Security.SessionSecure {
		t.Error("Security.SessionSecure = true, want false outside production")
	}
	if got, want := strings.Join(cfg.App.SupportedLocales, ","), "en,fa"; got != want {
		t.Errorf("App.SupportedLocales = %q, want %q", got, want)
	}
}

func TestProductionRequiresSecrets(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("PUBLIC_BASE_URL", "https://example.com")
	t.Setenv("SESSION_COOKIE_SECURE", "true")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() succeeded in production without CSRF_SECRET or storage credentials")
	}

	for _, want := range []string{"CSRF_SECRET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention missing %s: %v", want, err)
		}
	}
}

func TestProductionRejectsInsecureSettings(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("PUBLIC_BASE_URL", "http://example.com")
	t.Setenv("CSRF_SECRET", "test-secret")
	t.Setenv("S3_ACCESS_KEY_ID", "key")
	t.Setenv("S3_SECRET_ACCESS_KEY", "secret")
	t.Setenv("ANALYTICS_SALT", "salt")
	t.Setenv("SESSION_COOKIE_SECURE", "false")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() accepted an insecure production configuration")
	}
	if !strings.Contains(err.Error(), "SESSION_COOKIE_SECURE") {
		t.Errorf("error does not reject insecure session cookie: %v", err)
	}
	if !strings.Contains(err.Error(), "https") {
		t.Errorf("error does not reject a plaintext PUBLIC_BASE_URL: %v", err)
	}
}

func TestInvalidValuesAreReportedTogether(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_READ_TIMEOUT", "not-a-duration")
	t.Setenv("POSTGRES_MAX_CONNS", "not-a-number")
	t.Setenv("REDIS_ENABLED", "perhaps")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() accepted unparsable values")
	}

	for _, want := range []string{"HTTP_READ_TIMEOUT", "POSTGRES_MAX_CONNS", "REDIS_ENABLED"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}

func TestDefaultLocaleMustBeSupported(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DEFAULT_LOCALE", "de")
	t.Setenv("SUPPORTED_LOCALES", "en,fa")

	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted a default locale outside the supported set")
	}
}

func TestDSNIsBuiltFromPartsWhenDatabaseURLIsAbsent(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("POSTGRES_HOST", "db")
	t.Setenv("POSTGRES_PORT", "6000")
	t.Setenv("POSTGRES_DB", "portfolio")
	t.Setenv("POSTGRES_USER", "app")
	t.Setenv("POSTGRES_PASSWORD", "p@ss word")
	t.Setenv("POSTGRES_SSLMODE", "require")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	want := "postgres://app:p%40ss%20word@db:6000/portfolio?sslmode=require"
	if cfg.Postgres.DSN != want {
		t.Errorf("Postgres.DSN = %q, want %q", cfg.Postgres.DSN, want)
	}
}

func TestDatabaseURLWinsOverParts(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_URL", "postgres://explicit@host:5432/db")
	t.Setenv("POSTGRES_HOST", "ignored")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.Postgres.DSN != "postgres://explicit@host:5432/db" {
		t.Errorf("Postgres.DSN = %q, want the explicit DATABASE_URL", cfg.Postgres.DSN)
	}
}

func TestSessionLifetimesMustBeCoherent(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("SESSION_IDLE_TTL", "48h")
	t.Setenv("SESSION_ABSOLUTE_TTL", "24h")

	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted an absolute session TTL shorter than the idle TTL")
	}
}

func TestDurationsAreParsed(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_SHUTDOWN_TIMEOUT", "45s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.HTTP.ShutdownTimeout != 45*time.Second {
		t.Errorf("HTTP.ShutdownTimeout = %v, want 45s", cfg.HTTP.ShutdownTimeout)
	}
}
