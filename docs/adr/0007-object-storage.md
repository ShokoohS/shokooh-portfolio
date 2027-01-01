# ADR-0007: S3-compatible object storage

Status: Accepted — 2027-01-01
Amended: 2027-01-01 (local provider changed from MinIO to SeaweedFS; public delivery changed)

## Context

The platform stores images, diagrams and a downloadable resume. Binary files do not belong in
PostgreSQL, and the production target is unknown, so the application must not be coupled to one
vendor.

## Decision

Depend on the **S3 API**, not on a product. The application talks to `aws-sdk-go-v2` behind a
`storage.Store` interface with six operations: put, get, delete, exists, signed URL and ping.
Any S3-compatible service satisfies it, including AWS S3, Cloudflare R2, Backblaze B2, MinIO,
Garage and SeaweedFS.

File metadata lives in PostgreSQL (`media_assets`); only the bytes live in the object store.

## Amendment: the local provider is SeaweedFS, not MinIO

The original decision named MinIO for local development. **MinIO's images cannot be pulled in this
environment.** `minio/minio` and `minio/mc` are denied on Docker Hub, the same images are denied on
quay.io, and Bitnami's mirror moved behind a subscription during 2025. quay.io itself is reachable
(other images pull from it), so this is specific to MinIO rather than a network restriction.

Two alternatives were tested:

- **Garage** pulls and is a genuine production S3 store, but its image is built from scratch and
  carries no shell, so first-run cluster layout and key setup would need a separate init container
  and a multi-step RPC dance.
- **SeaweedFS** pulls, has a shell, and takes a static credentials file, so the whole local setup is
  one service plus a four-line JSON file.

SeaweedFS was chosen for local development on setup cost alone. Nothing in the application knows
which one is running.

The bucket is created by the application at startup when `S3_AUTO_CREATE_BUCKET=true`, which is the
default outside production. That removes the init container entirely and works identically against
every provider.

## Amendment: media is served by the API by default

The original plan pointed browsers at `S3_PUBLIC_BASE_URL` directly. In practice the bucket is not
anonymously readable, so those URLs returned `403` — an image URL that does not load is a defect,
not a configuration preference.

Media is therefore served by `GET /api/v1/media/{id}` unless `S3_PUBLIC_BASE_URL` is set, in which
case that URL is used verbatim. The streaming route sets `Cache-Control: immutable` for a year, an
`ETag` carrying the content hash, `X-Content-Type-Options: nosniff`, and
`Content-Security-Policy: default-src 'none'; sandbox` so a stored file can never execute in the
site's origin.

This keeps the bucket private by default, works with every provider, and leaves a single
environment variable as the switch to a CDN later.

## Consequences

- Bytes flow through the API in the default configuration. At this traffic level that is
  irrelevant, and the `immutable` cache header means a given asset is fetched once per client.
- Storage keys are `media/<2 hex>/<uuid>-<slug><ext>`, derived from the identifier rather than the
  upload name, so a hostile filename cannot traverse or collide.
- Uploads are deduplicated by SHA-256: the same bytes uploaded twice return the existing asset
  rather than storing a second copy.
- Object storage is an **optional** dependency. If it is not configured the API still starts,
  reports `object-storage` as absent in readiness, and serves everything except media and the
  resume.
- Production still needs a decision about which provider to use, and that decision changes four
  environment variables and nothing else.
