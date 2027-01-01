CREATE TABLE blog_categories (
    id uuid PRIMARY KEY,
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER blog_categories_set_updated_at
    BEFORE UPDATE ON blog_categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE blog_category_translations (
    category_id uuid NOT NULL REFERENCES blog_categories (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    slug slug NOT NULL,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    PRIMARY KEY (category_id, locale),
    UNIQUE (locale, slug),
    CONSTRAINT blog_category_translations_name_present CHECK (length(trim(name)) > 0)
);

CREATE TABLE blog_tags (
    id uuid PRIMARY KEY,
    slug slug NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE blog_tag_translations (
    tag_id uuid NOT NULL REFERENCES blog_tags (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    name text NOT NULL,
    PRIMARY KEY (tag_id, locale),
    CONSTRAINT blog_tag_translations_name_present CHECK (length(trim(name)) > 0)
);

CREATE TABLE blog_posts (
    id uuid PRIMARY KEY,
    category_id uuid REFERENCES blog_categories (id) ON DELETE SET NULL,
    cover_media_id uuid REFERENCES media_assets (id) ON DELETE SET NULL,
    author_user_id uuid REFERENCES admin_users (id) ON DELETE SET NULL,
    is_featured boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER blog_posts_set_updated_at
    BEFORE UPDATE ON blog_posts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX blog_posts_featured_idx ON blog_posts (is_featured) WHERE is_featured;

CREATE TABLE blog_post_translations (
    id uuid PRIMARY KEY,
    post_id uuid NOT NULL REFERENCES blog_posts (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    slug slug NOT NULL,
    title text NOT NULL,
    excerpt text NOT NULL DEFAULT '',
    content_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    content_html text NOT NULL DEFAULT '',
    reading_minutes integer NOT NULL DEFAULT 1,
    word_count integer NOT NULL DEFAULT 0,
    seo_title text,
    seo_description text,
    og_media_id uuid REFERENCES media_assets (id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'scheduled', 'published', 'archived')),
    scheduled_for timestamptz,
    published_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (post_id, locale),
    UNIQUE (locale, slug),
    CONSTRAINT blog_post_translations_title_present CHECK (length(trim(title)) > 0),
    CONSTRAINT blog_post_translations_reading_minutes_positive CHECK (reading_minutes > 0),
    CONSTRAINT blog_post_translations_published_has_timestamp
        CHECK (status <> 'published' OR published_at IS NOT NULL),
    CONSTRAINT blog_post_translations_scheduled_has_time
        CHECK (status <> 'scheduled' OR scheduled_for IS NOT NULL)
);

CREATE TRIGGER blog_post_translations_set_updated_at
    BEFORE UPDATE ON blog_post_translations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX blog_post_translations_public_idx
    ON blog_post_translations (locale, published_at DESC)
    WHERE status = 'published';

CREATE INDEX blog_post_translations_due_idx
    ON blog_post_translations (scheduled_for)
    WHERE status = 'scheduled';

CREATE TABLE blog_post_revisions (
    id uuid PRIMARY KEY,
    translation_id uuid NOT NULL REFERENCES blog_post_translations (id) ON DELETE CASCADE,
    title text NOT NULL,
    content_json jsonb NOT NULL,
    created_by uuid REFERENCES admin_users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX blog_post_revisions_history_idx
    ON blog_post_revisions (translation_id, created_at DESC);

CREATE TABLE blog_post_tags (
    post_id uuid NOT NULL REFERENCES blog_posts (id) ON DELETE CASCADE,
    tag_id uuid NOT NULL REFERENCES blog_tags (id) ON DELETE CASCADE,
    PRIMARY KEY (post_id, tag_id)
);

CREATE INDEX blog_post_tags_by_tag_idx ON blog_post_tags (tag_id, post_id);
