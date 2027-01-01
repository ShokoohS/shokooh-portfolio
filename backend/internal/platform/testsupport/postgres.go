package testsupport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
)

const containerStartTimeout = 3 * time.Minute

const (
	identityTables = "audit_logs, admin_sessions, admin_users"
	contentTables  = "project_related_projects, project_technologies, project_case_study_sections, " +
		"project_translations, projects, project_category_translations, project_categories, " +
		"experience_technologies, experience_highlights, experience_translations, experiences, " +
		"skill_translations, skills, skill_category_translations, skill_categories, technologies"
	mediaTables = "project_media, resume_files, media_asset_translations, media_assets"
	blogTables  = "blog_post_tags, blog_post_revisions, blog_post_translations, blog_posts, " +
		"blog_tag_translations, blog_tags, blog_category_translations, blog_categories"
	contactTables   = "contact_messages"
	settingsTables  = "site_settings"
	analyticsTables = "analytics_daily, page_views"
)

type sharedDatabase struct {
	pool *pgxpool.Pool
	err  error
}

var (
	once   sync.Once
	shared sharedDatabase
)

func Postgres(t *testing.T) *pgxpool.Pool {
	return connect(t, identityTables)
}

func Content(t *testing.T) *pgxpool.Pool {
	return connect(t, contentTables)
}

func Media(t *testing.T) *pgxpool.Pool {
	return connect(t, mediaTables)
}

func Blog(t *testing.T) *pgxpool.Pool {
	return connect(t, blogTables)
}

func Contact(t *testing.T) *pgxpool.Pool {
	return connect(t, contactTables)
}

func Settings(t *testing.T) *pgxpool.Pool {
	return connect(t, settingsTables)
}

func Analytics(t *testing.T) *pgxpool.Pool {
	return connect(t, analyticsTables)
}

func SearchContent(t *testing.T) *pgxpool.Pool {
	return connect(t, blogTables+", "+contentTables)
}

func connect(t *testing.T, tables string) *pgxpool.Pool {
	t.Helper()

	once.Do(func() { shared = startPostgres() })

	if shared.err != nil {
		t.Skipf("postgres is unavailable for integration tests: %v", shared.err)
	}

	truncateTables(t, shared.pool, tables)
	return shared.pool
}

func startPostgres() sharedDatabase {
	ctx, cancel := context.WithTimeout(context.Background(), containerStartTimeout)
	defer cancel()

	baseDSN, stop, err := resolveBaseDSN(ctx)
	if err != nil {
		return sharedDatabase{err: err}
	}

	dsn, err := createIsolatedDatabase(ctx, baseDSN)
	if err != nil {
		stop()
		return sharedDatabase{err: err}
	}

	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := database.MigrateUp(dsn, quiet); err != nil {
		stop()
		return sharedDatabase{err: fmt.Errorf("apply migrations: %w", err)}
	}

	pool, err := database.Connect(ctx, config.Postgres{
		DSN:             dsn,
		MaxConns:        8,
		MinConns:        1,
		MaxConnLifetime: time.Hour,
	})
	if err != nil {
		stop()
		return sharedDatabase{err: fmt.Errorf("connect: %w", err)}
	}

	return sharedDatabase{pool: pool}
}

func createIsolatedDatabase(ctx context.Context, baseDSN string) (string, error) {
	name := "portfolio_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	admin, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		return "", fmt.Errorf("connect to the maintenance database: %w", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		return "", fmt.Errorf("create isolated test database: %w", err)
	}

	parsed, err := url.Parse(baseDSN)
	if err != nil {
		return "", fmt.Errorf("parse base dsn: %w", err)
	}
	parsed.Path = "/" + name
	return parsed.String(), nil
}

func resolveBaseDSN(ctx context.Context) (dsn string, stop func(), err error) {
	if configured := os.Getenv("TEST_DATABASE_URL"); configured != "" {
		return configured, func() {}, nil
	}
	if configured := os.Getenv("DATABASE_URL"); configured != "" {
		return configured, func() {}, nil
	}

	container, err := tcpostgres.Run(ctx,
		"postgres:17-alpine",
		tcpostgres.WithDatabase("portfolio_test"),
		tcpostgres.WithUsername("portfolio"),
		tcpostgres.WithPassword("portfolio"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(containerStartTimeout),
		),
	)
	if err != nil {
		return "", func() {}, fmt.Errorf("start postgres container: %w", err)
	}

	dsn, err = container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = container.Terminate(ctx)
		return "", func() {}, fmt.Errorf("resolve container dsn: %w", err)
	}

	return dsn, terminator(container), nil
}

func terminator(container testcontainers.Container) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = container.Terminate(ctx)
	}
}

func truncateTables(t *testing.T, pool *pgxpool.Pool, tables string) {
	t.Helper()

	if _, err := pool.Exec(t.Context(), "TRUNCATE "+tables+" RESTART IDENTITY CASCADE"); err != nil {
		t.Fatalf("truncating tables failed: %v", err)
	}
}
