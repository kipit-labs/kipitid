-- +goose Up
-- The rest of the theme: a tint mixed into surfaces (#rrggbb), and corners, font and density, each one of the UI's
-- choices. Empty is kipitid's own.
ALTER TABLE branding ADD COLUMN tint TEXT NOT NULL DEFAULT '';
ALTER TABLE branding ADD COLUMN radius TEXT NOT NULL DEFAULT '';
ALTER TABLE branding ADD COLUMN font TEXT NOT NULL DEFAULT '';
ALTER TABLE branding ADD COLUMN density TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE branding DROP COLUMN density;
ALTER TABLE branding DROP COLUMN font;
ALTER TABLE branding DROP COLUMN radius;
ALTER TABLE branding DROP COLUMN tint;
