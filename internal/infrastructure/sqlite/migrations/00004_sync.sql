-- +goose Up
-- One friendship per pair, found from either side: requested by one, accepted or pending.
CREATE TABLE friendships (
    requester_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    addressee_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    -- NULL while pending.
    accepted_at  TEXT,
    PRIMARY KEY (requester_id, addressee_id),
    CHECK (requester_id != addressee_id)
) STRICT;

CREATE UNIQUE INDEX friendships_pair ON friendships (min(requester_id, addressee_id), max(requester_id, addressee_id));
CREATE INDEX friendships_addressee ON friendships (addressee_id);

-- The last time the user's sessions were revoked: an app taking a snapshot signs out what was signed in before.
ALTER TABLE users ADD COLUMN sessions_revoked_at TEXT;

-- Every user deleted, kept forever (a snapshot names them, and the apps delete only those), by users_deleted.
CREATE TABLE deleted_users (
    id         TEXT PRIMARY KEY,
    deleted_at TEXT NOT NULL
) STRICT;

-- The changes the apps copy. seq is a time in microseconds, made strictly increasing: a restored database never hands
-- out a seq an app already holds, so an app's cursor naming no event is how kipitid finds it was restored. No foreign
-- key: a user's deletion is an event too. user_id is the user, or the friendship's requester; other_id its addressee.
-- kind 'epoch' starts an epoch: the apps never see it, their cursor may name it.
CREATE TABLE events (
    seq      INTEGER PRIMARY KEY,
    kind     TEXT NOT NULL,
    user_id  TEXT NOT NULL DEFAULT '',
    other_id TEXT NOT NULL DEFAULT ''
) STRICT;

-- The newest row is the epoch: new with the database, and again when an app's cursor shows the log went back.
CREATE TABLE epochs (
    id         TEXT PRIMARY KEY,
    started_at INTEGER NOT NULL
) STRICT;

-- +goose StatementBegin
CREATE VIEW next_seq AS
SELECT max(coalesce((SELECT max(seq) FROM events), 0) + 1, CAST(unixepoch('subsec') * 1000000 AS INTEGER)) AS seq;
-- +goose StatementEnd

INSERT INTO events (seq, kind) SELECT seq, 'epoch' FROM next_seq;
INSERT INTO epochs (id, started_at) SELECT lower(hex(randomblob(16))), max(seq) FROM events;

-- Every change the apps see is written by the statement that makes it, in its transaction.
-- +goose StatementBegin
CREATE TRIGGER users_inserted AFTER INSERT ON users BEGIN
    INSERT INTO events (seq, kind, user_id) SELECT seq, 'user.upserted', new.id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER users_updated AFTER UPDATE OF name, language, unit, visibility, banned_at ON users
WHEN old.name IS NOT new.name OR old.language IS NOT new.language OR old.unit IS NOT new.unit
    OR old.visibility IS NOT new.visibility OR (old.banned_at IS NULL) != (new.banned_at IS NULL) BEGIN
    INSERT INTO events (seq, kind, user_id)
    SELECT seq, CASE WHEN old.banned_at IS NULL AND new.banned_at IS NOT NULL THEN 'user.banned' ELSE 'user.upserted' END, new.id
    FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER users_deleted AFTER DELETE ON users BEGIN
    INSERT INTO events (seq, kind, user_id) SELECT seq, 'user.deleted', old.id FROM next_seq;
    INSERT OR REPLACE INTO deleted_users (id, deleted_at) VALUES (old.id, strftime('%Y-%m-%dT%H:%M:%fZ'));
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER friendships_inserted AFTER INSERT ON friendships BEGIN
    INSERT INTO events (seq, kind, user_id, other_id) SELECT seq, 'friendship.upserted', new.requester_id, new.addressee_id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER friendships_updated AFTER UPDATE ON friendships BEGIN
    INSERT INTO events (seq, kind, user_id, other_id) SELECT seq, 'friendship.upserted', new.requester_id, new.addressee_id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER friendships_deleted AFTER DELETE ON friendships BEGIN
    INSERT INTO events (seq, kind, user_id, other_id) SELECT seq, 'friendship.deleted', old.requester_id, old.addressee_id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER friendships_deleted;
DROP TRIGGER friendships_updated;
DROP TRIGGER friendships_inserted;
DROP TRIGGER users_deleted;
DROP TRIGGER users_updated;
DROP TRIGGER users_inserted;
DROP VIEW next_seq;
DROP TABLE deleted_users;
DROP TABLE epochs;
DROP TABLE events;
DROP TABLE friendships;
ALTER TABLE users DROP COLUMN sessions_revoked_at;
