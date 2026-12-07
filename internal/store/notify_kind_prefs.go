package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// KindEmailOverrides returns an account's per-kind e-mail choices: kind to
// whether it is mailed. A kind that is absent follows the severity switch.
func (s *Store) KindEmailOverrides(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, email FROM notify_kind_prefs WHERE user_id = ?`, userID)
	if err != nil {
		return nil, fmt.Errorf("reading e-mail choices: %w", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var (
			kind  string
			email bool
		)
		if err := rows.Scan(&kind, &email); err != nil {
			return nil, fmt.Errorf("reading e-mail choices: %w", err)
		}
		out[kind] = email
	}

	return out, rows.Err()
}

// KindEmailOverride is one account's choice for one kind; nil when there is
// none and the severity switch decides.
func (s *Store) KindEmailOverride(ctx context.Context, userID int64, kind string) (*bool, error) {
	var email bool
	err := s.db.QueryRowContext(ctx, `SELECT email FROM notify_kind_prefs WHERE user_id = ? AND kind = ?`, userID, kind).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading e-mail choice: %w", err)
	}

	return &email, nil
}

// SetKindEmailOverrides records per-kind choices in one transaction: each
// kind in set gets its value, each kind in clear goes back to its severity
// switch. The caller checks that the kinds exist.
func (s *Store) SetKindEmailOverrides(ctx context.Context, userID int64, set map[string]bool, clear []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saving e-mail choices: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for kind, email := range set {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO notify_kind_prefs (user_id, kind, email) VALUES (?, ?, ?)
			ON CONFLICT (user_id, kind) DO UPDATE SET email = excluded.email`,
			userID, kind, email); err != nil {
			return fmt.Errorf("saving e-mail choice for %s: %w", kind, err)
		}
	}
	for _, kind := range clear {
		if _, err := tx.ExecContext(ctx, `DELETE FROM notify_kind_prefs WHERE user_id = ? AND kind = ?`, userID, kind); err != nil {
			return fmt.Errorf("clearing e-mail choice for %s: %w", kind, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving e-mail choices: %w", err)
	}

	return nil
}
