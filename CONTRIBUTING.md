# Contributing

This is a personal portfolio platform. It is public so the engineering can be read and reviewed,
not because it is seeking contributors.

**Welcome:** bug reports, correctness fixes, security findings, accessibility problems, Persian or
English copy and typography corrections, and documentation errors.

**Not expected:** new features, redesigns, or technology swaps. Those decisions belong to the
owner, and the reasoning behind the current ones is in [docs/adr/](docs/adr/).

Found a security issue? Do not open an issue — follow [SECURITY.md](SECURITY.md).

## Reporting a bug

Open an issue with: what you did, what happened, what you expected, and the environment (browser
and locale for frontend issues; endpoint, request, and response for API issues). A failing test is
the most useful possible report.

## Making a change

```bash
git checkout -b fix/short-description
```

Before opening a pull request, the same checks CI runs:

```bash
# backend
cd backend
gofmt -l .                      # must print nothing
go vet ./...
golangci-lint run
go test ./... -race

# frontend
cd frontend
npm run lint
npm run typecheck
npm run test
npm run build
```

A pull request should do one thing. Explain *why* in the description; the diff already shows what.

## Code standards

**Go.** Standard conventions, `gofmt`, meaningful package names. Errors are handled explicitly and
wrapped with context — never ignored, never logged and swallowed. `context.Context` is propagated
through every call that crosses an I/O boundary. Interfaces are declared by the consumer, not the
provider, and only where there is more than one real implementation or a genuine test seam. No
global mutable state.

**TypeScript.** Strict mode. `any` needs a comment explaining why. Types are explicit at
application boundaries; external data is validated before it is trusted. Components stay focused
and free of business logic. Server Components are the default — `"use client"` needs a reason.

**Both.** Clear names over clever ones. No magic constants. Configuration stays in environment
variables. No speculative abstraction: build for the case in front of you.

**Comments.** The codebase does not use explanatory comments. If something needs a comment to be
understood, restructure it or extract a well-named helper instead.

## Architecture boundaries

Module boundaries are enforced by `depguard` and an architecture test, so a violation fails CI
rather than review. If you genuinely need to cross one, declare an interface in the consuming
module and wire the implementation in `cmd/api/main.go` — do not import another module's internal
packages.

A change that alters an architectural decision needs an ADR, not just a diff.

## Database changes

Schema changes are migration files in `backend/migrations/`, paired `.up.sql` and `.down.sql`,
never edits to an already-applied migration. Queries live in `backend/queries/` and Go is generated
with `sqlc generate` — commit the generated output; CI fails if it drifts from the SQL.

New indexes need a stated query to justify them.

## Localization

User-facing strings belong in `messages/en.json` and `messages/fa.json`, never inline. Both files
must carry the same keys; CI fails on drift.

Layout uses CSS logical properties (`ms-*`, `me-*`, `ps-*`, `pe-*`, `start-*`, `end-*`). Physical
`left`/`right` utilities are rejected by lint. Test both directions — RTL is not an afterthought
here. Reasoning: [ADR-0009](docs/adr/0009-i18n-and-rtl.md).

## Commits

Conventional Commits:

```
feat(blog): add scheduled publication
fix(media): reject SVG uploads containing script elements
docs(adr): record search engine decision
```

## License

There is no license on this repository. By contributing you agree your contribution may be
included in it under the same terms, and you confirm you have the right to submit it.
