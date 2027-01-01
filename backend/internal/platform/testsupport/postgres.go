package testsupport

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
)

const containerStartTimeout = 3 * time.Minute

type sharedDatabase struct {
	pool *pgxpool.Pool
	dsn  string
	stop func()
	err  error
}

var (
	once   sync.Once
	shared sharedDatabase
)

func Postgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	once.Do(func() { shared = startPostgres() })

	if shared.err != nil {
		t.Skipf("postgres is unavailable for integration tests: %v", shared.err)
	}

	truncate(t, shared.pool)
	return shared.pool
}

func startPostgres() sharedDatabase {
	ctx, cancel := context.WithTimeout(context.Background(), containerStartTimeout)
	defer cancel()

	dsn, stop, err := resolveDSN(ctx)
	if err != nil {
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

	return sharedDatabase{pool: pool, dsn: dsn, stop: stop}
}

func resolveDSN(ctx context.Context) (dsn string, stop func(), err error) {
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

func truncate(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	_, err := pool.Exec(t.Context(),
		"TRUNCATE audit_logs, admin_sessions, admin_users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncating identity tables failed: %v", err)
	}
}
