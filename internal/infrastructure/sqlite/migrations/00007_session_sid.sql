-- +goose Up
-- The kipitid session that signed in to the request: its id is the ID token's sid.
ALTER TABLE oidc_auth_requests ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
-- The session a user.sessions_revoked ended, when it ended one: the apps end only what signed in from it.
ALTER TABLE events ADD COLUMN session_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE events DROP COLUMN session_id;
ALTER TABLE oidc_auth_requests DROP COLUMN session_id;
