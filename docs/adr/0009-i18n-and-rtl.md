# ADR-0009: next-intl with prefixed locales and logical CSS properties

Status: Accepted — 2027-01-01

## Context

The public site and the admin panel must both work in English (LTR) and Persian (RTL). The
specification is explicit that RTL must not be implemented by reversing a handful of CSS
properties, and that mixed-direction technical content — a Persian paragraph containing
`docker compose up` or a code block — must render correctly.

Content direction is a separate problem from UI direction: an English article rendered while the
UI is in Persian must itself be LTR.

## Decision

**Routing.** `next-intl` with always-prefixed paths: `/en/...` and `/fa/...`. The bare `/`
redirects to the default locale (`en`). No unprefixed canonical route exists.

This costs one redirect on the root URL and buys an unambiguous canonical URL per locale, clean
`hreflang` pairs, no duplicate-content ambiguity for crawlers, and no middleware that has to guess
a locale from `Accept-Language` before it can route.

**Layout direction.** `dir` is set on `<html>` from the active locale. All spacing, alignment, and
positioning use CSS logical properties — `margin-inline-start`, `padding-block`, `inset-inline-end`,
`border-inline-start`, `text-align: start` — never `left`/`right`. Tailwind's logical utilities
(`ms-*`, `me-*`, `ps-*`, `pe-*`, `start-*`, `end-*`) are used throughout; a lint rule rejects the
physical variants.

There is no `[dir="rtl"]` override stylesheet. Direction correctness is a property of the markup,
not a patch applied afterwards.

**Direction islands.** Code blocks, inline code, URLs, email addresses, and version numbers are
rendered inside `dir="ltr"` elements with `unicode-bidi: isolate`, so they stay readable inside
Persian prose regardless of surrounding direction.

**Typography.** Inter for Latin text. A Persian face (Vazirmatn) for Persian text, loaded
`font-display: swap` and subset to the Arabic range so English-only visitors never download it.
Both are self-hosted; no external font CDN.

**Formatting.** Dates and numbers go through `Intl.DateTimeFormat` and `Intl.NumberFormat` with the
active locale. Persian uses the Gregorian calendar with Persian month names by default; Jalali
display is a deliberate future option, not an accident of library defaults.

**Content.** Per ADR-0004, each entity stores locales independently with per-locale publication
status, so translating is not all-or-nothing. UI strings live in `messages/en.json` and
`messages/fa.json`; a CI check fails on key drift between them.

## Alternatives considered

**Domain or subdomain per locale** (`fa.example.com`). Rejected: separate cookie scopes, separate
TLS configuration, and a second origin, for a two-language site.

**Default locale without a prefix** (`/` for English, `/fa/...` for Persian). Rejected: it makes
the English canonical URL asymmetric, complicates the locale switcher, and is a recurring source of
`hreflang` mistakes.

**`react-i18next` or a hand-rolled context.** Rejected: neither integrates with the App Router's
server/client boundary as cleanly, and both push translation loading into client bundles.

**A mirrored RTL stylesheet (`rtlcss` post-processing).** Rejected: it transforms physical
properties at build time, which means two stylesheets to ship and a class of bug where a
deliberately physical value gets flipped. Logical properties solve this at the source.

## Consequences

- Every new component must use logical properties from the start; the lint rule makes this
  mechanical rather than a review burden.
- Both directions are part of the test matrix: Playwright journeys run in `en` and `fa`, and visual
  checks cover RTL layout.
- Adding a third locale means a messages file, a `CHECK` constraint update, a font decision, and
  content — not a layout rewrite.
- Persian search quality is limited by PostgreSQL's lack of a Persian dictionary; that is addressed
  separately in ADR-0011.
