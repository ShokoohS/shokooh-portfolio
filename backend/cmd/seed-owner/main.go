package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/logger"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	email := os.Getenv("OWNER_EMAIL")
	password := os.Getenv("OWNER_PASSWORD")
	displayName := os.Getenv("OWNER_DISPLAY_NAME")

	if email == "" || password == "" {
		return errors.New("OWNER_EMAIL and OWNER_PASSWORD must both be set; there is no default credential")
	}
	if displayName == "" {
		displayName = "Site Owner"
	}

	log := logger.New(cfg.Log, "seed-owner", cfg.App.Environment)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	csrfTokens, err := security.NewCSRFTokens(cfg.Security.CSRFSecret)
	if err != nil {
		return err
	}

	module, err := identity.New(identity.Dependencies{
		Pool:    pool,
		Cache:   cache.NewNoop(),
		Limiter: security.NewLimiter(cache.NewNoop(), log),
		CSRF: httpx.NewCSRF(httpx.CSRFConfig{
			Tokens:     csrfTokens,
			CookieName: cfg.Security.CSRFCookieName,
			Secure:     cfg.Security.SessionSecure,
		}),
		Config: cfg.Security,
		Logger: log,
	})
	if err != nil {
		return err
	}

	user, err := module.Service.SeedOwner(ctx, app.SeedOwnerCommand{
		Email:       email,
		Password:    password,
		DisplayName: displayName,
	})
	if err != nil {
		if errors.Is(err, domain.ErrUserAlreadyExists) {
			log.Info("an administrator already exists; nothing to seed")
			return nil
		}
		return err
	}

	log.Info("owner account created",
		slog.String("user_id", user.ID.String()),
		slog.String("email", user.Email.String()),
		slog.String("role", user.Role.String()))
	return nil
}
