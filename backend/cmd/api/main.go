package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/api"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/logger"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill"
)

var version = "dev"

func main() {
	healthCheck := flag.Bool("health-check", false, "probe the local readiness endpoint and exit")
	flag.Parse()

	if *healthCheck {
		if err := probeReadiness(context.Background()); err != nil {
			fmt.Fprintf(os.Stderr, "not ready: %v\n", err)
			os.Exit(1)
		}
		return
	}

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

	log := logger.New(cfg.Log, cfg.App.Name, cfg.App.Environment)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting api",
		slog.String("version", version),
		slog.String("env", string(cfg.App.Environment)))

	if cfg.Postgres.MigrateOnStart {
		if err := database.MigrateUp(cfg.Postgres.DSN, log); err != nil {
			return err
		}
	}

	pool, err := database.Connect(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()
	log.Info("postgres connected", slog.Int("max_conns", int(cfg.Postgres.MaxConns)))

	redis := cache.NewRedis(cfg.Redis, log)
	defer func() {
		if err := redis.Close(); err != nil {
			log.Warn("closing redis failed", slog.String("error", err.Error()))
		}
	}()

	if redis.Enabled() {
		if err := redis.Ping(ctx); err != nil {
			log.Warn("redis unreachable at startup; serving without cache",
				slog.String("error", err.Error()))
		} else {
			log.Info("redis connected", slog.String("addr", cfg.Redis.Addr))
		}
	}

	health := httpx.NewHealth(version).Require("postgres", pool)
	if redis.Enabled() {
		health.Optional("redis", redis)
	}

	trustedProxies, proxyErrs := httpx.ParseTrustedProxies(cfg.Security.TrustedProxies)
	if len(proxyErrs) > 0 {
		return fmt.Errorf("invalid TRUSTED_PROXIES: %w", errors.Join(proxyErrs...))
	}
	if len(cfg.Security.TrustedProxies) == 0 {
		log.Info("no trusted proxies configured; client ip comes from the socket peer only")
	}

	csrfTokens, err := security.NewCSRFTokens(cfg.Security.CSRFSecret)
	if err != nil {
		return err
	}
	if os.Getenv("CSRF_SECRET") == "" {
		log.Warn("CSRF_SECRET is unset; generated an ephemeral secret for this process only")
	}

	csrfGuard := httpx.NewCSRF(httpx.CSRFConfig{
		Tokens:         csrfTokens,
		CookieName:     cfg.Security.CSRFCookieName,
		Secure:         cfg.Security.SessionSecure,
		AllowedOrigins: cfg.Security.AllowedOrigins,
	})

	identityModule, err := identity.New(identity.Dependencies{
		Pool:    pool,
		Cache:   redis,
		Limiter: security.NewLimiter(redis, log),
		CSRF:    csrfGuard,
		Config:  cfg.Security,
		Logger:  log,
	})
	if err != nil {
		return err
	}

	defaultLocale, err := kernel.ParseLocale(cfg.App.DefaultLocale)
	if err != nil {
		return err
	}

	projectModule := project.New(project.Dependencies{
		Pool:          pool,
		Cache:         redis,
		DefaultLocale: defaultLocale,
		Logger:        log,
	})
	experienceModule := experience.New(experience.Dependencies{
		Pool:          pool,
		Cache:         redis,
		DefaultLocale: defaultLocale,
		Logger:        log,
	})
	skillModule := skill.New(skill.Dependencies{
		Pool:          pool,
		Cache:         redis,
		DefaultLocale: defaultLocale,
		Logger:        log,
	})

	publicCategories, publicTechnologies := projectModule.PublicTaxonomyRoutes()

	router := api.NewRouter(api.Dependencies{
		Config:         cfg,
		Logger:         log,
		Health:         health,
		TrustedProxies: trustedProxies,
		Identity:       identityModule,
		Guard:          identityModule.Guard,
		CSRF:           csrfGuard,
		Content: api.ContentModules{
			PublicProjects:       projectModule.PublicProjectRoutes(),
			PublicCategories:     publicCategories,
			PublicTechnologies:   publicTechnologies,
			PublicExperiences:    experienceModule.PublicRoutes(),
			PublicSkills:         skillModule.PublicRoutes(),
			AdminProjects:        projectModule.AdminProjectRoutes(),
			AdminTechnologies:    projectModule.AdminTechnologyRoutes(),
			AdminCategories:      projectModule.AdminCategoryRoutes(),
			AdminExperiences:     experienceModule.AdminRoutes(),
			AdminSkillCategories: skillModule.AdminCategoryRoutes(),
			AdminSkills:          skillModule.AdminSkillRoutes(),
		},
	})

	return httpx.NewServer(cfg.HTTP, router, log).Run(ctx)
}
