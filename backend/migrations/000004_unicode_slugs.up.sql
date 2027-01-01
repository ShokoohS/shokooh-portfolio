ALTER DOMAIN slug DROP CONSTRAINT slug_check;

ALTER DOMAIN slug ADD CONSTRAINT slug_check CHECK (
    length(VALUE) BETWEEN 1 AND 160
    AND VALUE !~ '[[:space:][:cntrl:]/?#%&=+.,:;@]'
    AND VALUE !~ '^-'
    AND VALUE !~ '-$'
    AND VALUE !~ '--'
    AND VALUE = lower(VALUE)
);
