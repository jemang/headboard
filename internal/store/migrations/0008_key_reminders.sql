-- Expiry reminders for Headscale API keys. One row per (key, expiration,
-- threshold) that was mailed, so a restart neither repeats nor skips a mail. A
-- new key has a new prefix and an extended key a new expiration, which is what
-- resets the schedule.
CREATE TABLE key_reminders_sent (
    prefix     TEXT NOT NULL,
    expiration TEXT NOT NULL,
    threshold  TEXT NOT NULL,
    sent_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (prefix, expiration, threshold)
);

-- The last expiration seen for each watched key. Once Headboard's own key has
-- expired Headscale refuses the listing, and this is what still lets the
-- "expired" mail go out.
CREATE TABLE key_reminder_keys (
    prefix     TEXT PRIMARY KEY,
    expiration TEXT NOT NULL
);
