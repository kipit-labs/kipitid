-- +goose Up
-- When an invite's page first showed its email: only that first opening goes to the audit log.
ALTER TABLE invites ADD COLUMN opened_at TEXT;
-- The users list's last sign-in: the newest sign-in kind of each email.
CREATE INDEX audit_events_email_kind_at ON audit_events (email, kind, at);

-- +goose Down
DROP INDEX audit_events_email_kind_at;
ALTER TABLE invites DROP COLUMN opened_at;
