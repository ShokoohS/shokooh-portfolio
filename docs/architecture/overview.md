# Architecture Overview

A personal engineering portfolio platform: a public bilingual (English/Persian) website, a
content management system, and a Go backend. This document describes the system design. Individual
decisions and their trade-offs are recorded as [ADRs](../adr/).

## 1. System Architecture

### 1.1 System shape

```
                    +--------------------------------------+
  Browser --------->| Next.js 16 (App Router, TypeScript)  |
                    |  /[locale]/(public)  SSR + RSC       |
                    |  /[locale]/admin     client-heavy    |
                    |  /api/*  -> rewrite ----------------+|
                    +--------------------------------------+|
                                                            v
                    +----------------------------------------------+
                    | Go API - Modular Monolith (single binary)    |
                    |  chi router - /api/v1                        |
                    |  +--------+--------+--------+--------+       |
                    |  |identity|project | blog   | media  | ...   |
                    |  +--------+--------+--------+--------+       |
                    |  platform/ config db cache http security ... |
                    +----------------------------------------------+
                         |            |            |          |
                    PostgreSQL 17   Redis 7     MinIO/S3    SMTP
                    (source of     (cache +    (binaries)  (notify)
                     truth)        rate limit)
```

**Single origin.** The browser never talks to the Go API directly. Next.js rewrites `/api/*` to the
backend, so the admin session cookie stays first-party, `HttpOnly`, and `SameSite=Strict`. This also
removes the need for permissive CORS in production.

### 1.2 Backend: modular monolith, not layered-everything

Each module is a vertical slice with the same internal shape. Modules never import each other's
internals — only a published port interface.

```
backend/
├── cmd/api/main.go              composition root: wire everything, no logic
├── internal/
│   ├── identity/
│   │   ├── domain/              entities, value objects, domain errors — zero deps
│   │   ├── app/                 use cases, transaction boundaries
│   │   ├── adapters/postgres/   sqlc-generated + repository impl
│   │   ├── adapters/redis/      session cache, rate limiter
│   │   ├── transport/http/      handlers, DTOs, routes
│   │   └── module.go            New(deps) -> *Module; exposes Routes() + ports
│   ├── project/  experience/  skill/  blog/  media/  contact/
│   ├── analytics/  settings/  integration/
│   └── platform/                shared infrastructure, no domain knowledge
│       ├── config/ database/ cache/ logger/ telemetry/
│       ├── http/   (middleware, problem-details, pagination, binding)
│       ├── security/ (argon2id, csrf, ratelimit, sanitise)
│       └── storage/ (S3-compatible)
├── migrations/   queries/   sqlc.yaml   go.mod
```

Rules enforced mechanically, not by convention alone:

- `domain` imports nothing from `app`, `adapters`, `transport`, or any other module.
- Cross-module calls go through interfaces declared **by the consumer** (Go-idiomatic), e.g.
  `blog` declares `type MediaLookup interface { ByID(ctx, id) (Asset, error) }`, `media` satisfies it.
- `golangci-lint` `depguard` plus an architecture test assert these boundaries in CI.

Coming from .NET, the notable difference is that there is no `Domain.csproj` /
`Application.csproj` / `Infrastructure.csproj` reference graph to lean on. Go enforces acyclicity
at **package** level and import cycles are a hard compile error, which provides the same guarantee
with directories instead of project files.

**Deliberately excluded:** a MediatR equivalent, a DI container, CQRS as a framework, repository
interfaces for every table, domain events as infrastructure, event sourcing. Hand-written
constructor injection in `main.go` is enough at this size and keeps the wiring readable.

**CQRS applied selectively** (not as a framework): read paths for public content bypass the domain
layer and use purpose-built sqlc read queries returning flat view structs; write paths go through
the domain. Justification: public reads are join-heavy, cache-fronted, and protect no invariants.

### 1.3 Frontend

Next.js App Router, Server Components by default. Client Components only for: the Tiptap editor,
admin forms, filters and search inputs, theme and locale switchers, charts.

