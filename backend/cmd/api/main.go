package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics"
	analyticsapp "github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/api"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/transport/identityhttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/integration"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/email"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/logger"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/storage"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings"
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

	limiter := security.NewLimiter(redis, log)

	csrfGuard := httpx.NewCSRF(httpx.CSRFConfig{
		Tokens:         csrfTokens,
		CookieName:     cfg.Security.CSRFCookieName,
		Secure:         cfg.Security.SessionSecure,
		AllowedOrigins: cfg.Security.AllowedOrigins,
	})

	identityModule, err := identity.New(identity.Dependencies{
		Pool:    pool,
		Cache:   redis,
		Limiter: limiter,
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

	objectStore, err := storage.NewS3(ctx, cfg.Storage, log)
	if err != nil {
		if !errors.Is(err, storage.ErrNotConfigured) {
			return err
		}
		log.Warn("object storage is not configured; media uploads and the resume are unavailable")
		objectStore = nil
	}

	principalOf := func(r *http.Request) *uuid.UUID {
		principal, found := identityhttp.PrincipalFrom(r.Context())
		if !found {
			return nil
		}
		return &principal.UserID
	}

	var mediaModule *media.Module
	if objectStore != nil {
		mediaModule = media.New(media.Dependencies{
			Pool:          pool,
			Store:         objectStore,
			Config:        cfg.Storage,
			DefaultLocale: defaultLocale,
			PrincipalOf:   principalOf,
			Logger:        log,
		})
		health.Optional("object-storage", pingFunc(mediaModule.Ping))
		log.Info("object storage connected",
			slog.String("endpoint", cfg.Storage.Endpoint),
			slog.String("bucket", cfg.Storage.Bucket))
	}

	contactModule := contact.New(contact.Dependencies{
		Pool:          pool,
		Sender:        email.NewSMTP(cfg.Email),
		Limiter:       limiter,
		PerHour:       cfg.Security.ContactPerHour,
		IPHashSecret:  []byte(cfg.Security.CSRFSecret),
		DefaultLocale: defaultLocale,
		Logger:        log,
	})
	go contactModule.RunDeliveryWorker(ctx)

	settingsModule := settings.New(settings.Dependencies{
		Pool:    pool,
		Cache:   redis,
		ActorOf: principalOf,
		Logger:  log,
	})

	searchModule := search.New(search.Dependencies{
		Pool:          pool,
		Cache:         redis,
		DefaultLocale: defaultLocale,
		Logger:        log,
	})

	integrationModule := integration.New(integration.Dependencies{
		Config: cfg.GitHub,
		Cache:  redis,
		Logger: log,
	})

	analyticsModule := analytics.New(analytics.Dependencies{
		Pool: pool,
		Config: analyticsapp.Config{
			Enabled:       cfg.Analytics.Enabled,
			Salt:          []byte(cfg.Analytics.Salt),
			RetentionDays: cfg.Analytics.RetentionDays,
			PublicHost:    publicHost(cfg.App.PublicBaseURL),
		},
		DefaultLocale: defaultLocale,
		Logger:        log,
	})
	go analyticsModule.RunMaintenance(ctx)

	blogModule := blog.New(blog.Dependencies{
		Pool:          pool,
		Cache:         redis,
		DefaultLocale: defaultLocale,
		ActorOf:       principalOf,
		Logger:        log,
	})
	go blogModule.RunScheduler(ctx)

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
			AdminMedia:           optionalRoutes(mediaModule != nil, func() http.Handler { return mediaModule.AdminRoutes() }),
			AdminResume:          optionalRoutes(mediaModule != nil, func() http.Handler { return mediaModule.AdminResumeRoutes() }),
			PublicResume:         optionalRoutes(mediaModule != nil, func() http.Handler { return mediaModule.PublicResumeRoutes() }),
			PublicBlog:           blogModule.PublicRoutes(),
			PublicMedia:          optionalRoutes(mediaModule != nil, func() http.Handler { return mediaModule.PublicMediaRoutes() }),
			AdminPosts:           blogModule.AdminPostRoutes(),
			AdminBlogCategories:  blogModule.AdminCategoryRoutes(),
			AdminBlogTags:        blogModule.AdminTagRoutes(),
			PublicContact:        contactModule.PublicRoutes(),
			AdminMessages:        contactModule.AdminRoutes(),
			PublicSettings:       settingsModule.PublicRoutes(),
			AdminSettings:        settingsModule.AdminRoutes(),
			PublicSearch:         searchModule.Routes(),
			PublicGitHub:         integrationModule.Routes(),
			PublicAnalytics:      analyticsModule.PublicRoutes(),
			AdminAnalytics:       analyticsModule.AdminRoutes(),
		},
	})

	return httpx.NewServer(cfg.HTTP, router, log).Run(ctx)
}

type pingFunc func(ctx context.Context) error

func (p pingFunc) Ping(ctx context.Context) error { return p(ctx) }

func optionalRoutes(present bool, build func() http.Handler) http.Handler {
	if !present {
		return nil
	}
	return build()
}

func publicHost(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
