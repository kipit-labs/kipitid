-- +goose Up
-- An admin whose group the home provider holds (the accounts module's SetProviderAdmin): it may take it away at their
-- next sign-in there, so the last-admin rule counts them apart. kipitid has no home provider: always 0 here, for the
-- contract every app's store passes.
ALTER TABLE user_groups ADD COLUMN by_provider INTEGER NOT NULL DEFAULT 0 CHECK (by_provider IN (0, 1));

-- +goose Down
ALTER TABLE user_groups DROP COLUMN by_provider;