- Public pages: RSC `fetch` against the Go API with Next's data cache and tag-based revalidation.
- Admin: TanStack Query over a typed client generated from the OpenAPI spec (`openapi-typescript`),
  so the contract cannot silently drift.
- Forms: React Hook Form + Zod, with the **same validation rules mirrored server-side** (the server
  is authoritative; the client copy is UX only).
- i18n: `next-intl`, always-prefixed routes (`/en/...`, `/fa/...`). See [ADR-0009](../adr/0009-i18n-and-rtl.md).
- RTL via CSS logical properties (`margin-inline-start`, `padding-block`, `inset-inline`) and `dir`
  on `<html>` — no mirrored stylesheet, no `[dir=rtl]` override sheet.

---

## 2. Domain Model

Bounded contexts and their aggregates. AR = aggregate root.

| Context | Aggregates / entities | Key invariants |
|---|---|---|
| **identity** | `AdminUser` (AR), `Session`, `AuditEntry` | password never stored raw; a session belongs to exactly one active user; revocation is immediate |
| **project** | `Project` (AR) with `ProjectTranslation` and `CaseStudySection`; `Technology`, `ProjectCategory` | a project cannot be published in a locale without title, slug and overview in that locale; slug unique per locale |
| **experience** | `Experience` (AR) with `ExperienceTranslation`, `Highlight` | `ended_on` null means current role; `started_on <= ended_on` |
| **skill** | `SkillCategory` (AR) with `Skill` | proficiency is an enumerated **label**, never a number |
| **blog** | `BlogPost` (AR) with `PostTranslation` and `PostRevision`; `BlogCategory`, `BlogTag` | scheduled posts need a future `scheduled_for`; publishing stamps `published_at` once; stored HTML is always sanitiser output |
| **media** | `MediaAsset` (AR) with localized alt text | a DB row exists only after the object store write succeeds |
| **contact** | `ContactMessage` (AR) | persistence succeeds independently of notification; status transitions are one-way unread to read to archived, plus spam |
| **analytics** | `PageView` (event), `DailyRollup` | visitor identity is a salted daily hash, never reversible |
| **settings** | `SiteSettings` (key/value), `ResumeFile` | exactly one current resume per locale |

**Value objects** worth the type: `Slug`, `Locale`, `Email`, `PublicationStatus`, `ProficiencyLabel`,
`TechnologyUsage`, `DateRange`, `HashedPassword`, `StorageKey`.

**Domain events:** used in exactly two places, both with real payoff —
`ContentPublished{kind, id, locale}` for cache invalidation plus Next revalidation-tag purge, and
`ContactMessageReceived` for email dispatch. Delivered in-process via a typed dispatcher. No broker,
no outbox table: single database, single process, so an outbox would be ceremony without a second
system to stay consistent with. The contact-email retry uses the `notification_status` columns on
the message row, which is the minimal honest version of the same idea.

**Technology usage classification** — a first-class domain concept, not a UI flag, because the spec
requires the site never to misrepresent experience:

```
TechnologyUsage = professional | portfolio | learning
```

`.NET 8`, `MassTransit`, `RabbitMQ`, `EF Core` are `professional`. `Go`, `Chi`, `sqlc`, `Next.js`,
`TypeScript` are `portfolio` (used to build this site). Anything explicitly in progress is
`learning`. The public UI renders these in separate labelled groups and never merges them.

---

## 3. Database Design

PostgreSQL 17. UUIDv7 primary keys (time-ordered, better index locality than v4). All timestamps
`timestamptz` in UTC. `citext` for emails. Localisation via **translation tables**, not JSONB
columns — because we need per-locale slug uniqueness, per-locale publication status, and per-locale
full-text indexes, none of which JSONB gives cleanly.

### 3.1 Tables (initial)

**identity**

