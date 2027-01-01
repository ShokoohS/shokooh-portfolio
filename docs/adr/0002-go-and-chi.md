# ADR-0002: Go with chi for the backend

Status: Accepted — 2027-01-01

## Context

The backend must be a single deployable binary, start fast, produce small container images, and be
readable by someone whose primary language is C#. It also has to demonstrate Go competence, since
that is one stated purpose of the project.

Go's standard library covers HTTP serving, JSON, templating, and crypto without a framework. The
open question is routing and middleware, not the language.

## Decision

Go (1.27.x toolchain) with `github.com/go-chi/chi/v5` as the router.

chi is chosen because it:

- implements `http.Handler` end to end, so every standard-library middleware and test helper works
  unchanged and there is no framework-specific request/response type to learn or mock;
- supports sub-routers, which maps exactly onto the module boundaries in ADR-0001 — each module
  exposes a `Routes() chi.Router` and the composition root mounts it;
- has a stable API, no reflection-based magic, and no dependency tree worth auditing.

`net/http` middleware chains are used for logging, request IDs, recovery, CORS, CSRF, rate
limiting, and authentication.

## Alternatives considered

**Standard library `http.ServeMux` alone.** Go 1.22 added method and wildcard patterns, so this is
now viable. Rejected: no middleware composition, no route groups, and no per-subtree middleware,
all of which would have to be hand-rolled to get module mounting.

**Gin / Echo / Fiber.** Rejected: each introduces its own context type, which leaks into handlers
and makes standard-library testing awkward. Fiber additionally abandons `net/http` entirely.
None offer enough over chi to justify the lock-in.

**gRPC as the primary API.** Rejected: the consumers are a browser and public HTTP clients.
REST with OpenAPI is the right contract here; gRPC would need a gateway to serve the same need.

## Consequences

- Handlers are ordinary `http.HandlerFunc`s and testable with `httptest` and no framework harness.
- Routing is explicit and greppable; there is no route auto-discovery.
- chi is a thin dependency that could be removed in favour of `ServeMux` later, should the
  middleware story in the standard library improve.
