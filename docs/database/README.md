# Database

PostgreSQL 17. Migrations are embedded in the binary and applied with `golang-migrate`; generated
query code comes from `sqlc`, and CI fails if the generated code drifts from the `.sql` files.

## Migrations

| # | Name | Contents |
|---|---|---|
| 000001 | foundation | `citext`, `pg_trgm`, the `locale_code` and `slug` domains, the `set_updated_at` trigger function |
| 000002 | identity | `admin_users`, `admin_sessions`, `audit_logs` |
| 000003 | content | technologies, project categories, projects and their translations and case-study sections, experiences, skills |
| 000004 | unicode slugs | relaxes the `slug` domain so Persian slugs are valid |

Every migration has a tested `down`. CI applies them, rolls one back and reapplies it.

## Localisation

Translatable content lives in separate `*_translations` tables rather than JSONB columns. This is
what makes three things possible at once:

- a slug that is unique **per locale** (`UNIQUE (locale, slug)`),
- a publication status per locale, so English can be live while Persian is a draft,
- per-locale full-text indexes later, without rewriting the schema.

## Domains

`locale_code` constrains text to `en` or `fa`. `slug` enforces length and rejects whitespace,
control characters and URL separators, while allowing non-ASCII letters.

The precise slug grammar is enforced in Go rather than in SQL, because PostgreSQL's character
classes depend on the database's `lc_ctype` and would not treat Persian letters as alphanumeric in a
`C` locale. The database constraint is a safety net; the domain layer is the rule.

## Key constraints worth knowing

| Constraint | Why |
|---|---|
| `project_translations_published_has_timestamp` | a published translation cannot exist without `published_at` |
| `UNIQUE (project_id, locale)` | one translation per locale |
| `UNIQUE (locale, slug)` | two projects cannot share a slug within a locale |
| `project_related_projects_not_self` | a project cannot be related to itself |
| `projects_date_order`, `experiences_date_order` | an end date cannot precede its start |
| `admin_sessions_expiry_order` | the idle expiry can never exceed the absolute expiry |

## Indexes

Indexes follow the queries that exist, not speculation:

- `project_translations_public_idx` is **partial** on `status = 'published'`, which is the only
  status the public listing reads.
- `projects_featured_idx` is partial on `is_featured`.
- `experiences_timeline_idx` and `skills_by_category_idx` are partial on visibility.
- `project_technologies_by_technology_idx` supports filtering projects by technology.
- `audit_logs_recent_idx` supports the administrative log view.

## Transactions

Saving a project is one transaction: the project row, its translations, each translation's
case-study sections, its technology links and its related-project links. A failure anywhere rolls
the whole thing back, so a project can never be left with half its translations replaced.

The same applies to saving an experience, a skill, a skill category and a project category.

## N+1 avoidance

List endpoints load their rows, then batch-load technologies for every row in a single query keyed
by `= ANY($1::uuid[])`. The same pattern loads translations, sections and highlights. No query runs
inside a loop over results.
