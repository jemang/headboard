package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NewMember is a person an administrator adds by hand. They sign in with a
// password they choose themselves through a setup link.
type NewMember struct {
	Email       string
	DisplayName string
	// Username is the name Headscale gives their user.
	Username string
	// HeadscaleUserID links the account to a Headscale user that already
	// exists. Nil for a person who has no devices yet.
	HeadscaleUserID *int64
}

var (
	// ErrEmailTaken is returned when a password account with that e-mail exists.
	ErrEmailTaken = errors.New("an account with that e-mail already exists")
	// ErrUsernameTaken is returned when another account holds the username.
	ErrUsernameTaken = errors.New("that username belongs to another account")
)

// CreateLocalMember adds a password account with role member, already
// admitted, and no password: until a setup link is used it cannot sign in.
func (s *Store) CreateLocalMember(ctx context.Context, m NewMember) (User, error) {
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO users (oidc_iss, oidc_sub, email, display_name, username, headscale_user_id, role, admission)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING`+userColumns,
		LocalIssuer, normaliseEmail(m.Email), strings.TrimSpace(m.Email), strings.TrimSpace(m.DisplayName),
		m.Username, m.HeadscaleUserID, string(RoleMember), string(AdmissionActive))

	u, err := scanUser(row)

	return u, memberConflict(err)
}

// SetUsername changes the name Headscale gives an account's user.
func (s *Store) SetUsername(ctx context.Context, id int64, username string) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`UPDATE users SET username = ? WHERE id = ? RETURNING`+userColumns, username, id)

	u, err := scanUser(row)

	return u, memberConflict(err)
}

// SetLocalProfile changes a password account's e-mail and name. The e-mail is
// what the person signs in with, so the sign-in key changes with it. An
// account from an identity provider is ErrNotFound here: the provider sets
// both at every sign-in.
func (s *Store) SetLocalProfile(ctx context.Context, id int64, email, displayName string) (User, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE users SET oidc_sub = ?, email = ?, display_name = ?
		WHERE id = ? AND oidc_iss = ? RETURNING`+userColumns,
		normaliseEmail(email), strings.TrimSpace(email), strings.TrimSpace(displayName), id, LocalIssuer)

	u, err := scanUser(row)

	return u, memberConflict(err)
}

// ConvertToLocal turns an account that signed in through an identity provider
// into a password account, in place: the id, role, sudo PIN, passkeys and
// Headscale link all stay. Its e-mail becomes what the person signs in with,
// and it has no password until they choose one through a setup link.
//
// A password account, or no account, is ErrNotFound. An e-mail that a password
// account already signs in with is ErrEmailTaken.
func (s *Store) ConvertToLocal(ctx context.Context, id int64) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("starting the conversion: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	var email string
	if err := tx.QueryRowContext(ctx,
		`SELECT email FROM users WHERE id = ? AND oidc_iss <> ?`, id, LocalIssuer).Scan(&email); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}

		return User{}, err
	}

	u, err := scanUser(tx.QueryRowContext(ctx, `
		UPDATE users SET oidc_iss = ?, oidc_sub = ?, email = ?, password_hash = ''
		WHERE id = ? RETURNING`+userColumns,
		LocalIssuer, normaliseEmail(email), strings.TrimSpace(email), id))
	if err != nil {
		return User{}, memberConflict(err)
	}

	return u, tx.Commit()
}

// DeleteAccountKeepingOwner removes a Headboard account and everything that
// hangs off it (sessions' PIN grants, passkeys, setup link, notifications).
// The Headscale user and its devices are untouched. It refuses, with
// ErrLastOwner, to remove the only owner who can sign in.
//
// Account ids are never given out again (AUTOINCREMENT), which matters: the id
// is the subject Headscale knows the person by.
func (s *Store) DeleteAccountKeepingOwner(ctx context.Context, id int64) error {
	var deleted int64

	err := s.db.QueryRowContext(ctx, `DELETE FROM users WHERE id = ?`+keepsAnOwner+` RETURNING id`, id).Scan(&deleted)
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	var exists int
	if s.db.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, id).Scan(&exists) == nil {
		return ErrLastOwner
	}

	return ErrNotFound
}

