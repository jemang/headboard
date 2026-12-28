-- Built-in sign-in for Headscale: Headboard as the OpenID Connect provider.

-- The name Headscale gives this person's user. Empty until an administrator
-- sets it. Compared without case so two accounts cannot differ only by it.
ALTER TABLE users ADD COLUMN username TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX users_username_key ON users (username COLLATE NOCASE) WHERE username <> '';

-- One-time links with which a person sets their own password. Only the hash of
-- the token is kept, and an account has at most one live link.
CREATE TABLE setup_tokens (
    token_hash TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Keys that sign ID tokens. The private key is stored sealed, and the store
-- never opens it.
CREATE TABLE oidc_keys (
    kid        TEXT PRIMARY KEY,
    sealed     TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
