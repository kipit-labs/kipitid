-- +goose Up
-- The audit log's filters by kind, by source (an IP, an IPv6 /64) and by email or actor, read newest first. Emails
-- match whatever their case: a provider's refused sign-in keeps the address as the provider sent it.
CREATE INDEX audit_events_kind ON audit_events (kind, id);
CREATE INDEX audit_events_net ON audit_events (net, id);
CREATE INDEX audit_events_email_nocase ON audit_events (email COLLATE NOCASE, id);
CREATE INDEX audit_events_actor_nocase ON audit_events (actor COLLATE NOCASE, id);

-- +goose Down
DROP INDEX audit_events_actor_nocase;
DROP INDEX audit_events_email_nocase;
DROP INDEX audit_events_net;
DROP INDEX audit_events_kind;
