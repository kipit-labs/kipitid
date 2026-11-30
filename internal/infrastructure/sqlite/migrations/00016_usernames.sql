-- +goose Up
-- Every account's username, picked by its owner (none until then). usernames keeps each name an account ever held,
-- with that account, after a rename or the account's deletion too: free for it to take back, never for another, so
-- an app keying people on it never hands one person's account to someone else.
ALTER TABLE users ADD COLUMN username TEXT;
CREATE UNIQUE INDEX users_username ON users (username) WHERE username IS NOT NULL;
CREATE TABLE usernames (
    name       TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL,
    claimed_at TEXT NOT NULL
) STRICT;

-- A rename is a user.upserted for the kipit apps, as the other fields they copy.
-- +goose StatementBegin
CREATE TRIGGER users_username_updated AFTER UPDATE OF username ON users
WHEN old.username IS NOT new.username BEGIN
    INSERT INTO events (seq, kind, user_id) SELECT seq, 'user.upserted', new.id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER users_username_updated;
DROP TABLE usernames;
DROP INDEX users_username;
ALTER TABLE users DROP COLUMN username;
