-- +goose Up
-- Who blocked whom: one way, so a pair may have two. The apps get them as they do the friendships.
CREATE TABLE blocks (
    blocker_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    blocked_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    PRIMARY KEY (blocker_id, blocked_id),
    CHECK (blocker_id != blocked_id)
) STRICT;

CREATE INDEX blocks_blocked ON blocks (blocked_id);

-- +goose StatementBegin
CREATE TRIGGER blocks_inserted AFTER INSERT ON blocks BEGIN
    INSERT INTO events (seq, kind, user_id, other_id) SELECT seq, 'block.upserted', new.blocker_id, new.blocked_id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER blocks_deleted AFTER DELETE ON blocks BEGIN
    INSERT INTO events (seq, kind, user_id, other_id) SELECT seq, 'block.deleted', old.blocker_id, old.blocked_id FROM next_seq;
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE blocks;
