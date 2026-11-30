-- +goose Up
-- A public app (on a phone, in a browser) has no secret: PKCE is its proof.
ALTER TABLE oidc_clients ADD COLUMN public INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE oidc_clients DROP COLUMN public;
