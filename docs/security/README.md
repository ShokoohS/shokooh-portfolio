# Security

This document describes what is implemented today. It is updated as each milestone lands, and it
does not describe planned work as though it exists.

## Authentication

Server-side opaque sessions. See [ADR-0005](../adr/0005-session-cookie-auth.md) for why, including
why OpenID Connect is not used for a single-owner panel.

| Property | Value |
|---|---|
| Password hashing | Argon2id, `t=3`, `m=64 MiB`, `p=2`, 16-byte random salt, 32-byte key |
| Hash encoding | PHC string, so parameters travel with the hash |
| Session token | 256 bits from `crypto/rand`, base64url |
| Token at rest | SHA-256 of the token; the raw value is never stored |
| Cookie | `HttpOnly`, `SameSite=Strict`, `Secure` in production, `Path=/` |
| Idle expiry | 24 hours, extended on use |
| Absolute expiry | 7 days, never extended |
| Revocation | Immediate: a database update plus a cache eviction |

Password parameters are stored with each hash, so raising them later does not invalidate existing
passwords. On a successful login with an outdated hash, the password is transparently rehashed with
the current parameters.

**Login responses do not reveal whether an email address exists.** An unknown address and a wrong
password return an identical 401 body. The unknown-address path runs a dummy Argon2id verification
so that the two cases also take comparable time.

## Password policy

At least 12 characters, at most 256, not only whitespace, and drawn from at least two of letters,
digits and symbols. Length is counted in runes, so Persian passwords are measured correctly.

Changing a password revokes every session for that user, including the one that made the change.

## CSRF

Signed double-submit tokens. A random nonce is HMAC-SHA256 signed with `CSRF_SECRET` and issued as
a readable `csrf` cookie; the client echoes it in `X-CSRF-Token`. Unsafe methods require all three
of: the cookie present, the header present and equal to the cookie in constant time, and a valid
signature.

The signature is what makes this more than plain double-submit: an attacker who can write cookies
for the site (for example from a compromised subdomain) still cannot produce a token that verifies.

`Origin` and `Referer` are additionally checked against the allowed origin list when present.

`SameSite=Strict` plus same-origin proxying of `/api/*` (ADR-0008) means CSRF is blocked twice over;
the token is defence in depth rather than the only control.

## Rate limiting

Login is limited per client IP **and** per email address, so neither a single host nor a single
account can be hammered. Counters live in Redis with a fixed window.

When Redis is unavailable the limiter does **not** fail open: it falls back to an in-process
counter. On a single instance that is equivalent protection; with several replicas it becomes
per-replica. That trade-off is deliberate — failing closed would lock the owner out of their own
site during a cache outage.

A successful login clears both counters.

## Client IP

`X-Forwarded-For` is honoured **only** when the connecting peer is inside a `TRUSTED_PROXIES` range,
and the chain is walked from the right to find the first address that is not itself a trusted proxy.
`TRUSTED_PROXIES` is empty by default, which means the header is ignored entirely.

`chi`'s `RealIP` middleware is deliberately not used: it trusts the leftmost `X-Forwarded-For` value
unconditionally, which lets any caller forge an address and defeat per-IP rate limiting.

## Audit log

Sensitive actions are recorded in `audit_logs`: owner seeding, successful logins, failed logins,
rate-limit rejections, logout and password changes.

Entries store a **16-byte HMAC of the client IP**, never the address itself, so logs can be grouped
by origin without retaining a personal identifier. Passwords and session tokens never reach the
audit log.

## Secrets and logging

`slog` runs behind a replacing handler that redacts attributes named `password`, `password_hash`,
`token`, `access_token`, `secret`, `authorization`, `cookie`, `set-cookie`, `csrf`, `dsn` and
`database_url`.

Production refuses to start without `CSRF_SECRET`, object storage credentials, an `https`
`PUBLIC_BASE_URL` and `SESSION_COOKIE_SECURE=true`. Outside production an ephemeral `CSRF_SECRET`
is generated per process and a warning is logged, so there is no committed development secret to
leak into production by accident.

There is no bootstrap credential anywhere in the code or images. The owner account is created by
`cmd/seed-owner`, which reads `OWNER_EMAIL` and `OWNER_PASSWORD`, refuses to run if either is
empty, and refuses to run if any administrator already exists.

## Transport hardening

Every response carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
`Referrer-Policy: strict-origin-when-cross-origin`, `Cross-Origin-Opener-Policy: same-origin`,
`Cross-Origin-Resource-Policy: same-site` and a restrictive `Permissions-Policy`. Authentication
responses add `Cache-Control: no-store`.

Request bodies are capped at 1 MiB, must be `application/json`, reject unknown fields, and reject
trailing content. Inbound `X-Request-Id` values are rejected unless they are short and alphanumeric,
which prevents header injection through the echoed value.

Errors use RFC 9457 `application/problem+json` and carry a trace id. Stack traces are never sent to
clients; a recovered panic is logged server-side and returned as a generic 500.

## Static analysis

`golangci-lint` runs `gosec`, `errorlint`, `bodyclose`, `noctx`, `sqlclosecheck` and others, and
must report zero issues. CI additionally runs CodeQL, Gitleaks, and Trivy against both the
filesystem and the built image.

Two `gosec` G124 findings are excluded by path rather than fixed, and the reasoning belongs here
rather than in a code comment:

