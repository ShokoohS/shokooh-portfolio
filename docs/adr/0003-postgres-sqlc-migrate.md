# ADR-0003: PostgreSQL with sqlc and golang-migrate

Status: Accepted — 2027-01-01

## Context

The data model is relational and constraint-heavy: localized content with per-locale slug
uniqueness and per-locale publication status, many-to-many technology and tag links, ordered
case-study sections, and full-text search. It needs real foreign keys, partial indexes, check
constraints, and transactions.

The access layer must be type-safe without hiding what SQL actually runs. The owner's reference
point is EF Core, where LINQ generates SQL at runtime and the generated query is often a surprise.

## Decision

- **PostgreSQL 17** as the system of record.
- **pgx/v5** as the driver, used directly (not through `database/sql`) so that Postgres-native
  types, `COPY`, and proper `context` cancellation are available.
- **sqlc** to generate Go from hand-written SQL in `backend/queries/<module>/*.sql`. Generated code
  lands in `backend/internal/<module>/adapters/postgres/db/` and is committed, marked
  `linguist-generated` in `.gitattributes`.
- **golang-migrate** for versioned, sequential, up/down migration files in `backend/migrations/`.

The direction is inverted relative to EF Core: the SQL is the source of truth and the Go types are
generated from it, rather than the types being the source of truth and the SQL being generated.
Every query is visible, reviewable, and `EXPLAIN`-able before it ships.

## Alternatives considered

**GORM or Ent.** Rejected. GORM reintroduces the runtime-generated-SQL problem and struggles with
the composite keys and partial indexes this schema needs. Ent is well engineered but imposes its
own schema DSL and code-generation model, which would obscure the Postgres features the design
depends on.

**Hand-written `pgx` with manual row scanning.** Rejected: correct, but every column change becomes
a silent runtime failure instead of a compile error. sqlc gives exactly that compile-time check with
no runtime cost.

**Atlas or goose for migrations.** Both are reasonable. golang-migrate is chosen for its smaller
surface area and because plain numbered `.up.sql`/`.down.sql` pairs are trivial to review in a PR.
Atlas's declarative diffing is attractive but adds a schema-definition language to learn and a
"what will it actually do" question at apply time.

**MySQL or SQL Server.** Rejected: no native `tsvector`, weaker partial-index and `jsonb` support,
and Postgres is already the stated target.

## Consequences

- Adding a query means writing SQL and running `sqlc generate`; forgetting to regenerate is caught
  by a CI check that fails when generated output differs from committed output.
- Migrations are forward-only in production; `down` files exist for local development and are
  tested but never relied on for rollback of live data.
- A PostgreSQL feature dependency is accepted deliberately (`tsvector`, `pg_trgm`, `citext`,
  partial indexes, `jsonb`). Portability to another engine is explicitly not a goal.
- Schema changes that rename columns require a coordinated migration plus regeneration; this is
  documented in `docs/database/`.
