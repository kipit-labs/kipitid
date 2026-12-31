-- +goose Up
-- The spaces people share, for every app: who is in each and as what. What is kept in one is each app's.
CREATE TABLE spaces (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('couple', 'flat', 'trip', 'other')),
    -- Days (2027-06-12), both '' without dates.
    starts      TEXT NOT NULL DEFAULT '',
    ends        TEXT NOT NULL DEFAULT '',
    archived_at TEXT
) STRICT;

-- An account's deletion hands its spaces on before it cascades here (Store.DeleteUser).
CREATE TABLE space_members (
    space_id TEXT NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    user_id  TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role     TEXT NOT NULL CHECK (role IN ('owner', 'editor', 'viewer')),
    -- Who joined first comes first.
    position INTEGER NOT NULL,
    PRIMARY KEY (space_id, user_id)
) STRICT;

CREATE INDEX space_members_user ON space_members (user_id);

-- Every space deleted, kept forever, as deleted_users.
CREATE TABLE deleted_spaces (
    id         TEXT PRIMARY KEY,
    deleted_at TEXT NOT NULL
) STRICT;

ALTER TABLE events ADD COLUMN space_id TEXT NOT NULL DEFAULT '';

-- A space is stored whole, its row first: one event tells of its members too.
-- +goose StatementBegin
CREATE TRIGGER spaces_inserted AFTER INSERT ON spaces BEGIN
    INSERT INTO events (seq, kind, space_id) SELECT seq, 'space.upserted', new.id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER spaces_updated AFTER UPDATE ON spaces BEGIN
    INSERT INTO events (seq, kind, space_id) SELECT seq, 'space.upserted', new.id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER spaces_deleted AFTER DELETE ON spaces BEGIN
    INSERT INTO events (seq, kind, space_id) SELECT seq, 'space.deleted', old.id FROM next_seq;
    INSERT OR REPLACE INTO deleted_spaces (id, deleted_at) VALUES (old.id, strftime('%Y-%m-%dT%H:%M:%fZ'));
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE space_members;
DROP TABLE spaces;
DROP TABLE deleted_spaces;
DELETE FROM events WHERE space_id != '' AND seq < (SELECT max(seq) FROM events);
ALTER TABLE events DROP COLUMN space_id;
