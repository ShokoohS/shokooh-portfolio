package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	errNotAnInteger = errors.New("must be an integer")
	errNotABool     = errors.New("must be true or false")
	errNotADuration = errors.New("must be a duration such as 30s, 5m or 1h")
)

type Environment string

const (
	Development Environment = "development"
	Staging     Environment = "staging"
	Production  Environment = "production"
)

func (e Environment) IsProduction() bool { return e == Production }

type Config struct {
	App       App
	HTTP      HTTP
	Postgres  Postgres
	Redis     Redis
	Security  Security
	Storage   Storage
	Email     Email
	GitHub    GitHub
	Analytics Analytics
	Telemetry Telemetry
	Log       Log
}

type App struct {
	Environment      Environment
	Name             string
	PublicBaseURL    string
	DefaultLocale    string
	SupportedLocales []string
}

type HTTP struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

type Postgres struct {
	DSN             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MigrateOnStart  bool
}

type Redis struct {
	Enabled   bool
	Addr      string
	Password  string
	DB        int
	KeyPrefix string
}

type Security struct {
	SessionCookieName string
	SessionIdleTTL    time.Duration
	SessionAbsolute   time.Duration
	SessionSecure     bool
	CSRFCookieName    string
	CSRFSecret        string
	Argon2Time        uint32
	Argon2MemoryKiB   uint32
	Argon2Parallelism uint8
	LoginPerMinute    int
	ContactPerHour    int
	AllowedOrigins    []string
	TrustedProxies    []string
}

type Storage struct {
	Endpoint         string
	Region           string
	Bucket           string
	AccessKeyID      string
	SecretAccessKey  string
	UsePathStyle     bool
	PublicBaseURL    string
	UploadMaxBytes   int64
	AllowedMIMETypes []string
	AutoCreateBucket bool
}

type Email struct {
	Host       string
	Port       int
	Username   string
	Password   string
	UseTLS     bool
	From       string
	NotifyTo   string
	MaxRetries int
}

type GitHub struct {
	Username string
	Token    string
	CacheTTL time.Duration
}

type Analytics struct {
	Enabled       bool
	Salt          string
	RetentionDays int
}

type Telemetry struct {
	Enabled      bool
	ServiceName  string
	OTLPEndpoint string
}

type Log struct {
	Level  string
	Format string
}

