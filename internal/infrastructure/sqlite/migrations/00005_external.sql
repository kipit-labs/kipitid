-- +goose Up
-- OpenID Connect providers people sign in through, kipitid being their client. client_secret is sealed with
-- KIPITID_SECRET_KEY; domains, space-separated, limit the 'create' policy to those emails ('' for any); sign_in_off
-- stops every sign-in through it, its identities staying linked.
CREATE TABLE external_providers (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    issuer        TEXT NOT NULL UNIQUE,
    client_id     TEXT NOT NULL,
    client_secret BLOB NOT NULL,
    policy        TEXT NOT NULL DEFAULT 'link' CHECK (policy IN ('link', 'create')),
    domains       TEXT NOT NULL DEFAULT '',
    sign_in_off   INTEGER NOT NULL DEFAULT 0 CHECK (sign_in_off IN (0, 1)),
    created_at    TEXT NOT NULL
) STRICT;

-- A person at a provider, matched by (issuer, subject), linked to an account. Keyed by the issuer, not the provider
-- row: removing a provider and adding it again keeps the links.
CREATE TABLE external_identities (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    issuer       TEXT NOT NULL,
    subject      TEXT NOT NULL,
    email        TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    last_used_at TEXT,
    UNIQUE (issuer, subject)
) STRICT;

CREATE INDEX external_identities_user_id ON external_identities (user_id);

-- When an account with no password last confirmed it's them, in this session, by signing in again at a provider.
ALTER TABLE sessions ADD COLUMN confirmed_at TEXT;

-- +goose Down
ALTER TABLE sessions DROP COLUMN confirmed_at;
DROP TABLE external_identities;
DROP TABLE external_providers;