```
admin_users(id, email citext UNIQUE, password_hash, display_name, role, is_active,
            created_at, updated_at, last_login_at)
admin_sessions(id, user_id FK, token_hash bytea UNIQUE, ip_hash, user_agent,
               created_at, last_seen_at, expires_at, revoked_at)
audit_logs(id, actor_user_id FK NULL, action, entity_type, entity_id, metadata jsonb,
           ip_hash, created_at)
```

`role` is a constrained text column today (`owner`). Future multi-admin support adds `roles`,
`permissions`, `role_permissions` tables; the authorisation middleware already resolves
role to permission set, so call sites do not change. That is the extensibility the spec asks for,
without building an unused RBAC engine now.

**taxonomy / shared**

```
technologies(id, slug UNIQUE, name, icon_key, usage CHECK IN ('professional','portfolio','learning'),
             display_order, is_visible)
media_assets(id, bucket, storage_key UNIQUE, original_filename, mime_type, size_bytes,
             width, height, checksum_sha256, kind, uploaded_by FK, created_at, deleted_at)
media_asset_translations(media_asset_id FK, locale, alt_text, caption, PK(media_asset_id, locale))
```

**project**

```
project_categories(id, slug UNIQUE, display_order, is_visible)
project_category_translations(category_id FK, locale, name, description, PK(category_id, locale))

projects(id, category_id FK NULL, cover_media_id FK NULL, is_featured, display_order,
         repository_url, live_demo_url, started_on, ended_on, created_at, updated_at)

project_translations(id, project_id FK, locale, slug, title, summary,
                     seo_title, seo_description, status, published_at, search_vector tsvector,
                     UNIQUE(project_id, locale), UNIQUE(locale, slug))

project_case_study_sections(id, translation_id FK, kind, display_order, body,
                            UNIQUE(translation_id, kind))
   kind in: overview | problem | context | architecture | domain_design | decisions |
            challenges | implementation | results

project_technologies(project_id, technology_id, display_order, PK(project_id, technology_id))
project_media(project_id, media_asset_id, role CHECK IN ('gallery','diagram'), display_order)
project_related_projects(project_id, related_project_id, CHECK(project_id <> related_project_id))
project_related_posts(project_id, blog_post_id)
```

Case-study sections live in their own table rather than as nine wide `text` columns: sections are
optional, reorderable, and the set will grow. Publication status sits on the **translation**, so the
English case study can go live while the Persian one is still a draft.

**experience / skill**

```
experiences(id, company_name, company_url, location, logo_media_id FK NULL,
            started_on, ended_on NULL, display_order, is_visible)
experience_translations(experience_id, locale, job_title, company_description, summary,
                        PK(experience_id, locale))
experience_highlights(id, experience_id FK, locale, kind CHECK IN ('responsibility','achievement'),
                      body, display_order)
experience_technologies(experience_id, technology_id, display_order)

skill_categories(id, slug UNIQUE, display_order, is_visible)
skill_category_translations(category_id, locale, name, PK(category_id, locale))
skills(id, category_id FK, technology_id FK NULL, proficiency_label NULL, display_order, is_visible)
skill_translations(skill_id, locale, name, description, PK(skill_id, locale))
```

**blog**

```
blog_categories(id, display_order) + blog_category_translations(.., locale, slug, name, description)
blog_tags(id, slug UNIQUE) + blog_tag_translations(.., locale, name)

blog_posts(id, category_id FK NULL, cover_media_id FK NULL, author_user_id FK,
           is_featured, created_at, updated_at)

blog_post_translations(id, post_id FK, locale, slug, title, excerpt,
                       content_json jsonb,      -- Tiptap document, editing source of truth
                       content_html text,       -- sanitised render output
                       reading_minutes, seo_title, seo_description, og_media_id FK NULL,
                       status CHECK IN ('draft','scheduled','published'),
                       scheduled_for, published_at, search_vector tsvector,
                       UNIQUE(post_id, locale), UNIQUE(locale, slug))

blog_post_revisions(id, translation_id FK, content_json, title, created_by FK, created_at)
blog_post_tags(post_id, tag_id, PK(post_id, tag_id))
```

