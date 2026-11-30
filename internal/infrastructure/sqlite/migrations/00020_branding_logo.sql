-- +goose Up
-- The instance's logo: a PNG the server re-encoded, and its hash, which versions its URL. Empty: kipitid's own.
ALTER TABLE branding ADD COLUMN logo BLOB NOT NULL DEFAULT x'';
ALTER TABLE branding ADD COLUMN logo_hash TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE branding DROP COLUMN logo_hash;
ALTER TABLE branding DROP COLUMN logo;
