# ADR-0005: Server-side session cookies instead of JWT

Status: Accepted — 2027-01-01

## Context

The admin panel is a browser application used by a single owner today, with a requirement that
multiple administrators and role-based permissions can be added later without an architectural
rewrite. The specification forbids storing authentication tokens in `localStorage` and requires
immediate logout and session invalidation.

There is exactly one backend service and one database. There is no second service that would need
to validate a credential without calling the issuer.

## Decision

Opaque server-side sessions.

- A 256-bit random token is generated on login, stored in Postgres as a SHA-256 hash
  (`admin_sessions.token_hash`), and returned to the browser as
  `Set-Cookie: sid=<token>; HttpOnly; Secure; SameSite=Strict; Path=/`.
- Passwords are hashed with Argon2id (`t=3, m=64 MiB, p=2`, per-user salt).
- Expiry is a 24-hour sliding idle window with a 7-day absolute cap.
- CSRF uses a double-submit token: a readable `csrf` cookie paired with an `X-CSRF-Token` header,
  verified on every unsafe method.
- Postgres is the source of truth for sessions. Redis caches the lookup with a short TTL, so a
  Redis outage costs latency, not authentication (ADR-0006).
- Authorization middleware resolves *role → permission set* today from a constant map with a single
  `owner` role. Adding `roles`, `permissions`, and `role_permissions` tables later changes that
  resolution only; no call site changes.

## Alternatives considered

**JWT in `localStorage`.** Rejected outright: readable by any successful XSS, and explicitly
forbidden by the specification.

**JWT in an HttpOnly cookie.** Rejected on the merits rather than by rule. The only real advantage
of a JWT is stateless validation by a party that cannot reach the issuer's database — a situation
that does not exist here. Meanwhile immediate revocation still requires server-side state (a
denylist), which is the very thing a JWT was supposed to avoid. So the choice is between "server
state plus token parsing" and "server state". The second is simpler and strictly more capable:
sessions can be listed, named, and revoked individually.

**Access token plus refresh token rotation.** Rejected: refresh rotation exists to bound the
damage of a leaked stateless access token. With revocable sessions there is nothing to bound. This
is why `POST /auth/refresh` was dropped from the endpoint list in the specification.

**A third-party identity provider (Auth0, Clerk, Keycloak).** Rejected for a single-owner panel:
an external dependency, a cost, and an availability risk for a login that needs none of what they
provide. OIDC can be added later as an additional strategy behind the same session issuance.

## Consequences

- Every authenticated request costs one Redis hit, falling back to one indexed Postgres lookup.
  Measured and acceptable at this traffic level.
- Logout, "sign out everywhere", and compromised-session revocation are all single `UPDATE`s.
- Because the cookie is `SameSite=Strict` and the frontend proxies `/api/*` on the same origin
  (ADR-0008), cross-site request forgery is blocked twice over.
- `SESSION_COOKIE_SECURE` must be `true` in production; the application refuses to start in
  `APP_ENV=production` if it is not.
- There is no bootstrap credential in code or images. The owner account is created by an explicit
  seed command that reads `OWNER_EMAIL` / `OWNER_PASSWORD` and refuses to run with an empty
  password.
