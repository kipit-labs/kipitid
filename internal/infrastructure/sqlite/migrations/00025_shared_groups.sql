-- +goose Up
-- The groups that belong to no app, made by admins; who is in them is in user_groups, as for every group.
CREATE TABLE shared_groups (
    name       TEXT PRIMARY KEY,
    created_at TEXT NOT NULL
) STRICT;

-- The shared groups a restricted app lets in, next to its own; a JSON array.
ALTER TABLE oidc_clients ADD COLUMN allowed_groups TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE oidc_clients DROP COLUMN allowed_groups;
DROP TABLE shared_groups;
