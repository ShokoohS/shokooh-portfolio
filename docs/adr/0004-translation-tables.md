# ADR-0004: Translation tables over JSONB for localized content

Status: Accepted — 2027-01-01

## Context

Projects, blog posts, experiences, skills, categories, and tags all carry English and Persian
content. The requirements are stricter than "store two strings":

- a slug must be unique **per locale**, and the English and Persian slugs of the same post differ;
- publication status is **per locale** — the English case study can be live while the Persian
  translation is still a draft;
- full-text search needs a different configuration per locale (`english` dictionary for English,
  `simple` plus normalization for Persian, per ADR-0011);
- a locale may be absent entirely for a given record, and the API must say so rather than return
  an empty string.

## Decision

Every localizable entity is split into a locale-independent parent row and one row per locale in a
dedicated `*_translations` table.

```
projects(id, category_id, is_featured, repository_url, ...)
project_translations(id, project_id, locale, slug, title, summary, status, published_at,
                     search_vector,
                     UNIQUE(project_id, locale),
                     UNIQUE(locale, slug))
```

Locale is a constrained `text` column (`CHECK (locale IN ('en','fa'))`), not a Postgres `ENUM`.

## Alternatives considered

**JSONB column** (`title jsonb = {"en": "...", "fa": "..."}`). Rejected on four counts: a unique
index on a slug per locale requires an expression index per locale and does not generalize; a
per-locale `status` would have to be validated in application code instead of by a constraint;
`tsvector` indexing per locale becomes an expression index per key; and absence of a translation
is indistinguishable from an empty value without extra convention.

**Column suffixes** (`title_en`, `title_fa`). Rejected: adding a third locale is a migration across
every content table, and "is this locale published" has no natural home.

**A single generic `translations(entity_type, entity_id, field, locale, value)` table.** Rejected:
it discards foreign keys and types, turns every read into a pivot, and makes per-locale uniqueness
constraints impossible.

**Postgres `ENUM` for locale.** Rejected: `ALTER TYPE ... ADD VALUE` cannot run inside a
transaction in older versions and complicates migration ordering for no benefit over a `CHECK`.

## Consequences

- Reads join parent to translation filtered by locale. The join is indexed and cheap, and public
  reads are cached anyway (ADR-0006).
- Admin reads fetch *all* locales for one entity so the editor can show both side by side; public
  reads fetch exactly one.
- Adding a locale is a data operation plus one `CHECK` constraint change, not a schema redesign.
- A record with no translation in the requested locale returns `404` on the public API rather than
  silently falling back, so a half-translated site cannot look finished when it is not. Listing
  endpoints simply omit such records for that locale.
- The cost is table count: roughly one extra table per localizable entity. Accepted.