`content_html` is always produced server-side by a Go sanitiser (bluemonday with a strict allow-list
plus the code-block and highlight attributes). The browser never supplies HTML that is trusted.

**contact / settings / analytics**

```
contact_messages(id, name, email, subject, body, locale, status, ip_hash, user_agent, referer,
                 created_at, read_at, archived_at,
                 notification_status CHECK IN ('pending','sent','failed'),
                 notification_attempts, notification_last_error, notification_next_attempt_at)

site_settings(key text PK, value jsonb, updated_at, updated_by FK)
resume_files(id, media_asset_id FK, locale, version, is_current, created_at,
             UNIQUE(locale, version))

page_views(id bigserial, occurred_at, path, locale, entity_type NULL, entity_id NULL,
           visitor_hash bytea, referrer_host, referrer_category, device_class, is_bot)
analytics_daily(day date, path, locale, views int, unique_visitors int, PK(day, path, locale))
```

### 3.2 Indexing plan (driven by actual queries, not guessed)

| Query | Index |
|---|---|
| public list: published projects by locale, featured first | `(locale, status, is_featured DESC, published_at DESC)` partial `WHERE status='published'` |
| project by slug | covered by `UNIQUE(locale, slug)` |
| blog list by category/tag | `(locale, status, published_at DESC)` partial; `blog_post_tags(tag_id, post_id)` |
| search | GIN on `search_vector`; GIN `pg_trgm` on `title` for Persian substring fallback |
| unread messages badge | partial index `WHERE status='unread'` |
| analytics rollup job | BRIN on `(occurred_at)`, btree on `(path, occurred_at)` |
| session lookup on every admin request | `UNIQUE(token_hash)`, fronted by Redis |

### 3.3 Transactions

Explicitly transactional: publishing a post (status, `published_at`, revision insert, cache
invalidation event), project save (translations, sections, technologies, media as one unit), media
upload (object store write then DB row, with an orphan sweeper for the failure window), session
rotation, and resume replacement (`is_current` flip).

### 3.4 Search — and its honest limits

- English: `to_tsvector('english', ...)`, stemming and stop-words work properly.
- **Persian: PostgreSQL ships no Persian dictionary or stemmer.** Plan: normalise in Go before
  indexing — unify Arabic and Persian letter forms, strip diacritics and tatweel, normalise the
  zero-width non-joiner, map Arabic-Indic digits to ASCII — then index with the `simple`
  configuration and add a `pg_trgm` GIN index for partial matches. Result: reliable exact and
  prefix matching, **no stemming**. This limitation gets documented in
  `docs/architecture/search.md`. No Elasticsearch.

---

## 4. API Design

Base `/api/v1`. REST, OpenAPI 3.1 spec kept in `backend/api/openapi.yaml`, validated in CI and used
to generate the frontend client.

### 4.1 Conventions

- **Responses:** `{"data": ...}`; lists add `{"meta": {"page","per_page","total","total_pages"}}`.
- **Errors:** RFC 9457 `application/problem+json`:

```json
{ "type": "https://.../errors/validation", "title": "Validation failed", "status": 422,
  "detail": "...", "instance": "/api/v1/contact", "traceId": "...",
  "errors": [{ "field": "email", "code": "invalid_format", "message": "..." }] }
```

  Stack traces never cross the boundary; production returns the `traceId` only.
- **Pagination:** offset-based (`?page=&per_page=`, max 100). Justified: datasets are small and page
  numbers are a real UX need in the admin tables. Analytics events use keyset internally.
- **Filtering and sorting:** explicit allow-lists per endpoint
  (`?status=&category=&tech=&sort=-published_at`). No generic query DSL — it is an injection and
  performance footgun.
- **Locale:** `?locale=fa` or `Accept-Language`. Public responses are single-locale; admin responses
  return all locales so the editor can edit both side by side.