// memberConflict names which uniqueness rule an insert or update broke. SQLite
// reports only the column or index in its message, so that is what is read.
func memberConflict(err error) error {
	if !isUniqueViolation(err) {
		return err
	}

	switch msg := err.Error(); {
	case strings.Contains(msg, "username"):
		return ErrUsernameTaken
	case strings.Contains(msg, "headscale_user_id"):
		return ErrLinkTaken
	default:
		return ErrEmailTaken
	}
}

// IssueSetupToken stores the hash of a new setup link for an account and
// drops any earlier one, so only the newest link works.
func (s *Store) IssueSetupToken(ctx context.Context, userID int64, tokenHash string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO setup_tokens (token_hash, user_id, expires_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			token_hash = excluded.token_hash,
			expires_at = excluded.expires_at,
			created_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		tokenHash, userID, expires.UTC().Format(timeFormat))
	if err != nil {
		return fmt.Errorf("issuing setup link: %w", err)
	}

	return nil
}

// IssueResetToken stores the hash of a password reset link, unless the account
// was given a link within the last notWithin. It reports whether it stored one.
//
// Anyone who knows an address can ask for a reset, so the wait is what keeps
// one account from being mailed again and again. A link that is issued
// replaces the account's earlier one, like a setup link.
func (s *Store) IssueResetToken(ctx context.Context, userID int64, tokenHash string, expires time.Time, notWithin time.Duration, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO setup_tokens (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			token_hash = excluded.token_hash,
			expires_at = excluded.expires_at,
			created_at = excluded.created_at
		WHERE setup_tokens.created_at <= ?`,
		tokenHash, userID, expires.UTC().Format(timeFormat), now.UTC().Format(timeFormat),
		now.Add(-notWithin).UTC().Format(timeFormat))
	if err != nil {
		return false, fmt.Errorf("issuing reset link: %w", err)
	}

	n, err := res.RowsAffected()

	return n > 0, err
}

// SetupTokenUser is the account a live setup link belongs to. A link that is
// unknown, used or past its time is ErrNotFound, with nothing to tell them apart.
func (s *Store) SetupTokenUser(ctx context.Context, tokenHash string, now time.Time) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT`+userColumns+` FROM users WHERE id = (
		SELECT user_id FROM setup_tokens WHERE token_hash = ? AND expires_at > ?)`,
		tokenHash, now.UTC().Format(timeFormat))

	return scanUser(row)
}

// SetupTokenFor is the account a live setup link belongs to and when the link
// ends. Unknown, used and expired links are ErrNotFound alike.
func (s *Store) SetupTokenFor(ctx context.Context, tokenHash string, now time.Time) (userID int64, expires time.Time, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT user_id, expires_at FROM setup_tokens WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, now.UTC().Format(timeFormat)).Scan(&userID, intoTime(&expires))
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, ErrNotFound
	}

	return userID, expires, err
}

// CompleteSetup spends a setup link: the link is removed, the password set and
// the account signed out of everything else, in one transaction, so two
// submissions of the same link cannot both succeed.
func (s *Store) CompleteSetup(ctx context.Context, tokenHash, passwordHash string, now time.Time) (User, error) {
	if passwordHash == "" {
		return User{}, errors.New("refusing to set an empty password")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("starting setup: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	var userID int64
	if err := tx.QueryRowContext(ctx,
		`DELETE FROM setup_tokens WHERE token_hash = ? AND expires_at > ? RETURNING user_id`,
		tokenHash, now.UTC().Format(timeFormat)).Scan(&userID); err != nil {
		return User{}, err
	}

	u, err := scanUser(tx.QueryRowContext(ctx,
		`UPDATE users SET password_hash = ?, cred_version = cred_version + 1 WHERE id = ? RETURNING`+userColumns,
		passwordHash, userID))
	if err != nil {
		return User{}, fmt.Errorf("setting the password: %w", err)
	}

	return u, tx.Commit()
}
