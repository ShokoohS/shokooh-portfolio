# ADR-0011: PostgreSQL full-text search, with explicit Persian limits

Status: Accepted — 2027-01-01

## Context

Visitors need to search projects and blog posts in both English and Persian. The corpus is small —
tens of projects, at most a few hundred articles — and grows slowly.

PostgreSQL ships a mature `english` text-search configuration with stemming and stop-words. It
ships **no Persian dictionary and no Persian stemmer**. Persian text also carries encoding hazards
that break naive matching: the Arabic letters `ي` and `ك` are routinely substituted for the Persian
`ی` and `ک`, the zero-width non-joiner (U+200C) appears inconsistently inside compound words,
Arabic-Indic digits (`۱۲۳`) coexist with ASCII digits, and optional diacritics and tatweel appear
in some sources.

## Decision

PostgreSQL full-text search. No separate search service.

**English**: `to_tsvector('english', ...)` stored in a `search_vector` column on each
`*_translations` row, with a GIN index. Stemming and stop-word removal work as intended.

**Persian**: a normalization function in Go runs over the text **before** indexing and over every
query **before** searching, applying the same transformation to both:

1. map Arabic letter forms to Persian (`ي → ی`, `ك → ک`, `ة → ه`);
2. strip diacritics (harakat) and tatweel;
3. normalize the zero-width non-joiner — both removed and space-separated variants are indexed, so
   `کتاب‌ها` matches a query for `کتاب ها`;
4. map Arabic-Indic and Eastern Arabic-Indic digits to ASCII;
5. collapse whitespace and fold case.

The normalized text is indexed with the `simple` configuration (tokenize, lowercase, no dictionary)
plus a `pg_trgm` GIN index on the title for substring and typo-tolerant matching.

Ranking combines `ts_rank_cd` on the vector with a trigram similarity score on the title, weighted
so a title match outranks a body match.

**The limitation is documented rather than hidden.** Persian search does exact, prefix, and
substring matching. It does **not** stem: a search for `برنامه` will not match `برنامه‌نویسی` except
through the trigram index, and Persian plural and verb forms are not reduced to a common root.
This is stated in `docs/architecture/search.md` and is acceptable for a corpus of this size, where
the trigram fallback covers most real queries.

## Alternatives considered

**Elasticsearch or OpenSearch.** Rejected, and explicitly discouraged by the specification absent a
demonstrated need. It would add a JVM service, a cluster to operate, an index-sync problem, and a
second source of truth — for a few hundred documents. Revisit only if the corpus grows by two
orders of magnitude.

**Meilisearch or Typesense.** Lighter than Elasticsearch and both handle Persian better than
PostgreSQL does. Still rejected for now: another service to run, back up, and keep in sync, plus a
second system that can be stale or down. The cost is real; the benefit at this corpus size is not.

**A third-party Persian dictionary extension for PostgreSQL.** Rejected: the available options are
unmaintained, require superuser installation into the database image, and would have to be built
into a custom Postgres image, complicating both Compose and any managed production database.

**`ILIKE '%term%'` only.** Rejected: no ranking, no multi-word handling, and a sequential scan as
the corpus grows.

**Client-side search over a prebuilt index (Pagefind, FlexSearch).** Rejected: the index must ship
to every visitor, it cannot respect per-locale publication status without leaking unpublished
slugs, and it moves a server concern into the bundle.

## Consequences

- Search is one indexed query against the same database, with no extra infrastructure, no sync lag,
  and no second failure domain.
- `search_vector` is maintained by a trigger on insert and update, so it cannot drift from the row.
- The normalization function is shared by the indexer and the query parser. They must stay
  identical; a unit test asserts that property over a corpus of Persian edge cases.
- Migrating to a dedicated engine later is contained: the search module's port stays the same and
  only its adapter changes.
- `pg_trgm` is a required extension, created by a migration.
