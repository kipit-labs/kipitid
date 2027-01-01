-- +goose Up
-- An app that may do everything the person could in the other one: kipitworld, which is every app's screens. Such a row
-- has write too.
ALTER TABLE client_calls ADD COLUMN "full" INTEGER NOT NULL DEFAULT 0 CHECK ("full" IN (0, 1));

-- +goose Down
ALTER TABLE client_calls DROP COLUMN "full";