- **Idempotency:** `PUT` full replace, `PATCH` for status-only transitions.
- **Validation:** server-side always, with structured per-field codes so the frontend can localise
  messages.

### 4.2 Endpoints

Public — all cacheable, all anonymous:

```
GET  /health  /ready  /live                      (unversioned, infra)
GET  /api/v1/settings/public
GET  /api/v1/projects            ?locale&page&per_page&category&tech&featured&q
GET  /api/v1/projects/{slug}     ?locale
GET  /api/v1/project-categories  ?locale
GET  /api/v1/technologies        ?usage
GET  /api/v1/experiences         ?locale
GET  /api/v1/skills              ?locale
GET  /api/v1/blog/posts          ?locale&page&per_page&category&tag&q
GET  /api/v1/blog/posts/{slug}   ?locale
GET  /api/v1/blog/categories     ?locale
GET  /api/v1/blog/tags           ?locale
GET  /api/v1/search              ?locale&q&type=project|post
GET  /api/v1/github/repositories
GET  /api/v1/resume              ?locale   -> 302 to signed URL, or streamed PDF
POST /api/v1/contact                        (rate limited, honeypot, timing check)
POST /api/v1/analytics/collect              (fire-and-forget, 202, never blocks render)
```

Admin — all under session auth plus CSRF:

```
POST   /api/v1/admin/auth/login      POST /logout      GET /me
POST   /api/v1/admin/auth/password   (change own password)
GET    /api/v1/admin/dashboard
CRUD   /api/v1/admin/projects[/{id}]        + PATCH /{id}/status, PUT /{id}/translations/{locale}
CRUD   /api/v1/admin/project-categories, /technologies
CRUD   /api/v1/admin/experiences, /skills, /skill-categories
CRUD   /api/v1/admin/blog/posts[/{id}]      + PATCH /{id}/status, GET /{id}/revisions
CRUD   /api/v1/admin/blog/categories, /tags
POST   /api/v1/admin/media/upload    GET /media    PATCH /media/{id}    DELETE /media/{id}
GET    /api/v1/admin/messages        PATCH /messages/{id}
GET    /api/v1/admin/analytics       ?from&to&granularity
GET    /api/v1/admin/settings        PUT /settings
POST   /api/v1/admin/resume          GET /resume
GET    /api/v1/admin/audit-logs
POST   /api/v1/admin/preview-token   (signed, short-lived, for unpublished preview)
```

Dropped from the illustrative list: `POST /auth/refresh` — server-side sessions with sliding expiry
make a refresh endpoint redundant. Preview is a signed token rather than a separate API surface.

### 4.3 Authentication

Opaque 256-bit session token, SHA-256 hashed at rest, delivered as
`Set-Cookie: sid=...; HttpOnly; Secure; SameSite=Strict; Path=/`. Sliding 24h idle expiry with a
7-day absolute cap. CSRF via double-submit token (readable cookie plus `X-CSRF-Token` header) on all
unsafe methods. Argon2id (`t=3, m=64MiB, p=2`, per-user salt). Login rate limited per IP **and** per
account with exponential backoff. Postgres is the session source of truth; Redis only caches
lookups, so a Redis outage degrades latency, not authentication.

Rejected: JWT in `localStorage` (XSS-exfiltratable, no revocation), JWT in cookies (revocation still
needs server state, so keep the state).

### 4.4 Caching

Cache-aside, Redis, explicit keys and TTLs, versioned prefix for mass invalidation:

| Key | TTL | Invalidated by |
|---|---|---|
| `v1:public:projects:{locale}:{filterhash}:{page}` | 10m | any project mutation |
| `v1:public:project:{locale}:{slug}` | 30m | that project's mutation |
| `v1:public:posts:{locale}:...` / `post:{locale}:{slug}` | 10m / 30m | that post's mutation |
| `v1:public:settings` | 30m | settings update |
| `v1:github:repos:{user}` | 60m | TTL only; stale-on-error fallback |
| `v1:session:{tokenhash}` | 5m | logout / revoke |
| `v1:rl:{scope}:{subject}` | window | — |

