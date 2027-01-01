# ADR-0006: Redis cache-aside, never a source of truth

Status: Accepted — 2027-01-01

## Context

Public pages are read-dominated and their content changes only when the owner publishes something.
The same project list is rendered for every visitor. Meanwhile the specification is explicit that
the public portfolio must remain functional when Redis is unavailable.

Those two facts together rule out any design where Redis holds data that Postgres does not.

## Decision

Cache-aside (lazy loading) with Redis, applied selectively.

- Read path: look in Redis; on miss, read Postgres, write to Redis with an explicit TTL, return.
- Write path: commit to Postgres first, then invalidate the affected keys. Invalidation is driven
  by the in-process `ContentPublished{kind, id, locale}` domain event, which also triggers a
  Next.js `revalidateTag` call so the frontend data cache cannot outlive the backend cache.
- Keys carry a version prefix (`v1:`) so a schema change to cached payloads can be rolled out by
  bumping the prefix rather than flushing the database.

| Key | TTL |
|---|---|
| `v1:public:projects:{locale}:{filterhash}:{page}` | 10m |
| `v1:public:project:{locale}:{slug}` | 30m |
| `v1:public:posts:{locale}:{filterhash}:{page}` | 10m |
| `v1:public:post:{locale}:{slug}` | 30m |
| `v1:public:settings` | 30m |
| `v1:github:repos:{user}` | 60m, plus stale-on-error |
| `v1:session:{tokenhash}` | 5m |
| `v1:rl:{scope}:{subject}` | limiter window |

Every cache call goes through a wrapper that treats any Redis error as a miss: it logs at `warn`
with the key, increments a counter, and falls through to Postgres. No Redis error ever reaches a
handler. `REDIS_ENABLED=false` disables the layer entirely for local work.

Admin responses are never cached and carry `Cache-Control: no-store`.

Rate limiting also uses Redis. When Redis is down, limiters **fail open** for public reads and
**fail closed** for login: an attacker must not gain unlimited password attempts because a cache
is down, but a visitor must not be locked out of a static page for the same reason.

## Alternatives considered

**Write-through or write-behind.** Rejected: both put Redis on the write path, which is exactly
the coupling the availability requirement forbids. Write-behind additionally risks data loss.

**Redis as the read model (materialized views in Redis).** Rejected for the same reason, with the
added cost of a rebuild procedure after any Redis loss.

**In-process `sync.Map` / `ristretto` cache only.** Rejected as the primary mechanism: it cannot
be invalidated across replicas, so publishing would serve stale content from whichever pod did not
handle the write. It remains available as a future second tier in front of Redis if measurements
ever justify it.

**HTTP caching only (`Cache-Control` / CDN).** Complementary, not a substitute: it does not help
the database under a cache-miss storm and offers no targeted invalidation for a single slug.

## Consequences

- A Redis outage degrades latency and increases database load; it does not cause an error page.
- Stale content after publishing is bounded by explicit invalidation, not by TTL expiry.
- The cache wrapper is the only place that talks to Redis for caching, so the failure policy is
  implemented once and testable in isolation.
- Cache keys are documented and greppable; there is no implicit key derivation from struct names.
