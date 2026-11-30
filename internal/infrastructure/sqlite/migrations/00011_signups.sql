-- +goose Up
-- A sign-up waiting for its email to be verified: the account is made when the link is opened. Only a SHA-256 of
-- the link's token is stored; one per email, kept a day.
CREATE TABLE signups (
    token_hash    TEXT PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    expires_at    TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE signups;
