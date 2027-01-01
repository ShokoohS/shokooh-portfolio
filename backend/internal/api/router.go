package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/transport/identityhttp"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

type RouteMounter interface {
	Routes() http.Handler
}

type ContentModules struct {
	PublicProjects     http.Handler
	PublicCategories   http.Handler
	PublicTechnologies http.Handler
	PublicExperiences  http.Handler
	PublicSkills       http.Handler
	PublicResume       http.Handler
	PublicBlog         http.Handler
	PublicMedia        http.Handler
	PublicContact      http.Handler
	PublicSettings     http.Handler
	PublicSearch       http.Handler
	PublicGitHub       http.Handler
	PublicAnalytics    http.Handler

	AdminProjects        http.Handler
	AdminTechnologies    http.Handler
	AdminCategories      http.Handler
	AdminExperiences     http.Handler
	AdminSkillCategories http.Handler
	AdminSkills          http.Handler
	AdminMedia           http.Handler
	AdminResume          http.Handler
	AdminPosts           http.Handler
	AdminBlogCategories  http.Handler
	AdminBlogTags        http.Handler
	AdminMessages        http.Handler
	AdminSettings        http.Handler
	AdminAnalytics       http.Handler
}

type Dependencies struct {
	Config         *config.Config
	Logger         *slog.Logger
	Health         *httpx.Health
	TrustedProxies *httpx.TrustedProxies
	Identity       RouteMounter
	Guard          *identityhttp.Guard
	CSRF           *httpx.CSRF
	Content        ContentModules
}

func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()

	r.Use(httpx.RequestID)
	r.Use(httpx.ClientIP(deps.TrustedProxies))
	r.Use(httpx.WithLogger(deps.Logger))
	r.Use(httpx.Recoverer)
	r.Use(httpx.AccessLog)
	r.Use(httpx.SecurityHeaders)
	r.Use(chimw.Compress(5))
	r.Use(chimw.Timeout(30 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   deps.Config.Security.AllowedOrigins,
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Accept", "Accept-Language", "Content-Type", "X-CSRF-Token", "X-Request-Id"},
		ExposedHeaders:   []string{"X-Request-Id"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/live", deps.Health.Live)
	r.Get("/ready", deps.Health.Ready)
	r.Get("/health", deps.Health.Ready)

	r.Route("/api/v1", func(v1 chi.Router) {
		v1.NotFound(httpx.NotFound)
		v1.MethodNotAllowed(httpx.MethodNotAllowed)

		mountPublic(v1, deps.Content)

		if deps.Identity != nil {
			v1.Route("/admin", func(admin chi.Router) {
				admin.Mount("/auth", deps.Identity.Routes())
				mountAdmin(admin, deps)
			})
		}
	})

	return r
}

func mountPublic(v1 chi.Router, content ContentModules) {
	mountIfPresent(v1, "/projects", content.PublicProjects)
	mountIfPresent(v1, "/project-categories", content.PublicCategories)
	mountIfPresent(v1, "/technologies", content.PublicTechnologies)
	mountIfPresent(v1, "/experiences", content.PublicExperiences)
	mountIfPresent(v1, "/skills", content.PublicSkills)
	mountIfPresent(v1, "/resume", content.PublicResume)
	mountIfPresent(v1, "/blog", content.PublicBlog)
	mountIfPresent(v1, "/media", content.PublicMedia)
	mountIfPresent(v1, "/contact", content.PublicContact)
	mountIfPresent(v1, "/settings", content.PublicSettings)
	mountIfPresent(v1, "/search", content.PublicSearch)
	mountIfPresent(v1, "/github", content.PublicGitHub)
	mountIfPresent(v1, "/analytics", content.PublicAnalytics)
}

func mountAdmin(admin chi.Router, deps Dependencies) {
	if deps.Guard == nil || deps.CSRF == nil {
		return
	}

	admin.Group(func(protected chi.Router) {
		protected.Use(httpx.NoStore)
		protected.Use(deps.Guard.RequireSession)
		protected.Use(deps.CSRF.Protect)
		protected.Use(identityhttp.RequirePermission(domain.PermissionContentWrite))

		mountIfPresent(protected, "/projects", deps.Content.AdminProjects)
		mountIfPresent(protected, "/technologies", deps.Content.AdminTechnologies)
		mountIfPresent(protected, "/project-categories", deps.Content.AdminCategories)
		mountIfPresent(protected, "/experiences", deps.Content.AdminExperiences)
		mountIfPresent(protected, "/skill-categories", deps.Content.AdminSkillCategories)
		mountIfPresent(protected, "/skills", deps.Content.AdminSkills)
		mountIfPresent(protected, "/media", deps.Content.AdminMedia)
		mountIfPresent(protected, "/resume", deps.Content.AdminResume)
		mountIfPresent(protected, "/blog/posts", deps.Content.AdminPosts)
		mountIfPresent(protected, "/blog/categories", deps.Content.AdminBlogCategories)
		mountIfPresent(protected, "/blog/tags", deps.Content.AdminBlogTags)
		mountIfPresent(protected, "/messages", deps.Content.AdminMessages)
		mountIfPresent(protected, "/settings", deps.Content.AdminSettings)
		mountIfPresent(protected, "/analytics", deps.Content.AdminAnalytics)
	})
}

func mountIfPresent(router chi.Router, pattern string, handler http.Handler) {
	if handler == nil {
		return
	}
	router.Mount(pattern, handler)
}
