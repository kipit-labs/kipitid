-- +goose Up
-- The person's picture: its name in the bucket, a random one per picture ('' without one), and the secret part of the
-- address other apps than kipit's get.
ALTER TABLE users ADD COLUMN picture TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN picture_token TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_picture_token ON users (picture_token) WHERE picture_token != '';

-- The pictures to delete from the bucket once due: replaced, removed or their account deleted, and those being
-- uploaded, in case nobody ends up with them.
CREATE TABLE stale_pictures (
    name TEXT PRIMARY KEY,
    due  INTEGER NOT NULL -- unix seconds
) STRICT;

-- +goose StatementBegin
CREATE TRIGGER users_picture_updated AFTER UPDATE OF picture ON users
WHEN old.picture IS NOT new.picture BEGIN
    DELETE FROM stale_pictures WHERE name = new.picture;
    INSERT INTO stale_pictures (name, due) SELECT old.picture, unixepoch() WHERE old.picture != '';
    INSERT INTO events (seq, kind, user_id) SELECT seq, 'user.upserted', new.id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER users_picture_deleted AFTER DELETE ON users
WHEN old.picture != '' BEGIN
    INSERT INTO stale_pictures (name, due) VALUES (old.picture, unixepoch());
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER users_picture_deleted;
DROP TRIGGER users_picture_updated;
DROP TABLE stale_pictures;
DROP INDEX users_picture_token;
ALTER TABLE users DROP COLUMN picture_token;
ALTER TABLE users DROP COLUMN picture;
