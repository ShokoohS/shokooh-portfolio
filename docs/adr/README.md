# Architecture Decision Records

Each ADR captures one decision that is expensive to reverse. Trivial implementation choices do not
get an ADR.

Format: Context → Decision → Alternatives considered → Consequences → Status.

Statuses: `Proposed`, `Accepted`, `Superseded by ADR-XXXX`, `Deprecated`.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-modular-monolith.md) | Modular monolith over microservices | Accepted |
| [0002](0002-go-and-chi.md) | Go with chi for the backend | Accepted |
| [0003](0003-postgres-sqlc-migrate.md) | PostgreSQL with sqlc and golang-migrate | Accepted |
| [0004](0004-translation-tables.md) | Translation tables over JSONB for localized content | Accepted |
| [0005](0005-session-cookie-auth.md) | Server-side session cookies instead of JWT | Accepted |
| [0006](0006-redis-cache-aside.md) | Redis cache-aside, never a source of truth | Accepted |
| [0007](0007-object-storage.md) | S3-compatible object storage with MinIO locally | Accepted |
| [0008](0008-frontend-nextjs.md) | Next.js App Router behind a single origin | Accepted |
| [0009](0009-i18n-and-rtl.md) | next-intl with prefixed locales and logical CSS properties | Accepted |
| [0010](0010-kubernetes-kustomize.md) | Kubernetes with Kustomize, Kind for local verification | Accepted |
| [0011](0011-postgres-fulltext-search.md) | PostgreSQL full-text search, with explicit Persian limits | Accepted |
