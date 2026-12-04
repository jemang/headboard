-- Admin notifications: one row per event, merged while it repeats, with a
-- per-recipient row so every admin has their own read state and e-mail record.
-- Bodies are short text written by Headboard and never carry a key or secret.
CREATE TABLE notifications (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    kind           TEXT NOT NULL,
    severity       TEXT NOT NULL CHECK (severity IN ('critical', 'important', 'info')),
    title          TEXT NOT NULL,
    body           TEXT NOT NULL DEFAULT '',
    link           TEXT NOT NULL DEFAULT '',
    dedupe_key     TEXT NOT NULL,
    occurrences    INTEGER NOT NULL DEFAULT 1,
    first_seen     TEXT NOT NULL,
    last_seen      TEXT NOT NULL,
    last_mailed_at TEXT,
    actor_user_id  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at     TEXT NOT NULL,
    resolved_at    TEXT
);

CREATE INDEX notifications_open ON notifications (dedupe_key, resolved_at);
CREATE INDEX notifications_kind_created ON notifications (kind, created_at);

-- email_state: none (no e-mail for this one), pending (queued or waiting for a
-- retry), sent, skipped (the admin turned that severity off or has no address
-- that can receive mail), failed (gave up after the last retry).
CREATE TABLE notification_recipients (
    notification_id INTEGER NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
    user_id         INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    read_at         TEXT,
    email_state     TEXT NOT NULL DEFAULT 'none',
    email_attempts  INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT,
    emailed_at      TEXT,
    email_error     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (notification_id, user_id)
);

CREATE INDEX notification_recipients_user ON notification_recipients (user_id, read_at);
CREATE INDEX notification_recipients_mail ON notification_recipients (email_state, next_attempt_at);

-- E-mail per severity. In-app notifications are always on. Info is in-app only
-- unless an admin asks for it.
ALTER TABLE users ADD COLUMN email_critical INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN email_important INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN email_info INTEGER NOT NULL DEFAULT 0;

-- An admin who opted out of the key-expiry e-mails keeps getting no e-mail.
UPDATE users SET email_critical = 0, email_important = 0 WHERE key_reminder_opt_out = 1;
ALTER TABLE users DROP COLUMN key_reminder_opt_out;

-- Small facts the notification sources remember between restarts: sign-in
-- sources already seen per account, the last known state of a monitor.
CREATE TABLE notify_state (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