func Load() (*Config, error) {
	r := &reader{}

	env := Environment(strings.ToLower(r.str("APP_ENV", string(Development))))

	cfg := &Config{
		App: App{
			Environment:      env,
			Name:             r.str("APP_NAME", "shokooh-portfolio"),
			PublicBaseURL:    r.str("PUBLIC_BASE_URL", "http://localhost:3000"),
			DefaultLocale:    r.str("DEFAULT_LOCALE", "en"),
			SupportedLocales: r.list("SUPPORTED_LOCALES", []string{"en", "fa"}),
		},
		HTTP: HTTP{
			Addr:            r.str("HTTP_ADDR", ":8080"),
			ReadTimeout:     r.duration("HTTP_READ_TIMEOUT", 10*time.Second),
			WriteTimeout:    r.duration("HTTP_WRITE_TIMEOUT", 30*time.Second),
			IdleTimeout:     r.duration("HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout: r.duration("HTTP_SHUTDOWN_TIMEOUT", 20*time.Second),
		},
		Postgres: Postgres{
			DSN:             postgresDSN(r),
			MaxConns:        r.int32("POSTGRES_MAX_CONNS", 10),
			MinConns:        r.int32("POSTGRES_MIN_CONNS", 2),
			MaxConnLifetime: r.duration("POSTGRES_MAX_CONN_LIFETIME", time.Hour),
			MigrateOnStart:  r.bool("POSTGRES_MIGRATE_ON_START", !env.IsProduction()),
		},
		Redis: Redis{
			Enabled:   r.bool("REDIS_ENABLED", true),
			Addr:      r.str("REDIS_ADDR", "localhost:6379"),
			Password:  r.str("REDIS_PASSWORD", ""),
			DB:        r.int("REDIS_DB", 0),
			KeyPrefix: r.str("CACHE_KEY_PREFIX", "v1"),
		},
		Security: Security{
			SessionCookieName: r.str("SESSION_COOKIE_NAME", "sid"),
			SessionIdleTTL:    r.duration("SESSION_IDLE_TTL", 24*time.Hour),
			SessionAbsolute:   r.duration("SESSION_ABSOLUTE_TTL", 168*time.Hour),
			SessionSecure:     r.bool("SESSION_COOKIE_SECURE", env.IsProduction()),
			CSRFCookieName:    r.str("CSRF_COOKIE_NAME", "csrf"),
			CSRFSecret:        csrfSecret(r, env),
			Argon2Time:        r.uint32("ARGON2_TIME", 3),
			Argon2MemoryKiB:   r.uint32("ARGON2_MEMORY_KIB", 64*1024),
			Argon2Parallelism: r.uint8("ARGON2_PARALLELISM", 2),
			LoginPerMinute:    r.int("RATE_LIMIT_LOGIN_PER_MIN", 5),
			ContactPerHour:    r.int("RATE_LIMIT_CONTACT_PER_HOUR", 3),
			AllowedOrigins:    r.list("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
			TrustedProxies:    r.list("TRUSTED_PROXIES", nil),
		},
		Storage: Storage{
			Endpoint:         r.str("S3_ENDPOINT", "http://localhost:9000"),
			Region:           r.str("S3_REGION", "us-east-1"),
			Bucket:           r.str("S3_BUCKET", "portfolio-media"),
			AccessKeyID:      r.str("S3_ACCESS_KEY_ID", ""),
			SecretAccessKey:  r.str("S3_SECRET_ACCESS_KEY", ""),
			UsePathStyle:     r.bool("S3_USE_PATH_STYLE", true),
			PublicBaseURL:    r.str("S3_PUBLIC_BASE_URL", ""),
			UploadMaxBytes:   r.int64("UPLOAD_MAX_BYTES", 10<<20),
			AutoCreateBucket: r.bool("S3_AUTO_CREATE_BUCKET", !env.IsProduction()),
			AllowedMIMETypes: r.list("UPLOAD_ALLOWED_MIME", []string{
				"image/png", "image/jpeg", "image/webp", "image/avif", "image/gif", "application/pdf",
			}),
		},
		Email: Email{
			Host:       r.str("SMTP_HOST", "localhost"),
			Port:       r.int("SMTP_PORT", 1025),
			Username:   r.str("SMTP_USERNAME", ""),
			Password:   r.str("SMTP_PASSWORD", ""),
			UseTLS:     r.bool("SMTP_TLS", false),
			From:       r.str("SMTP_FROM", "no-reply@example.com"),
			NotifyTo:   r.str("CONTACT_NOTIFY_TO", ""),
			MaxRetries: r.int("EMAIL_MAX_RETRIES", 5),
		},
		GitHub: GitHub{
			Username: r.str("GITHUB_USERNAME", ""),
			Token:    r.str("GITHUB_TOKEN", ""),
			CacheTTL: r.duration("GITHUB_CACHE_TTL", time.Hour),
		},
		Analytics: Analytics{
			Enabled:       r.bool("ANALYTICS_ENABLED", true),
			Salt:          r.str("ANALYTICS_SALT", ""),
			RetentionDays: r.int("ANALYTICS_RETENTION_DAYS", 180),
		},
		Telemetry: Telemetry{
			Enabled:      r.bool("OTEL_ENABLED", false),
			ServiceName:  r.str("OTEL_SERVICE_NAME", "portfolio-api"),
			OTLPEndpoint: r.str("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		},
		Log: Log{
			Level:  strings.ToLower(r.str("LOG_LEVEL", "info")),
			Format: strings.ToLower(r.str("LOG_FORMAT", "json")),
		},
	}

	r.errs = append(r.errs, cfg.validate()...)

	if len(r.errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

func csrfSecret(r *reader, env Environment) string {
	if secret := r.str("CSRF_SECRET", ""); secret != "" {
		return secret
	}
	if env.IsProduction() {
		return ""
	}

	generated := make([]byte, 32)
	if _, err := rand.Read(generated); err != nil {
		r.errs = append(r.errs, fmt.Errorf("generate development CSRF secret: %w", err))
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(generated)
}

func postgresDSN(r *reader) string {
	if dsn := r.str("DATABASE_URL", ""); dsn != "" {
		return dsn
	}
	host := r.str("POSTGRES_HOST", "localhost")
	port := r.int("POSTGRES_PORT", 5432)
	name := r.str("POSTGRES_DB", "portfolio")
	user := r.str("POSTGRES_USER", "portfolio")
	password := r.str("POSTGRES_PASSWORD", "")
	sslMode := r.str("POSTGRES_SSLMODE", "disable")

	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   fmt.Sprintf("%s:%d", host, port),
		Path:   "/" + name,
	}
	q := u.Query()
	q.Set("sslmode", sslMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Config) validate() []error {
	var errs []error

	switch c.App.Environment {
	case Development, Staging, Production:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV=%q: must be development, staging or production", c.App.Environment))
	}

	if !slices.Contains(c.App.SupportedLocales, c.App.DefaultLocale) {
		errs = append(errs, fmt.Errorf(
			"DEFAULT_LOCALE=%q: must be one of SUPPORTED_LOCALES %v",
			c.App.DefaultLocale, c.App.SupportedLocales))
	}

	if c.Postgres.MinConns > c.Postgres.MaxConns {
		errs = append(errs, fmt.Errorf(
			"POSTGRES_MIN_CONNS=%d: must not exceed POSTGRES_MAX_CONNS=%d",
			c.Postgres.MinConns, c.Postgres.MaxConns))
	}

	if c.Security.SessionAbsolute < c.Security.SessionIdleTTL {
		errs = append(errs, errors.New("SESSION_ABSOLUTE_TTL must not be shorter than SESSION_IDLE_TTL"))
	}

	if !slices.Contains([]string{"debug", "info", "warn", "error"}, c.Log.Level) {
		errs = append(errs, fmt.Errorf("LOG_LEVEL=%q: must be debug, info, warn or error", c.Log.Level))
	}

	if !slices.Contains([]string{"text", "json"}, c.Log.Format) {
		errs = append(errs, fmt.Errorf("LOG_FORMAT=%q: must be text or json", c.Log.Format))
	}

	if !c.App.Environment.IsProduction() {
		return errs
	}

	for _, required := range []struct {
		name  string
		value string
	}{
		{"CSRF_SECRET", c.Security.CSRFSecret},
		{"S3_ACCESS_KEY_ID", c.Storage.AccessKeyID},
		{"S3_SECRET_ACCESS_KEY", c.Storage.SecretAccessKey},
		{"PUBLIC_BASE_URL", c.App.PublicBaseURL},
	} {
		if strings.TrimSpace(required.value) == "" {
			errs = append(errs, fmt.Errorf("%s is required when APP_ENV=production", required.name))
		}
	}

	if c.Analytics.Enabled && strings.TrimSpace(c.Analytics.Salt) == "" {
		errs = append(errs, errors.New("ANALYTICS_SALT is required when ANALYTICS_ENABLED=true in production"))
	}

	if !c.Security.SessionSecure {
		errs = append(errs, errors.New("SESSION_COOKIE_SECURE must be true when APP_ENV=production"))
	}

	if strings.HasPrefix(c.App.PublicBaseURL, "http://") {
		errs = append(errs, errors.New("PUBLIC_BASE_URL must use https when APP_ENV=production"))
	}

	return errs
}
