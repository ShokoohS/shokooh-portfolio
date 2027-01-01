CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE DOMAIN locale_code AS text
    CHECK (VALUE IN ('en', 'fa'));

CREATE DOMAIN slug AS text
    CHECK (VALUE ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND length(VALUE) BETWEEN 1 AND 160);

CREATE FUNCTION set_updated_at() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;
