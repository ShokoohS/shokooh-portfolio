# Shokooh Portfolio Platform

An engineering portfolio built as a real product: a Go modular-monolith API, a PostgreSQL schema
designed for bilingual content, Redis caching that degrades instead of failing, and a Next.js
frontend serving a public site and a content management system from a single origin.

English and Persian are first-class, including right-to-left layout.

> **Project status: M4 complete — the backend manages bilingual projects, experience, skills, a rich-text blog, media uploads and the resume.**
> The architecture, domain model, database design, and API contract are settled and documented.
> Application code is being built milestone by milestone. The table in
> [Implementation status](#implementation-status) states exactly what exists today. Nothing in this
> README describes a feature as working unless it has been built and verified.

---

## Why this exists

Most developer portfolios list technologies. This one is meant to *be* the evidence: the repository
itself is the work sample, and the site it serves explains the engineering behind each project as a
case study rather than a screenshot.

It is also deliberately honest about experience. Technologies are classified in the data model as
`professional`, `portfolio` (used to build this site), or `learning`, and the public site renders
those groups separately. Go, Next.js, and TypeScript appear as `portfolio`, not as years of
production experience.

---

## Architecture

```
                    +--------------------------------------+
  Browser --------->| Next.js 16 (App Router, TypeScript)  |
                    |  /[locale]/(public)   RSC + SSR      |
                    |  /[locale]/admin      CMS            |
                    |  /api/*  -> rewrite ----------------+|
                    +--------------------------------------+|
                                                            v
                    +----------------------------------------------+
                    | Go API - modular monolith (single binary)    |
                    |  chi router - /api/v1                        |
                    |  +--------+--------+--------+--------+       |
                    |  |identity|project | blog   | media  | ...   |
                    |  +--------+--------+--------+--------+       |
                    |  platform/ config db cache http security ... |
                    +----------------------------------------------+
                         |            |            |          |
                    PostgreSQL     Redis        MinIO/S3     SMTP
                    (source of     (cache +     (binaries)   (notify)
                     truth)        rate limit)
```

The browser never calls the Go API directly. Next.js rewrites `/api/*` to the backend, which keeps
the admin session cookie first-party and `SameSite=Strict`, and removes CORS from production
entirely.

Three decisions shape most of the rest:

- **Modular monolith, not microservices** — one operator, no independent scaling pressure. Module
  boundaries are enforced by `depguard` and an architecture test, not by convention. ([ADR-0001](docs/adr/0001-modular-monolith.md))
- **SQL is the source of truth** — hand-written queries, `sqlc`-generated Go. The inverse of EF
  Core: every query is visible and reviewable before it ships. ([ADR-0003](docs/adr/0003-postgres-sqlc-migrate.md))
- **Redis is never authoritative** — cache-aside with explicit TTLs and event-driven invalidation.
  A Redis outage costs latency, not availability. ([ADR-0006](docs/adr/0006-redis-cache-aside.md))

Full write-up: [docs/architecture/](docs/architecture/) · Decision records: [docs/adr/](docs/adr/)

---

## Technology stack

| Area | Choice |
|---|---|
| Language | Go 1.27 |
| HTTP | chi v5, `net/http` middleware |
| Database | PostgreSQL 17, pgx/v5 |
| Queries | sqlc (generated from hand-written SQL) |
| Migrations | golang-migrate |
| Cache & rate limiting | Redis 7 |
| Object storage | S3-compatible (MinIO locally) |
| API | REST, OpenAPI 3.1 |
| Auth | Opaque server-side sessions, Argon2id, double-submit CSRF |
| Logging | `log/slog` |
| Tracing & metrics | OpenTelemetry (optional locally) |
| Frontend | Next.js 15 App Router, React, TypeScript (strict) |
| Styling | Tailwind CSS with logical properties, shadcn/ui |
| Data fetching | RSC + Next data cache (public), TanStack Query (admin) |
| Forms | React Hook Form + Zod |
| Editor | Tiptap |
| i18n | next-intl, prefixed locales, full RTL |
| Testing | Go testing, Testcontainers, Playwright |
| Containers | Docker, Docker Compose |
| Orchestration | Kubernetes + Kustomize, Kind for local verification |
| CI/CD | GitHub Actions |

---

## Features

### Public site
Home, about, experience timeline, project case studies with filtering and search, engineering blog
with syntax-highlighted code, contact form, resume download, GitHub repository showcase. Dark theme
by default, light theme available. English and Persian with correct RTL.

### Content management
Every piece of public content is editable from the admin panel: projects and their case-study
sections, work experience, skills, blog posts with a rich-text editor and draft/schedule/publish
workflow, media library, contact messages, site settings, and a privacy-conscious analytics
dashboard. Content is localized per entity, so the English version can be published while the
Persian translation is still a draft.

### Engineering
Server-side authorization, per-field validation with machine-readable error codes (RFC 9457),
cache invalidation driven by domain events, graceful shutdown, health/readiness/liveness probes,
structured logging with request correlation, and first-party analytics that stores no raw IP
addresses and no cookies.

---

## Implementation status

| Milestone | Scope | State |
|---|---|---|
| M0 | Architecture, domain model, schema design, API contract, ADRs, repository skeleton | **done** |
| M1 | Backend foundation, config, database, migrations, Redis, logging, probes, Compose, CI | **done** |
| M2 | Identity: Argon2id, sessions, CSRF, rate limiting, audit log | **done** |
| M3 | Projects, experience, skills modules | **done** |
| M4 | Blog and media | **done** |
| M5 | Contact, settings, search, GitHub integration, analytics | not started |
| M6 | Design system and internationalization | not started |
| M7 | Public site | not started |
| M8 | Admin CMS | not started |
| M9 | Docker images, Kubernetes manifests, CI/CD, security scanning | not started |
| M10 | End-to-end tests, contract tests, security review, final documentation | not started |

---

## Local development

Requires Docker and Docker Compose. Nothing else is needed to run the stack.

```bash
cp .env.example .env
docker compose up --build
```

| Service | URL |
|---|---|
| Frontend | http://localhost:3000 |
| API | http://localhost:8080 |
| API health | http://localhost:8080/health |
| MinIO console | http://localhost:9001 |
| Mailpit (captured e-mail) | http://localhost:8025 |

Optional observability (Prometheus, Grafana, Tempo) runs behind a Compose profile and is not
required:

```bash
docker compose --profile observability up
```

Detailed setup, including running the backend outside Docker: [docs/development/](docs/development/)

## Configuration

All configuration is environment-based. [`.env.example`](.env.example) documents every variable
with a safe placeholder. No secret is committed, and there is no default production credential —
the application refuses to start in `APP_ENV=production` with an unset session secret or an
insecure cookie configuration.

## Testing

```bash
# backend unit tests
go test ./... -race

# backend integration tests (spins up PostgreSQL, Redis and MinIO via Testcontainers)
go test ./... -race -tags=integration

# frontend
npm run test
npm run typecheck

# end-to-end
npm run test:e2e
```

Strategy, including what is deliberately not tested: [docs/testing/](docs/testing/)

## Kubernetes

Manifests are real and verified against a local Kind cluster. They are **not** a claim of
production readiness — the production overlay expects managed PostgreSQL, Redis, and object
storage, an ingress controller, and TLS, none of which this repository provisions.

```bash
kind create cluster --name portfolio
kubectl --context kind-portfolio apply -k infrastructure/kubernetes/overlays/local
```

Every `kubectl` command in this repository pins `--context` explicitly. Full runbook:
[docs/deployment/](docs/deployment/)

## Continuous integration

GitHub Actions runs formatting, `go vet`, `golangci-lint`, unit and integration tests with race
detection, TypeScript type checking, ESLint, Prettier, production builds, Docker builds, OpenAPI
validation, and end-to-end tests. Security scanning runs CodeQL, Trivy, and Gitleaks, with
Dependabot configured for dependency updates. Required checks are never skipped to make a build
pass.

---

## Documentation

| | |
|---|---|
| [docs/architecture/](docs/architecture/) | System design, module boundaries, caching, search |
| [docs/adr/](docs/adr/) | Architecture decision records |
| [docs/domain/](docs/domain/) | Bounded contexts, aggregates, invariants |
| [docs/database/](docs/database/) | Schema, indexing rationale, migration practice |
| [docs/api/](docs/api/) | REST conventions, error format, OpenAPI |
| [docs/security/](docs/security/) | Authentication, authorization, threat notes |
| [docs/testing/](docs/testing/) | Test strategy and coverage policy |
| [docs/development/](docs/development/) | Local setup, tooling, workflows |
| [docs/deployment/](docs/deployment/) | Docker, Kubernetes, Kind runbook |
| [docs/operations/](docs/operations/) | Observability, runbooks, data retention |

## Security

Vulnerability reporting and the security model: [SECURITY.md](SECURITY.md)

## Contributing

This is a personal portfolio, so feature contributions are not expected. Bug reports and
corrections are welcome: [CONTRIBUTING.md](CONTRIBUTING.md)

## License

No license has been granted. All rights reserved by the author.

You may read this source and reference its techniques. You may not copy, redistribute, or reuse it
in your own projects without written permission.

---

**Shokooh Saboori** — Senior Backend Developer, Isfahan, Iran
[GitHub](https://github.com/shokoohs)
