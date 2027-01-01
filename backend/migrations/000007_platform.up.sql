CREATE TABLE contact_messages (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    email citext NOT NULL,
    subject text NOT NULL DEFAULT '',
    body text NOT NULL,
    locale locale_code NOT NULL,
    status text NOT NULL DEFAULT 'unread'
        CHECK (status IN ('unread', 'read', 'archived', 'spam')),
    ip_hash bytea,
    user_agent text NOT NULL DEFAULT '',
    referer text NOT NULL DEFAULT '',
    notification_status text NOT NULL DEFAULT 'pending'
        CHECK (notification_status IN ('pending', 'sent', 'failed', 'skipped')),
    notification_attempts integer NOT NULL DEFAULT 0,
    notification_last_error text,
    notification_next_attempt_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    archived_at timestamptz,
    CONSTRAINT contact_messages_name_present CHECK (length(trim(name)) > 0),
    CONSTRAINT contact_messages_body_present CHECK (length(trim(body)) > 0)
);

CREATE INDEX contact_messages_recent_idx ON contact_messages (created_at DESC);
CREATE INDEX contact_messages_unread_idx ON contact_messages (created_at DESC) WHERE status = 'unread';
CREATE INDEX contact_messages_pending_notification_idx
    ON contact_messages (notification_next_attempt_at)
    WHERE notification_status = 'pending';

CREATE TABLE site_settings (
    key text PRIMARY KEY,
    value jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES admin_users (id) ON DELETE SET NULL,
    CONSTRAINT site_settings_key_present CHECK (length(trim(key)) > 0)
);

CREATE TABLE page_views (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    path text NOT NULL,
    locale locale_code NOT NULL,
    entity_type text,
    entity_slug text,
    visitor_hash bytea NOT NULL,
    referrer_host text,
    referrer_category text NOT NULL DEFAULT 'direct'
        CHECK (referrer_category IN ('direct', 'search', 'social', 'internal', 'other')),
    device_class text NOT NULL DEFAULT 'unknown'
        CHECK (device_class IN ('desktop', 'mobile', 'tablet', 'bot', 'unknown')),
    CONSTRAINT page_views_path_present CHECK (length(path) > 0)
);

CREATE INDEX page_views_occurred_at_idx ON page_views USING brin (occurred_at);
CREATE INDEX page_views_path_idx ON page_views (path, occurred_at DESC);
CREATE INDEX page_views_visitor_idx ON page_views (visitor_hash, occurred_at DESC);

CREATE TABLE analytics_daily (
    day date NOT NULL,
    path text NOT NULL,
    locale locale_code NOT NULL,
    views integer NOT NULL DEFAULT 0,
    unique_visitors integer NOT NULL DEFAULT 0,
    PRIMARY KEY (day, path, locale)
);

CREATE INDEX analytics_daily_recent_idx ON analytics_daily (day DESC);

ALTER TABLE project_translations
    ADD COLUMN search_text text NOT NULL DEFAULT '',
    ADD COLUMN search_vector tsvector
        GENERATED ALWAYS AS (to_tsvector('simple', search_text)) STORED;

CREATE INDEX project_translations_search_vector_idx
    ON project_translations USING gin (search_vector);

CREATE INDEX project_translations_search_trigram_idx
    ON project_translations USING gin (search_text gin_trgm_ops);

ALTER TABLE blog_post_translations
    ADD COLUMN search_text text NOT NULL DEFAULT '',
    ADD COLUMN search_vector tsvector
        GENERATED ALWAYS AS (to_tsvector('simple', search_text)) STORED;

CREATE INDEX blog_post_translations_search_vector_idx
    ON blog_post_translations USING gin (search_vector);

CREATE INDEX blog_post_translations_search_trigram_idx
    ON blog_post_translations USING gin (search_text gin_trgm_ops);

UPDATE project_translations SET search_text = lower(translate(
    coalesce(title, '') || ' ' || coalesce(summary, '') || ' ' || coalesce(slug::text, ''),
    'يىكأإآؤئ‌‍ـ',
    'ییکاااوی'
)) WHERE search_text = '';

UPDATE blog_post_translations SET search_text = lower(translate(
    coalesce(title, '') || ' ' || coalesce(excerpt, '') || ' ' || coalesce(slug::text, ''),
    'يىكأإآؤئ‌‍ـ',
    'ییکاااوی'
)) WHERE search_text = '';
