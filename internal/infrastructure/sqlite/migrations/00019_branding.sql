-- +goose Up
-- The instance's branding, set in the admin panel: one row, absent until first set (kipitid's own then).
CREATE TABLE branding (
    id          TEXT PRIMARY KEY CHECK (id = 'branding'),
    name        TEXT NOT NULL,
    accent      TEXT NOT NULL,
    accent_dark TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE branding;
