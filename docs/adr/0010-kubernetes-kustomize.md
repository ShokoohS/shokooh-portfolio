# ADR-0010: Kubernetes with Kustomize, Kind for local verification

Status: Accepted — 2027-01-01

## Context

Kubernetes manifests are a required deliverable, and they must be real and verifiable rather than
decorative YAML. At the same time the specification requires that everyday development works
without Kubernetes at all.

A practical constraint applies on this workstation: `kubectl`'s current context is an employer
cluster. Any unqualified `kubectl apply` would target production infrastructure belonging to
someone else.

## Decision

**Kustomize**, with `infrastructure/kubernetes/base/` plus `overlays/local/` and
`overlays/production/`. No Helm.

Base holds the Deployments, Services, ConfigMaps, probes, and resource requests and limits that do
not vary. Overlays patch replica counts, image tags, ingress host, and environment-specific
configuration. `kubectl` has Kustomize built in (`kubectl apply -k`), so there is no extra runtime
dependency.

**Kind** for local verification, in a cluster named `portfolio`. Every documented and scripted
`kubectl` invocation in this repository pins the context explicitly:

```
kubectl --context kind-portfolio apply -k infrastructure/kubernetes/overlays/local
```

No command in this repository, in any script, workflow, or document, runs `kubectl` without an
explicit `--context`. This is a safety rule, not a style preference: an unqualified command on this
machine would hit an unrelated production cluster.

**Stateful dependencies.** PostgreSQL, Redis, and MinIO run in-cluster in the `local` overlay only,
as single-replica StatefulSets with modest volumes, because their purpose there is verification.
The `production` overlay deliberately does **not** deploy them; it expects connection strings to
managed services, supplied as Secrets. Running a production database on a single-node cluster
without a backup and restore story would be a worse default than requiring a deliberate choice.

**Secrets** are never committed. The repository contains a documented `kubectl create secret`
procedure and a `secret.template.yaml` with placeholder keys and no values. The production overlay
refuses to render without them.

**Graceful shutdown** is wired end to end: `terminationGracePeriodSeconds` exceeds the
application's `HTTP_SHUTDOWN_TIMEOUT`, a `preStop` sleep covers endpoint propagation delay, and the
readiness probe fails before the liveness probe does, so traffic drains before the process exits.

## Alternatives considered

**Helm.** Rejected: templated YAML with Go template syntax is harder to read and review than a
patch, and the chart-versioning and release-state machinery buys nothing for one application with
two environments. Kustomize's output is plain YAML that can be diffed before applying.

**Plain manifests duplicated per environment.** Rejected: the two copies drift, and the drift is
invisible in review.

**Minikube or k3d instead of Kind.** Both workable. Kind is chosen because it is a single Go
binary, installs with `go install`, runs Kubernetes in Docker which is already required, and is
what the Kubernetes project itself uses for conformance testing.

**Deploying only with Docker Compose.** Rejected: Kubernetes support is an explicit requirement,
and Compose alone cannot demonstrate probes, rolling updates, or resource governance.

## Consequences

- `kubectl apply -k overlays/local` against Kind is part of the verification checklist, so the
  manifests are known to work rather than assumed to.
- The production overlay is honest about being a template: it is documented as requiring a cluster,
  an ingress controller, TLS, and external stateful services that this project does not provision.
  Existence of manifests is not claimed as production readiness.
- Local development remains `docker compose up`. Kubernetes is never required to run or test the
  application.
- The explicit-context rule is enforced by review and by the fact that every documented command
  already carries the flag.
