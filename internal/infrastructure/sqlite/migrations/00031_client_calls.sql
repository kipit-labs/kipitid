-- +goose Up
-- Which kipit app may call which other one as the people signed in to it (passes). No row, no call. Not columns of
-- oidc_clients: most kipit apps come from KIPITID_CLIENTS, which has no row there.
CREATE TABLE client_calls (
    caller TEXT NOT NULL,
    callee TEXT NOT NULL,
    write  INTEGER NOT NULL CHECK (write IN (0, 1)),
    PRIMARY KEY (caller, callee)
) STRICT;

-- +goose Down
DROP TABLE client_calls;
