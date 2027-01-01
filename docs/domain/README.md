# Domain model

Three content modules were added in M3: `project`, `experience` and `skill`. Each is a vertical
slice with its own `domain`, `app`, `adapters` and `transport` packages.

## Shared kernel

`internal/kernel` holds the few concepts every module needs, and depends on nothing else:

| Type | Purpose |
|---|---|
| `Locale` | `en` or `fa`, parsed rather than passed as a bare string |
| `Slug` | normalised, Unicode-aware URL segment |
| `PublicationStatus` | `draft`, `published`, `archived` |
| `DateRange` | a start and an optional end, validated in order |
| `ValidationError(s)` | field-level problems that aggregate instead of failing on the first |

This is a deliberate shared kernel, not a utility dumping ground: anything that belongs to one
module stays in that module.

## Aggregates

### Project

`Project` is the aggregate root. It owns its translations; a translation owns its case-study
sections. Nothing outside the aggregate holds a reference to a translation or a section.

Invariants enforced in the domain:

- at least one translation,
- no duplicate locales,
- a **published** translation needs a title, a summary, and an `overview` section,
- no duplicate technologies or related projects,
- a project cannot be related to itself,
- display order within range.

Publishing status sits on the translation, which is what allows one locale to go live before the
other. `published_at` is computed by the kernel: it is stamped the first time a translation becomes
public and preserved on every later save.

### Experience

`Experience` owns its translations and highlights. Highlights are split by `kind` —
`responsibility` or `achievement` — and by locale. A highlight for a locale that has no translation
is a validation error rather than an orphan row.

A role with no end date is current; the domain derives that rather than storing a flag.

### Skill

`SkillCategory` owns its translations; `Skill` belongs to a category and optionally points at a
technology. Proficiency is an enumerated **label**, never a number — the specification rules out
arbitrary numeric ratings, and the type makes that impossible rather than merely discouraged.

## Technology classification

`TechnologyUsage` is `professional`, `portfolio` or `learning`. It is modelled in the domain
because it encodes a promise the site makes: the tools used to build this portfolio are never
presented as years of production experience.

## Read models

Public reads do not go through the aggregates. The repository projects straight into flat view
structs (`ProjectSummary`, `ProjectDetail`, `ExperienceView`, `SkillCategory`) built by purpose-made
SQL. This is CQRS applied where it pays — the read path is join-heavy, cache-fronted and protects no
invariants — and not applied anywhere else.

## Caching

Each module caches its public reads behind a JSON cache adapter, and invalidates by prefix after
any mutation. A cache failure degrades to a database read; it never fails a request.
