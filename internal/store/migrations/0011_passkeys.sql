-- Passkeys (WebAuthn credentials). Public keys only, nothing here is a secret.
-- webauthn_handle is the user handle the authenticator stores: 64 random
-- bytes set on the first registration, never the numeric account id.
ALTER TABLE users ADD COLUMN webauthn_handle BLOB;
CREATE UNIQUE INDEX users_webauthn_handle ON users (webauthn_handle) WHERE webauthn_handle IS NOT NULL;

CREATE TABLE passkeys (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id   BLOB NOT NULL UNIQUE,
    public_key      BLOB NOT NULL,
    aaguid          BLOB,
    sign_count      INTEGER NOT NULL DEFAULT 0,
    -- comma list: internal,hybrid,usb,nfc,ble
    transports      TEXT NOT NULL DEFAULT '',
    backup_eligible INTEGER NOT NULL DEFAULT 0,
    backup_state    INTEGER NOT NULL DEFAULT 0,
    -- the person's own label, at most 64 characters
    name            TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    last_used_at    TEXT,
    last_used_ip    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX passkeys_user ON passkeys (user_id);
