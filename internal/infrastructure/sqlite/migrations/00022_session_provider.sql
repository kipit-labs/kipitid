-- +goose Up
-- What a home provider said at a session's sign-in (the accounts module's Session): its ID token, for signing out
-- there, its session ID, for being signed out from there, and whether its groups made the person admin. kipitid has
-- no home provider: they stay empty here, for the contract every app's store passes.
ALTER TABLE sessions ADD COLUMN id_token TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN sid TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN admin INTEGER NOT NULL DEFAULT 0 CHECK (admin IN (0, 1));

-- +goose Down
ALTER TABLE sessions DROP COLUMN admin;
ALTER TABLE sessions DROP COLUMN sid;
ALTER TABLE sessions DROP COLUMN id_token;
