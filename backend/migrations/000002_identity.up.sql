CREATE TABLE admin_users (
    id uuid PRIMARY KEY,
    email citext NOT NULL UNIQUE,
    password_hash text NOT NULL,
    display_name text NOT NULL,
    role text NOT NULL DEFAULT 'owner' CHECK (role IN ('owner')),
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz,
    CONSTRAINT admin_users_email_present CHECK (length(trim(email::text)) > 0),
    CONSTRAINT admin_users_display_name_present CHECK (length(trim(display_name)) > 0),
    CONSTRAINT admin_users_password_hash_present CHECK (length(password_hash) > 0)
);

CREATE TRIGGER admin_users_set_updated_at
    BEFORE UPDATE ON admin_users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE admin_sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES admin_users (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    ip_hash bytea,
    user_agent text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    idle_expires_at timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CONSTRAINT admin_sessions_expiry_order CHECK (idle_expires_at <= absolute_expires_at)
);

CREATE INDEX admin_sessions_active_by_user_idx
    ON admin_sessions (user_id, last_seen_at DESC)
    WHERE revoked_at IS NULL;

CREATE INDEX admin_sessions_absolute_expiry_idx ON admin_sessions (absolute_expires_at);

CREATE TABLE audit_logs (
    id uuid PRIMARY KEY,
    actor_user_id uuid REFERENCES admin_users (id) ON DELETE SET NULL,
    actor_email citext,
    action text NOT NULL,
    entity_type text,
    entity_id uuid,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    ip_hash bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT audit_logs_action_present CHECK (length(trim(action)) > 0)
);

CREATE INDEX audit_logs_recent_idx ON audit_logs (created_at DESC);
CREATE INDEX audit_logs_actor_recent_idx ON audit_logs (actor_user_id, created_at DESC);
CREATE INDEX audit_logs_entity_idx ON audit_logs (entity_type, entity_id, created_at DESC);
