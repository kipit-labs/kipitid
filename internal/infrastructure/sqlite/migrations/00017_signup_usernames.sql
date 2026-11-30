-- +goose Up
-- The username a sign-up asked for, taken when its link is opened ('' for the sign-ups from before).
ALTER TABLE signups ADD COLUMN username TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE signups DROP COLUMN username;
