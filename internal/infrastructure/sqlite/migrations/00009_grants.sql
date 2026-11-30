-- +goose Up
-- What a person let an app (an oidc client) know of them, asked once per person, app and scopes, revocable from the
-- account page. No foreign key on client_id: clients live in KIPITID_CLIENTS.
CREATE TABLE oidc_grants (
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_id  TEXT NOT NULL,
    -- Space separated, as in OAuth.
    scopes     TEXT NOT NULL,
    granted_at TEXT NOT NULL,
    PRIMARY KEY (user_id, client_id)
) STRICT;

-- prompt=consent: the consent screen shows even with a grant.
ALTER TABLE oidc_auth_requests ADD COLUMN prompt_consent INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE oidc_auth_requests DROP COLUMN prompt_consent;
DROP TABLE oidc_grants;
