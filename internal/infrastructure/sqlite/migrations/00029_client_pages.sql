-- +goose Up
-- The page an app opens on, for people's list of apps; '' is its first post-logout redirect URI.
ALTER TABLE oidc_clients ADD COLUMN url TEXT NOT NULL DEFAULT '';

-- The apps' logos (PNG), by client id. Not a column of oidc_clients, as client_themes: apps of KIPITID_CLIENTS have no
-- row there.
CREATE TABLE client_logos (
    client_id TEXT PRIMARY KEY,
    logo      BLOB NOT NULL,
    hash      TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE client_logos;
ALTER TABLE oidc_clients DROP COLUMN url;
