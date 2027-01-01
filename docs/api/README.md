# API

The machine-readable contract is [`backend/api/openapi.yaml`](../../backend/api/openapi.yaml)
(OpenAPI 3.1). CI validates it on every pull request. Only implemented endpoints appear in it.

## Conventions

| Concern | Decision |
|---|---|
| Base path | `/api/v1` |
| Single resource | `{"data": {...}}` |
| Collections | `{"data": [...], "meta": {page, per_page, total, total_pages}}` |
| Errors | RFC 9457 `application/problem+json` with a `traceId` |
| Field errors | `errors: [{field, code, message}]`, where `field` uses dotted paths such as `translations.fa.slug` |
| Pagination | `?page=&per_page=` (max 100) |
| Locale | `?locale=en|fa`, falling back to `Accept-Language`, then the configured default |
| Writes | `PUT` replaces the whole aggregate; omitted translations are deleted |

## Error codes

| Status | When |
|---|---|
| 400 | Malformed JSON, unknown fields, wrong content type, body over 1 MiB |
| 401 | No valid session, or wrong credentials |
| 403 | CSRF validation failed, or the role lacks the permission |
| 404 | No such resource, or it is not published in the requested locale |
| 409 | A unique value is already taken |
| 422 | Validation failed; `errors` lists every problem at once |
| 429 | Rate limited; `Retry-After` is set |
| 500 | Unexpected failure; the body carries only a `traceId` |

Validation reports **every** problem in one response rather than failing on the first.

## Slugs

Slugs are per locale and unique per locale, so the same project can be reached at
`/api/v1/projects/portfolio-platform?locale=en` and at a Persian slug under `locale=fa`.

Slugs accept letters, digits and single hyphens. Persian letters and the zero-width non-joiner
(U+200C) are allowed; spaces, punctuation and URL separators are not. Input is normalised before
storage: case is folded, Arabic `ك` and `ي` are unified to Persian `ک` and `ی`, and Persian and
Arabic-Indic digits are folded to ASCII. Two spellings of the same Persian word therefore resolve to
one slug instead of silently creating two pages.

Non-ASCII slugs must be percent-encoded in the request path.

## Publication

`status` lives on the **translation**, not the project, so English can be live while Persian is
still a draft. Publishing a translation requires a title, a summary and an `overview` section in
that locale; drafts may be incomplete. `published_at` is stamped on first publication and never
moves afterwards.

## Technology classification

Every technology carries `usage_context`: `professional`, `portfolio` or `learning`. This is a
domain concept rather than a display flag, and the public site renders the groups separately. It is
what keeps the site from implying professional experience with the tools used to build the site.
