# Development

## Prerequisites

| Tool | Version used | Required for |
|---|---|---|
| Docker Desktop | 28.x with Compose v2 | the whole stack |
| Go | 1.27 | working on the backend outside Docker |
| Node.js | 22 | working on the frontend outside Docker |
| `golangci-lint` | v2.16.0 | backend linting |
| `golang-migrate` | v4 | optional; the backend embeds and applies its own migrations |
| `sqlc` | v1.32.0 | regenerating database code from M3 onwards |

Docker alone is enough to run everything.

## Running the stack

```bash
cp .env.example .env
docker compose up --build
```

| Service | URL | Notes |
|---|---|---|
| Frontend | http://localhost:3000 | Next.js, server-rendered |
| API | http://localhost:8080 | Go, `chi` |
| Readiness | http://localhost:8080/ready | `200` healthy or degraded, `503` unavailable |
| Liveness | http://localhost:8080/live | `200` whenever the process is running |
| PostgreSQL | localhost:5432 | credentials from `.env` |
| Redis | localhost:6379 | optional; the API runs without it |
| Mailpit | http://localhost:8025 | captures outbound mail in development |
| Object storage | localhost:8333 | SeaweedFS, S3-compatible; credentials in `infrastructure/compose/seaweedfs-s3.json` |

The browser never calls the API directly. `/api/*` requests to the frontend are proxied to the
backend by a route handler at `frontend/src/app/api/[...path]/route.ts`, which reads
`API_INTERNAL_URL` at request time and forwards cookies in both directions.

> A Next.js `rewrites()` entry cannot be used for this. With `output: "standalone"`, rewrite
> destinations are resolved during `next build` and written into the server bundle, so the
> container would keep calling whatever address was set at build time. The route handler resolves
> the address per request, which is what makes the same image runnable in Compose and Kubernetes.

## Backend

```bash
cd backend

go build ./...
go vet ./...
gofmt -l .                 # prints nothing when clean
golangci-lint run ./...
go test ./...
go test -race ./...        # needs a C toolchain; see the note below
```

Migrations are embedded in the binary. They run automatically on startup unless
`POSTGRES_MIGRATE_ON_START=false`, and can also be driven manually:

```bash
go run ./cmd/migrate up
go run ./cmd/migrate down 1
go run ./cmd/migrate version
```

`cmd/api -health-check` probes the local readiness endpoint and exits with a non-zero status when
the service is not ready. The container health check uses it, because the runtime image is
distroless and has no shell or `curl`.

> **Race detector on Windows.** `go test -race` requires cgo and therefore a C compiler, which is
> not part of a standard Go install on Windows. Running it locally fails with
> `cgo: C compiler "gcc" not found`. CI runs the race detector on Linux, so the gate is enforced
> there rather than skipped.

## Frontend

```bash
cd frontend

npm install
npm run dev
npm run typecheck
npm run lint
npm run format:check
npm run build
```

TypeScript runs in strict mode with `noUncheckedIndexedAccess`, `noUnusedLocals`,
`noUnusedParameters` and `verbatimModuleSyntax` enabled.

`cacheComponents` is on, so any uncached data access must sit inside a `<Suspense>` boundary.
A page that awaits a `fetch` in its own body fails the production build rather than silently
opting the route out of prerendering.

## Creating the owner account

There is no default administrator. Create one explicitly, once:

```bash
docker compose run --rm \
  -e OWNER_EMAIL=you@example.com \
  -e OWNER_PASSWORD='a password of at least twelve characters' \
  --entrypoint /app/seed-owner api
```

The command refuses to run if either variable is empty or if an administrator already exists.
Outside Docker: `go run ./cmd/seed-owner` with the same variables set.

> On Windows in Git Bash, prefix the command with `MSYS_NO_PATHCONV=1`, otherwise the shell rewrites
> `/app/seed-owner` into a Windows path and the container fails to start.

## Integration tests

Repository and HTTP tests run against a real PostgreSQL instance, never a mock.

- Locally, `go test ./...` starts a throwaway `postgres:17-alpine` container through Testcontainers
  and applies the migrations to it. Docker must be running.
- If `TEST_DATABASE_URL` or `DATABASE_URL` is set, that database is used instead and no container is
  started. CI takes this path, reusing its service container.
- Identity tables are truncated before each test, so tests do not leak state into one another.

If no database can be reached, the affected tests skip with a reason rather than failing silently.

## Configuration

Every setting is an environment variable; `.env.example` lists all of them with safe placeholders.
Configuration is parsed and validated once at startup, and every invalid value is reported in a
single error rather than one at a time. In production the process refuses to start without
`CSRF_SECRET`, object storage credentials, an `https` public base URL and a secure session cookie.

`TRUSTED_PROXIES` takes a comma-separated list of CIDR ranges or addresses. It is empty by default,
which means `X-Forwarded-For` is ignored entirely and the client address is the socket peer. Set it
only to the addresses of proxies you actually run, otherwise any caller can forge their own IP and
defeat rate limiting.

## Object storage

The local S3 provider is **SeaweedFS**, not MinIO: MinIO's images cannot be pulled here from Docker
Hub or quay.io, and Bitnami's mirror moved behind a subscription in 2025. See
[ADR-0007](../adr/0007-object-storage.md) for the full reasoning and the alternatives tested.

The application only knows the S3 API, so the provider is four environment variables. The bucket is
created on startup when `S3_AUTO_CREATE_BUCKET=true`.

Media is streamed by the API at `/api/v1/media/{id}` unless `S3_PUBLIC_BASE_URL` points at a bucket
or CDN that is genuinely readable without credentials. The default keeps the bucket private and
works everywhere.

Storage tests are skipped unless `TEST_S3_ENDPOINT` is set:

```bash
TEST_S3_ENDPOINT=http://localhost:8333 go test ./internal/platform/storage/ ./internal/media/
```

## Known gaps

- Contact, search, settings, GitHub integration and analytics are M5.
