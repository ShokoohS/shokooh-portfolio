# ADR-0001: Modular monolith over microservices

Status: Accepted — 2027-01-01

## Context

The platform covers ten content domains (identity, projects, experience, skills, blog, media,
contact, analytics, settings, integrations). It is operated by one person, has no independent
scaling pressure on any single domain, and serves traffic measured in thousands of requests per
day, not thousands per second.

The owner's professional background is microservices on .NET, so the instinct is to split by
domain. That instinct is worth resisting here: microservices buy independent deployability and
independent scaling, and pay for them with network failure modes, distributed transactions,
service discovery, per-service observability, and a deployment pipeline per service. None of those
benefits apply to a single-operator portfolio; all of those costs do.

## Decision

A single Go binary containing explicitly bounded modules under `backend/internal/<module>/`.

Boundaries are enforced mechanically, not by convention:

- A module's `domain` package imports nothing outside itself.
- Modules never import another module's internal packages. Cross-module needs are expressed as
  interfaces declared by the *consumer* and satisfied by the provider, wired in `cmd/api/main.go`.
- `golangci-lint` with `depguard` rules plus an architecture test fail CI when a boundary is
  crossed.

Go's hard error on import cycles does at package level what .NET only enforces between projects,
so folders give the same guarantee a `.csproj` reference graph would.

## Alternatives considered

**Microservices.** Rejected: no independent scaling or deployment requirement exists, and the
operational cost is borne by one person. Explicitly excluded by the specification as well.

**Layered monolith** (`Domain/`, `Application/`, `Infrastructure/` at the top level). Rejected:
it optimizes for technical similarity rather than change locality. Adding a field to a project
would touch four top-level folders; here it touches one module.

**Flat package-per-feature with no internal layering.** Rejected: the write paths have real
invariants worth isolating from transport and persistence concerns.

## Consequences

- One build, one deploy, one set of probes, one trace pipeline.
- Refactoring across modules is a compile-time problem, not a versioned-contract problem.
- If a module ever genuinely needs to be extracted, the enforced boundary makes that a mechanical
  move rather than an archaeology exercise.
- The risk is boundary erosion over time. That risk is mitigated by the lint rules and the
  architecture test, which fail the build rather than producing a warning nobody reads.
- Scaling is vertical plus horizontal replicas of the whole binary. Acceptable: the application is
  stateless apart from Postgres, Redis, and object storage.
