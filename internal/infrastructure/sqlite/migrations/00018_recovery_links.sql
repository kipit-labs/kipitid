-- +goose Up
-- A recovery link: an admin's (or the server's command line) reset link that removes the account's second factors,
-- for whoever lost them all.
ALTER TABLE password_resets ADD COLUMN recovery INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE password_resets DROP COLUMN recovery;
