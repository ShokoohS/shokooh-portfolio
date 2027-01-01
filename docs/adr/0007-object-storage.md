# ADR-0007: S3-compatible object storage with MinIO locally

Status: Accepted — 2027-01-01

## Context

The platform stores images, architecture diagrams, and the downloadable resume PDF. These are
binary, occasionally large, served directly to browsers, and must survive a container restart.

Local development must not require a cloud account or network access.

## Decision

An S3-compatible object store behind a narrow internal interface.

- Binary bytes live in the object store. **Metadata lives in Postgres** (`media_assets`: bucket,
  storage key, MIME type, size, dimensions, SHA-256 checksum, uploader, timestamps). Binaries are
  never stored in the database.
- The interface exposed to modules is deliberately small: `Put`, `Get`, `Delete`, `SignedURL`,
  `Exists`. It is defined by the `media` module, not by the storage package, so the dependency
  points inward.
- Implementation uses the AWS SDK for Go v2 with a configurable endpoint and path-style addressing,
  which works against MinIO, Cloudflare R2, Backblaze B2, Hetzner, and AWS itself.
- Local development runs **MinIO** as a Compose service. No production credentials are required to
  build or test.
- Upload validation happens server-side before any write: extension allow-list, MIME sniffing of
  the actual bytes (not the client-supplied `Content-Type`), a size ceiling
  (`UPLOAD_MAX_BYTES`), and image decoding to obtain real dimensions. SVG uploads are sanitized
  before storage.
- Write order is object store first, then the Postgres row. A failed database insert leaves an
  orphan object, which a periodic sweeper removes by comparing keys against `media_assets`. The
  reverse order would leave a row pointing at nothing, which is visible to users; an orphan object
  is not.
- The resume is stored the same way, with `resume_files.is_current` flipped inside a transaction
  so exactly one version per locale is current.

## Alternatives considered

**Local filesystem volume.** Rejected: it ties the application to one node, complicates Kubernetes
(a `ReadWriteMany` volume or a sticky pod), and has no story for CDN delivery or signed URLs.

**Binaries in PostgreSQL (`bytea` or large objects).** Rejected and explicitly forbidden by the
specification: it inflates backups, pushes blob traffic through the connection pool, and makes the
database the bottleneck for image delivery.

**A managed provider SDK directly (Cloudinary, UploadThing).** Rejected: a paid external dependency
and vendor lock-in for a capability MinIO provides locally at zero cost.

**Presigned direct-to-storage uploads from the browser.** Deferred, not rejected. It removes upload
bytes from the API, but it also moves validation to after the write, which needs a quarantine
bucket and a promotion step. Not worth the complexity at current file sizes; revisit if uploads
grow.

## Consequences

- The same code path serves local MinIO and any production S3-compatible provider; only environment
  variables change.
- Public media is served from `S3_PUBLIC_BASE_URL`, which can be pointed at a CDN without code
  changes. Private objects (unpublished drafts) are served through short-lived signed URLs.
- Deleting a `media_assets` row does not immediately delete the object; deletion is soft, and the
  sweeper reclaims storage after a grace period. This makes an accidental delete recoverable.
- Object storage is a hard dependency for media upload, but not for serving already-published
  pages, whose URLs are stored in Postgres.
