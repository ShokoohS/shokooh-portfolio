CREATE TABLE media_assets (
    id uuid PRIMARY KEY,
    bucket text NOT NULL,
    storage_key text NOT NULL UNIQUE,
    original_filename text NOT NULL,
    mime_type text NOT NULL,
    size_bytes bigint NOT NULL,
    width integer,
    height integer,
    checksum_sha256 bytea NOT NULL,
    kind text NOT NULL CHECK (kind IN ('image', 'document', 'diagram')),
    uploaded_by uuid REFERENCES admin_users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT media_assets_size_positive CHECK (size_bytes > 0),
    CONSTRAINT media_assets_filename_present CHECK (length(trim(original_filename)) > 0),
    CONSTRAINT media_assets_dimensions_together
        CHECK ((width IS NULL) = (height IS NULL)),
    CONSTRAINT media_assets_dimensions_positive
        CHECK (width IS NULL OR (width > 0 AND height > 0))
);

CREATE TRIGGER media_assets_set_updated_at
    BEFORE UPDATE ON media_assets
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX media_assets_recent_idx ON media_assets (created_at DESC);
CREATE INDEX media_assets_kind_idx ON media_assets (kind, created_at DESC);
CREATE INDEX media_assets_checksum_idx ON media_assets (checksum_sha256);

CREATE TABLE media_asset_translations (
    media_asset_id uuid NOT NULL REFERENCES media_assets (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    alt_text text NOT NULL DEFAULT '',
    caption text NOT NULL DEFAULT '',
    PRIMARY KEY (media_asset_id, locale)
);

CREATE TABLE resume_files (
    id uuid PRIMARY KEY,
    media_asset_id uuid NOT NULL REFERENCES media_assets (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    version integer NOT NULL,
    is_current boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (locale, version),
    CONSTRAINT resume_files_version_positive CHECK (version > 0)
);

CREATE UNIQUE INDEX resume_files_one_current_per_locale
    ON resume_files (locale)
    WHERE is_current;

ALTER TABLE projects
    ADD COLUMN cover_media_id uuid REFERENCES media_assets (id) ON DELETE SET NULL;

CREATE TABLE project_media (
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    media_asset_id uuid NOT NULL REFERENCES media_assets (id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('gallery', 'diagram')),
    display_order integer NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, media_asset_id, role)
);

CREATE INDEX project_media_lookup_idx ON project_media (project_id, role, display_order);
