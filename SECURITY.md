# Security Policy

## Reporting a vulnerability

Report privately through
[GitHub Security Advisories](https://github.com/shokoohs/shokooh-portfolio/security/advisories/new).

Please do not open a public issue for a security problem.

Include what you can: affected endpoint or component, reproduction steps, impact, and any proof of
concept. Expect an acknowledgement within a few days. This is a personal project maintained by one
person, so there is no formal SLA, but valid reports are taken seriously and fixed.

## Scope

In scope: this repository's backend, frontend, database schema, container images, Kubernetes
manifests, and CI workflows.

Out of scope: vulnerabilities in third-party dependencies with no exploitable path in this
codebase (report those upstream), findings that require an already-compromised host or an existing
admin session, denial of service through raw traffic volume, and social engineering.

Please do not test against any deployed instance in a way that degrades it, exfiltrates real data,
or sends real e-mail. Run a local instance instead — `docker compose up` is enough.

## Security model

**Authentication.** Opaque 256-bit session tokens stored as SHA-256 hashes in PostgreSQL. Passwords
hashed with Argon2id (`t=3, m=64 MiB, p=2`, per-user salt). Cookies are `HttpOnly`, `Secure`,
`SameSite=Strict`. Sliding 24-hour idle expiry, 7-day absolute cap. No token is ever written to
`localStorage`. Rationale: [ADR-0005](docs/adr/0005-session-cookie-auth.md).

**Authorization** is enforced on the server for every admin route. The frontend hides controls the
user cannot use; it never decides what they are allowed to do. User IDs, ownership, and permission
claims supplied by a client are never trusted.

**CSRF.** Double-submit token on every unsafe method, on top of `SameSite=Strict` and a same-origin
API.

**Injection.** All database access goes through `sqlc`-generated parameterized queries. Filtering
and sorting parameters are validated against per-endpoint allow-lists; there is no generic query
DSL reachable from user input.

**XSS.** Rich-text content is sanitized **server-side** with a strict allow-list before storage;
HTML supplied by a client is never trusted or rendered as-is. A Content-Security-Policy with
per-request nonces is served, and SVG uploads are sanitized before they reach object storage.

**Uploads.** Extension allow-list, MIME sniffed from actual bytes rather than the client-supplied
`Content-Type`, size ceiling, and image decoding to validate dimensions.

**Rate limiting** applies to login (per IP and per account, with exponential backoff), the contact
form, and public endpoints that are cheap to abuse. The login limiter fails closed when Redis is
unavailable.

**Secrets.** Nothing secret is committed. `.env.example` contains placeholders only. Container
images carry no credentials. Kubernetes secrets are created out-of-band from a documented
procedure; only a value-less template is in the repository. Gitleaks runs in CI.

**Audit logging** records sensitive administrative actions — authentication events, content
publication, deletions, settings changes — with actor, entity, timestamp, and a hashed IP.

**Logging hygiene.** Passwords, session tokens, CSRF tokens, API tokens, and contact-message bodies
are never logged. Production responses return a correlation ID, never a stack trace.

**Privacy.** Analytics stores no cookies and no raw IP addresses. Visitors are counted via an HMAC
of IP and user agent under a salt that rotates daily, which makes identifiers unlinkable across
days. Retention is bounded and configurable. Details: [docs/operations/](docs/operations/).

**Dependencies.** Dependabot for updates; Trivy scans images and dependencies; CodeQL analyzes both
languages. Required security checks are not bypassed to make a build pass.

## Supported versions

The `main` branch is the only supported version.
