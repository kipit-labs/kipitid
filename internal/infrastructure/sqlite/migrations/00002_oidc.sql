-- +goose Up
-- An app asking to sign someone in, from /oidc/authorize until its code is exchanged; kept a short while.
CREATE TABLE oidc_auth_requests (
    id             TEXT PRIMARY KEY,
    client_id      TEXT NOT NULL,
    redirect_uri   TEXT NOT NULL,
    state          TEXT NOT NULL DEFAULT '',
    nonce          TEXT NOT NULL DEFAULT '',
    -- Space separated, as in OAuth.
    scopes         TEXT NOT NULL,
    -- The PKCE S256 challenge.
    code_challenge TEXT NOT NULL,
    -- A SHA-256 of the random value in a cookie of the browser that made the request: only it completes the request.
    browser_hash   TEXT NOT NULL,
    -- prompt=none, and max_age in seconds (0 for prompt=login; NULL when the app set none).
    prompt_none    INTEGER NOT NULL DEFAULT 0,
    max_age        INTEGER,
    -- Who signed in, and when and how (space-separated RFC 8176 methods); NULL until then.
    user_id        TEXT REFERENCES users (id) ON DELETE CASCADE,
    auth_time      TEXT,
    amr            TEXT NOT NULL DEFAULT '',
    -- Only a SHA-256 of the code is stored; NULL until it is issued.
    code_hash      TEXT UNIQUE,
    code_at        TEXT,
    created_at     TEXT NOT NULL
) STRICT;

CREATE INDEX oidc_auth_requests_created_at ON oidc_auth_requests (created_at);

-- The keys signing ID and access tokens; the newest signs, older ones verify until their tokens expire.
CREATE TABLE oidc_signing_keys (
    id          TEXT PRIMARY KEY,
    algorithm   TEXT NOT NULL,
    -- PKIX DER.
    public_key  BLOB NOT NULL,
    -- PKCS #8 DER, encrypted with KIPITID_SECRET_KEY (age).
    private_key BLOB NOT NULL,
    created_at  TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE oidc_signing_keys;
DROP TABLE oidc_auth_requests;
