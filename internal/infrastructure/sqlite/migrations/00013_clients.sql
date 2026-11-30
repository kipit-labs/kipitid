-- +goose Up
-- The apps admins make in the admin panel (oidc profile only); those in KIPITID_CLIENTS aren't here. Secrets are
-- kept as SHA-256 only, shown once when made. Lists are JSON arrays.
CREATE TABLE oidc_clients (
    id                        TEXT PRIMARY KEY,
    name                      TEXT NOT NULL DEFAULT '',
    redirect_uris             TEXT NOT NULL,
    post_logout_redirect_uris TEXT NOT NULL DEFAULT '[]',
    secret_hashes             TEXT NOT NULL,
    skip_consent              INTEGER NOT NULL DEFAULT 0,
    mfa                       INTEGER NOT NULL DEFAULT 0,
    groups                    TEXT NOT NULL DEFAULT '[]',
    restricted                INTEGER NOT NULL DEFAULT 0,
    created_at                TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE oidc_clients;
