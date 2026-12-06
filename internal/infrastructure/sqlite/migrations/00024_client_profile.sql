-- +goose Up
-- An app made in the panel may be a kipit app too, connected from the app itself (/connect): its profile, and the
-- URL kipitid pokes after each change of people. Every app made before is oidc.
ALTER TABLE oidc_clients ADD COLUMN profile TEXT NOT NULL DEFAULT 'oidc' CHECK (profile IN ('oidc', 'kipit'));
ALTER TABLE oidc_clients ADD COLUMN poke TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE oidc_clients DROP COLUMN poke;
ALTER TABLE oidc_clients DROP COLUMN profile;
