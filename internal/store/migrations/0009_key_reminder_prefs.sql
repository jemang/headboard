-- Per-account choices for the API key expiry e-mails. Every active owner and
-- admin is mailed by default. An admin may opt out, or have the mail sent to an
-- address other than the one they sign in with: a local owner's sign-in name,
-- admin@headboard.local by default, is not a mailbox.
ALTER TABLE users ADD COLUMN key_reminder_opt_out INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN notify_email TEXT NOT NULL DEFAULT '';
