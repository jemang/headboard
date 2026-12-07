-- Per-kind e-mail choices. A row overrides the account's severity switch for
-- one notification kind: email 1 always mails it, 0 never does. No row means
-- the severity switch decides, as before. In-app notifications are not
-- affected.
CREATE TABLE notify_kind_prefs (
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL,
    email   INTEGER NOT NULL CHECK (email IN (0, 1)),
    PRIMARY KEY (user_id, kind)
);
