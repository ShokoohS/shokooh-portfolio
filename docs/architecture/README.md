# Architecture

| Document | Contents |
|---|---|
| [overview.md](overview.md) | Full system design: repository assessment, architecture, domain model, database design, API design, roadmap, risks |
| [../adr/](../adr/) | Decision records — what was chosen, what was rejected, and why |
| [../domain/](../domain/) | Bounded contexts, aggregates, invariants |
| [../database/](../database/) | Schema and indexing rationale |
| [../api/](../api/) | REST conventions and error contract |

## The short version

One Go binary. Ten modules with enforced boundaries. PostgreSQL as the only source of truth. Redis
as a cache that is allowed to fail. Next.js in front, proxying the API so the session cookie stays
first-party.

Three properties the design protects:

**Availability degrades gracefully.** Redis down means slower pages, not broken ones. The GitHub
integration down means the repository section is absent, not a 500. SMTP down means the contact
message is still persisted and retried. Nothing optional is load-bearing.

**Boundaries are mechanical, not cultural.** `depguard` and an architecture test fail CI when a
module reaches into another module's internals. Go's import-cycle error does the rest. There is no
convention that depends on remembering.

**Honesty is encoded.** Technology usage is a domain concept (`professional` / `portfolio` /
`learning`), publication status is per locale, and a missing translation returns 404 rather than an
empty page. The system cannot quietly present something as more finished than it is.

## Module dependency direction

```
                cmd/api/main.go
                  (composition)
                        |
        +---------------+---------------+
        v               v               v
    identity        project          blog  ...
        |               |               |
        +-------+-------+-------+-------+
                        v
                   platform/
         config  database  cache  logger
         telemetry  http  security  storage
```

`platform/` knows nothing about any domain. Modules depend on `platform/`, never the reverse, and
never on each other's internals. Where one module needs another — blog needs media metadata — the
*consumer* declares a small interface and `main.go` supplies the implementation.

Within a module:

```
transport/http  ->  app  ->  domain
       |             |
       +-> adapters/postgres, adapters/redis
```

`domain` imports nothing. It holds entities, value objects, and the rules that must always hold.
`app` orchestrates use cases and owns transaction boundaries. `adapters` talk to the outside.
`transport` translates HTTP to use-case calls and back.

The exception is deliberate: public read paths skip `domain` entirely and use purpose-built `sqlc`
queries returning flat view structs. They protect no invariants, so routing them through aggregates
would add ceremony and joins for nothing. See [ADR-0001](../adr/0001-modular-monolith.md).
