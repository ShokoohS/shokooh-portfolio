# ADR-0008: Next.js App Router behind a single origin

Status: Accepted — 2027-01-01

## Context

The frontend has two very different halves. The public portfolio is content-heavy, must be indexed
by search engines, must score well on Core Web Vitals, and changes only when the owner publishes.
The admin CMS is interaction-heavy, never indexed, and behind authentication.

A second constraint comes from ADR-0005: the session cookie is `HttpOnly` and `SameSite=Strict`.
That only works cleanly if the browser considers the API to be the same site as the page.

## Decision

One Next.js 15 application using the App Router, serving both halves, deployed as a single
container alongside the Go API.

**Single origin.** The browser never calls the Go API directly. Next.js rewrites `/api/*` to
`API_INTERNAL_URL`. Consequences: the session cookie is first-party, `SameSite=Strict` is usable,
no CORS configuration is needed in production, and the API's address is never exposed to clients.

**Rendering split:**

- Public pages are Server Components fetching from the Go API with Next's data cache and
  tag-based revalidation. Publishing in the CMS calls `revalidateTag`, so the page cache and the
  Redis cache (ADR-0006) are invalidated by the same event.
- Admin pages are Client Components using TanStack Query. Server rendering buys nothing for an
  authenticated dashboard, and optimistic updates and cache invalidation are worth more.

**Typed contract.** `openapi-typescript` generates `frontend/src/types/api.generated.ts` from
`backend/api/openapi.yaml`. The file is committed and a CI check fails when it drifts from the
spec, so a backend change that breaks the frontend fails the build rather than production.

**Validation** uses Zod schemas in React Hook Form. The server validates independently and
authoritatively; the client schema exists for immediate feedback, not for trust.

## Alternatives considered

**Go templates (`html/template`) plus htmx.** Genuinely attractive: one language, one deploy, no
hydration cost, excellent Core Web Vitals. Rejected because the Tiptap editor, the media library,
and the analytics dashboard are real client applications, and because demonstrating modern frontend
engineering is an explicit goal of the project.

**Separate public and admin Next.js applications.** Rejected: two builds, two deploys, and
duplicated design-system code, to isolate two route groups that a single `(public)` / `admin`
split already separates cleanly.

**Vite SPA plus a static public site.** Rejected: an SPA gives up server rendering for the public
site, which is the half where SEO and first-paint matter most.

**Calling the Go API directly from the browser on a separate origin.** Rejected: it forces
`SameSite=None`, a CORS allow-list, and a preflight on every mutation, weakening CSRF protection
to buy nothing.

## Consequences

- Next.js becomes a required runtime component, not just a build tool; it is a second process to
  deploy, probe, and observe.
- The rewrite adds one internal network hop to API calls from the browser. Negligible within a
  cluster or Compose network, and it is not on the path for server-rendered public pages, which
  call the API directly from the Next.js server.
- Server Components are the default; `"use client"` is the exception and is expected to be
  justified in review.
- If the Next.js server is down, the public site is down. Mitigated by its own readiness probe and
  by the fact that cached pages are served from the Next.js cache, not regenerated per request.
