ALTER DOMAIN slug DROP CONSTRAINT slug_check;

ALTER DOMAIN slug ADD CONSTRAINT slug_check CHECK (
    VALUE ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND length(VALUE) BETWEEN 1 AND 160
);
