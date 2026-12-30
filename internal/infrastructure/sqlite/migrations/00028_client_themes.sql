-- +goose Up
-- The kipit apps that wear this server's theme, by id. Not a column of oidc_clients: most kipit apps come from
-- KIPITID_CLIENTS, which has no row there.
CREATE TABLE client_themes (
    client_id TEXT PRIMARY KEY
) STRICT;

-- +goose Down
DROP TABLE client_themes;
