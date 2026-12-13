package store

import (
	"context"
	"fmt"
	"time"
)

// SavedSetting is one owner-saved setting from the settings table.
type SavedSetting struct {
	Value     string
	UpdatedAt time.Time
}

// Settings returns every saved setting by key. A key that is absent has never
// been saved, or was reset to its default.
func (s *Store) Settings(ctx context.Context) (map[string]SavedSetting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value, updated_at FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("reading settings: %w", err)
	}
	defer rows.Close()

	out := map[string]SavedSetting{}
	for rows.Next() {
		var (
			key, value string
			at         time.Time
		)
		if err := rows.Scan(&key, &value, intoTime(&at)); err != nil {
			return nil, fmt.Errorf("reading settings: %w", err)
		}
		out[key] = SavedSetting{Value: value, UpdatedAt: at}
	}

	return out, rows.Err()
}

// PutSetting saves one setting. The caller has validated the value.
func (s *Store) PutSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value)
	if err != nil {
		return fmt.Errorf("saving setting %s: %w", key, err)
	}

	return nil
}

// DeleteSetting removes a saved setting, so its default applies again.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key); err != nil {
		return fmt.Errorf("resetting setting %s: %w", key, err)
	}

	return nil
}
