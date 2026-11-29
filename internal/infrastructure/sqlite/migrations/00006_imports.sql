-- +goose Up
-- The users whose friendships an app (its client id) imported already: kipitid holds them from then on, so an import
-- skips a pair both of whose users are here, and an app's stale copy (a retried first sync, a lost cursor) brings
-- back nothing removed since.
CREATE TABLE friendship_imports (
    client_id TEXT NOT NULL,
    user_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (client_id, user_id)
) STRICT;

-- +goose Down
DROP TABLE friendship_imports;
