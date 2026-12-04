package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ReminderSent reports whether the mail for this key, expiration and threshold
// already went out.
func (s *Store) ReminderSent(ctx context.Context, prefix string, expiration time.Time, threshold string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM key_reminders_sent WHERE prefix = ? AND expiration = ? AND threshold = ?`,
		prefix, expiration.UTC().Format(timeFormat), threshold).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("reading key reminder: %w", err)
	}

	return n > 0, nil
}

// MarkReminderSent records that the mail went out. Recording it twice is not
// an error.
func (s *Store) MarkReminderSent(ctx context.Context, prefix string, expiration time.Time, threshold string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO key_reminders_sent (prefix, expiration, threshold) VALUES (?, ?, ?)`,
		prefix, expiration.UTC().Format(timeFormat), threshold)
	if err != nil {
		return fmt.Errorf("recording key reminder: %w", err)
	}

	return nil
}

// RememberKeyExpiration keeps the last known expiration of a watched key.
func (s *Store) RememberKeyExpiration(ctx context.Context, prefix string, expiration time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO key_reminder_keys (prefix, expiration) VALUES (?, ?)
		ON CONFLICT (prefix) DO UPDATE SET expiration = excluded.expiration`,
		prefix, expiration.UTC().Format(timeFormat))
	if err != nil {
		return fmt.Errorf("remembering key expiration: %w", err)
	}

	return nil
}

// KnownKeyExpiration returns the last expiration remembered for a key; ok is
// false when none was.
func (s *Store) KnownKeyExpiration(ctx context.Context, prefix string) (time.Time, bool, error) {
	var t time.Time
	err := s.db.QueryRowContext(ctx,
		`SELECT expiration FROM key_reminder_keys WHERE prefix = ?`, prefix).Scan(intoTime(&t))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, false, nil
		}

		return time.Time{}, false, fmt.Errorf("reading key expiration: %w", err)
	}

	return t, true, nil
}
