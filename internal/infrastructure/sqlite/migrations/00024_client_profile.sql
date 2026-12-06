-- +goose Up
-- An app made in the panel may be a kipit app too, made through the provision API (kipitiny): its profile, the URL
-- kipitid pokes after each change of people, and whether that API made it (and may delete it). Every app made
-- before is oidc.
ALTER TABLE oidc_clients ADD COLUMN profile TEXT NOT NULL DEFAULT 'oidc' CHECK (profile IN ('oidc', 'kipit'));
ALTER TABLE oidc_clients ADD COLUMN poke TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_clients ADD COLUMN provisioned INTEGER NOT NULL DEFAULT 0 CHECK (provisioned IN (0, 1));

-- +goose Down
ALTER TABLE oidc_clients DROP COLUMN provisioned;
ALTER TABLE oidc_clients DROP COLUMN poke;
ALTER TABLE oidc_clients DROP COLUMN profile;