Every cache call is wrapped so a Redis error logs and falls through to Postgres. Admin responses are
never cached and carry `Cache-Control: no-store`. Publishing also fires a Next.js `revalidateTag`
webhook so the frontend data cache cannot serve stale content.

---

## 5. Implementation Roadmap

Each milestone ends with: `gofmt` clean, `go vet` clean, `golangci-lint` clean, tests green, docs
updated, and a working `docker compose up`. Nothing is reported complete without executed output.

| # | Milestone | Contents | Gate |
|---|---|---|---|
| **M0** | Planning | this document, ADRs, repository skeleton, `.env.example` | architecture review |
| **M1** | Foundation | go module, chi, config, pgx pool, migrations, Redis, slog, health/ready/live, graceful shutdown, Next.js skeleton, compose (api/web/postgres/redis/minio), CI workflow | `compose up` healthy; CI green |
| **M2** | Identity | argon2id, sessions, CSRF, rate limit, audit log, auth middleware, seed-owner command | integration tests on Testcontainers |
| **M3** | Content core | project, experience and skill modules: domain, sqlc, services, public and admin APIs, caching, OpenAPI | API tests |
| **M4** | Blog + media | Tiptap JSON to sanitised HTML, revisions, scheduling, S3/MinIO uploads, resume | API and integration tests |
| **M5** | Contact, settings, search, GitHub, analytics | rate limiting, SMTP abstraction with retry, FTS with Persian normalisation, GitHub cache with graceful degradation, privacy-preserving collector and rollups | backend feature-complete |
| **M6** | Design system + i18n | tokens, dark/light, Inter plus a Persian font, next-intl, RTL with logical properties, shared components | a11y and both directions verified |
| **M7** | Public site | home, about, experience, projects and case studies, blog, contact, SEO, sitemap, OG, structured data | Lighthouse and axe |
| **M8** | Admin CMS | login, dashboard, all CRUD modules, editor, media library, messages, settings, analytics | real backend, no mocks |
| **M9** | Infrastructure | Dockerfiles (multi-stage, non-root, distroless), compose profiles, Kustomize base plus local/production overlays, Kind runbook, full CI/CD with CodeQL, Trivy, Gitleaks, Dependabot | Kind deploy verified |
| **M10** | QA + delivery | Playwright journeys, contract tests against OpenAPI, coverage, security pass, docs audit, final engineering report | Definition of Done review |

The project is built incrementally, one milestone at a time. A milestone is only complete when its
quality gate has actually been executed and passed.

---

---

## 6. Known Limitations

These are accepted trade-offs, documented rather than hidden.

- **Persian full-text search has no stemming.** PostgreSQL ships no Persian dictionary. Text is
  normalised in Go (letter-form unification, diacritic and tatweel removal, ZWNJ handling,
  digit folding) into a `search_text` column, from which a `tsvector` is generated with the
  `simple` configuration; a `pg_trgm` index backs partial matches. Exact and prefix matching are
  reliable and Arabic spellings find Persian content; morphological matching is not available.
  Content is indexed on save, and migration 000007 backfills existing rows with an equivalent SQL
  folding. See [ADR-0011](../adr/0011-postgres-fulltext-search.md).
- **Analytics are deliberately coarse.** Visitors are identified by a daily-rotating salted hash,
  so returning visitors cannot be linked across days. This is a privacy choice, not an oversight.
- **Single-node by design.** The application is a modular monolith with one PostgreSQL instance.
  Horizontal scaling beyond a few replicas is not a goal.
- **Redis is optional.** Cache and rate-limit failures degrade to direct database reads and
  fail-open rate limiting; they never take the site down.
- **Kubernetes manifests are verified against a local Kind cluster only.** Running manifests is not
  the same as production readiness, and this project does not claim the latter.
