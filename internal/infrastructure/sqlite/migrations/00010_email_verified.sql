-- +goose Up
-- When the account's email was shown to reach its owner: an emailed invite accepted, or a provider's verified email
-- at sign-up. NULL for an unverified one (the first admin's, a copied invite link's).
ALTER TABLE users ADD COLUMN email_verified_at TEXT;
-- The invite went out by email: accepting it verifies the email. A link the admin copied verifies nothing.
ALTER TABLE invites ADD COLUMN emailed INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE invites DROP COLUMN emailed;
ALTER TABLE users DROP COLUMN email_verified_at;