- `internal/platform/httpx/csrf.go` — the CSRF cookie is intentionally **not** `HttpOnly`. A
  double-submit token has to be readable by the client that echoes it into a header. It is still
  `SameSite=Strict` and `Secure` in production, and it carries no authority on its own: the session
  cookie is the credential.
- `internal/identity/transport/identityhttp/handlers.go` — the session cookie sets `Secure` from
  configuration rather than a literal, which `gosec` cannot prove. `SESSION_COOKIE_SECURE=true` is
  enforced at startup in production, and an integration test asserts `HttpOnly` and
  `SameSite=Strict` on the real response.

## Rich text: rendered, not sanitised

The blog stores Tiptap JSON and renders the HTML **server-side**. The API never accepts HTML from a
client, so there is no attacker-supplied markup to sanitise in the first place.

This is deliberately stronger than running a sanitiser over submitted HTML. A sanitiser is a
deny-list exercise against an adversary who only has to find one tag or attribute you forgot. A
renderer is an allow-list by construction: a node type the renderer does not implement produces no
output at all.

The renderer guarantees:

| Concern | Behaviour |
|---|---|
| Text | Always HTML-escaped, including inside code blocks |
| Unknown node types | Dropped; their text children are still rendered |
| Link `href` | `http`, `https`, `mailto`, same-document `#`, or a root-relative path. Protocol-relative `//host` is refused |
| Links | Always `rel="noopener noreferrer nofollow"` |
| Image `src` | `http`, `https` or a root-relative path. `data:` and `javascript:` are refused |
| Code block language | Must match `^[a-z0-9+#_-]{1,24}$`, otherwise the class is omitted |
| Heading level | Clamped to `h2`–`h6`, so page structure keeps exactly one `h1` |
| Document size | Rejected over 1 MiB |
| Nesting depth | Rejected beyond 32 levels |

Covered by tests including five dangerous URL schemes, attribute injection through the code-block
language, protocol-relative links, and unknown nodes carrying event-handler attributes.

## Uploads

| Control | Behaviour |
|---|---|
| Type | Determined by **magic bytes**, never by the declared `Content-Type` or the file extension |
| Declared type | If present it must match the sniffed type, otherwise the upload is refused |
| Allow-list | `UPLOAD_ALLOWED_MIME`; anything else is refused even if it sniffs correctly |
| SVG | **Not accepted.** An SVG is a script-capable document; accepting one is accepting stored XSS |
| Size | Bounded twice: `MaxBytesReader` on the request and a limit reader on the file |
| Filename | Never used as a path. Storage keys are `media/<2 hex>/<uuid>-<slug><ext>` |
| Duplicates | Deduplicated by SHA-256 |
| Serving | `Cache-Control: immutable`, `nosniff`, and `Content-Security-Policy: default-src 'none'; sandbox` so a stored file cannot execute in the site origin |

A third `gosec` exclusion joins the two already documented above:

- `internal/media/transport/mediahttp/handlers.go` — `G120` flags `ParseMultipartForm` as unbounded.
  The request body is wrapped in `http.MaxBytesReader` on the line immediately before the call, and
  the file itself is read through a limit reader, so the parse is bounded twice over. `gosec` cannot
  see either.

## Contact form

| Control | Behaviour |
|---|---|
| Rate limit | Per client address, `RATE_LIMIT_CONTACT_PER_HOUR` per hour |
| Honeypot | A `website` field that must stay empty |
| Timing | Submissions completed in under three seconds are treated as automated |
| Link flood | More than five links in the body is treated as automated |
| Response | Automated submissions are stored as `spam` and answer **202**, exactly like a real one |

The last row is the important one. Refusing a suspicious submission tells the author which check
caught them; accepting it silently does not. Spam is never emailed.

Delivery is decoupled from submission: the message is committed first and a worker sends the
notification afterwards with exponential backoff, giving up after five attempts. A mail outage
therefore loses a notification, never a message. The submitter is never told whether delivery
succeeded, because that would leak the operator's mail configuration.

Client addresses are stored as a 16-byte HMAC, never in the clear.

## Analytics and privacy

No cookies, no third-party script, no raw address.

A visitor is identified by `HMAC(HMAC(ANALYTICS_SALT, today), client address + user agent)`,
truncated to 16 bytes. Because the inner salt is the current date, **the same person produces a
different identifier tomorrow**, so visits cannot be linked across days even by someone holding the
database and the salt. The cost is that "returning visitors" is not a metric this system can report,
which is the intended trade-off.

Query strings and fragments are stripped from the recorded path before storage, so a link carrying a
token or a campaign parameter does not leave that value in the analytics table.

Traffic classified as automated is stored but excluded from every total, and `ANALYTICS_RETENTION_DAYS`
rows are deleted by an hourly job after being rolled up into daily aggregates.

## Outbound integrations

The GitHub token is read server-side only and never reaches the browser. The integration is
cached, and on failure serves the last successful response marked `stale`, or an empty list marked
`degraded`. It cannot take the site down.

Settings are an allow-list: an unknown key is rejected rather than stored, values are type-checked,
and only keys on the public list are exposed by the public endpoint.

## What is not implemented yet

- Multi-administrator accounts and role management. The authorisation middleware already resolves
  role to permission set, so adding roles is a data change rather than a rewrite, but today exactly
  one role exists.
- Object storage upload validation (M4).
- Public endpoint rate limiting beyond login (M5).
- Content Security Policy headers on the frontend (M6).
