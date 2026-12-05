package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Passkey is one WebAuthn credential of an account. The public key and the
// credential id are not secrets, but they are never sent to the browser
// either: the UI only needs the label and the dates.
type Passkey struct {
	ID             int64
	UserID         int64
	CredentialID   []byte
	PublicKey      []byte
	AAGUID         []byte
	SignCount      uint32
	Transports     []string
	BackupEligible bool
	// BackupState is true for a synced passkey (a password manager or a
	// platform keychain), false for one bound to a single device.
	BackupState bool
	Name        string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	LastUsedIP  string
}

// PasskeyNameMax is the longest label a passkey may have.
const PasskeyNameMax = 64

// webAuthnHandleLen is the size of the user handle: the WebAuthn maximum, all
// random, so it says nothing about the account it belongs to.
const webAuthnHandleLen = 64

// ErrPasskeyExists is returned when the credential is already registered.
var ErrPasskeyExists = errors.New("that passkey is already registered")

const passkeyColumns = `
	id, user_id, credential_id, public_key, aaguid, sign_count, transports,
	backup_eligible, backup_state, name, created_at, last_used_at, last_used_ip`

func scanPasskey(row scanner) (Passkey, error) {
	var (
		p          Passkey
		transports string
	)

	err := row.Scan(&p.ID, &p.UserID, &p.CredentialID, &p.PublicKey, &p.AAGUID, &p.SignCount, &transports,
		&p.BackupEligible, &p.BackupState, &p.Name, intoTime(&p.CreatedAt), intoNullTime(&p.LastUsedAt), &p.LastUsedIP)
	if err != nil {
		return Passkey{}, err
	}

	if transports != "" {
		p.Transports = strings.Split(transports, ",")
	}

	return p, nil
}

// ListPasskeys returns an account's passkeys, oldest first.
func (s *Store) ListPasskeys(ctx context.Context, userID int64) ([]Passkey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT`+passkeyColumns+` FROM passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing passkeys: %w", err)
	}
	defer rows.Close()

	out := []Passkey{}
	for rows.Next() {
		p, err := scanPasskey(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning passkey: %w", err)
		}
		out = append(out, p)
	}

	return out, rows.Err()
}

// PasskeyByCredentialID finds the passkey a sign-in assertion names.
func (s *Store) PasskeyByCredentialID(ctx context.Context, credentialID []byte) (Passkey, error) {
	return scanPasskey(s.db.QueryRowContext(ctx, `SELECT`+passkeyColumns+` FROM passkeys WHERE credential_id = ?`, credentialID))
}

// UserByWebAuthnHandle finds the account a discoverable passkey belongs to.
func (s *Store) UserByWebAuthnHandle(ctx context.Context, handle []byte) (User, error) {
	if len(handle) == 0 {
		return User{}, ErrNotFound
	}

	return scanUser(s.db.QueryRowContext(ctx, `SELECT`+userColumns+` FROM users WHERE webauthn_handle = ?`, handle))
}

// WebAuthnHandle is the account's user handle, nil until its first passkey.
func (s *Store) WebAuthnHandle(ctx context.Context, userID int64) ([]byte, error) {
	var handle []byte
	if err := s.db.QueryRowContext(ctx, `SELECT webauthn_handle FROM users WHERE id = ?`, userID).Scan(&handle); err != nil {
		return nil, err
	}

	return handle, nil
}

// EnsureWebAuthnHandle returns the account's user handle, creating it on the
// first registration. The UPDATE only fills an empty column, so two
// registrations at once still end with one handle.
func (s *Store) EnsureWebAuthnHandle(ctx context.Context, userID int64) ([]byte, error) {
	handle, err := s.WebAuthnHandle(ctx, userID)
	if err != nil || len(handle) > 0 {
		return handle, err
	}

	fresh := make([]byte, webAuthnHandleLen)
	if _, err := rand.Read(fresh); err != nil {
		return nil, fmt.Errorf("generating a user handle: %w", err)
	}

	if _, err := s.db.ExecContext(ctx,
		`UPDATE users SET webauthn_handle = ? WHERE id = ? AND webauthn_handle IS NULL`, fresh, userID); err != nil {
		return nil, fmt.Errorf("storing the user handle: %w", err)
	}

	return s.WebAuthnHandle(ctx, userID)
}

// AddPasskey stores a newly registered passkey.
func (s *Store) AddPasskey(ctx context.Context, p Passkey) (Passkey, error) {
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO passkeys (user_id, credential_id, public_key, aaguid, sign_count, transports,
		                      backup_eligible, backup_state, name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING`+passkeyColumns,
		p.UserID, p.CredentialID, p.PublicKey, p.AAGUID, p.SignCount, strings.Join(p.Transports, ","),
		p.BackupEligible, p.BackupState, truncateName(p.Name), nowText())

	out, err := scanPasskey(row)
	if isUniqueViolation(err) {
		return Passkey{}, ErrPasskeyExists
	}

	return out, err
}

// RenamePasskey changes the label of one of the account's own passkeys.
func (s *Store) RenamePasskey(ctx context.Context, userID, id int64, name string) (Passkey, error) {
	return scanPasskey(s.db.QueryRowContext(ctx,
		`UPDATE passkeys SET name = ? WHERE id = ? AND user_id = ? RETURNING`+passkeyColumns,
		truncateName(name), id, userID))
}

// DeletePasskey removes one of the account's own passkeys and signs the
// account out of every session, in one transaction. The caller signs the
// current session back in.
func (s *Store) DeletePasskey(ctx context.Context, userID, id int64) (Passkey, error) {
	var out Passkey

	err := s.passkeyTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = scanPasskey(tx.QueryRowContext(ctx,
			`DELETE FROM passkeys WHERE id = ? AND user_id = ? RETURNING`+passkeyColumns, id, userID))
		if err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `UPDATE users SET cred_version = cred_version + 1 WHERE id = ?`, userID)

		return err
	})

	return out, err
}

// DeleteAllPasskeys removes every passkey of an account and signs it out of
// every session: an administrator's answer to a lost device or a person the
// identity provider has disabled. It returns how many were removed.
func (s *Store) DeleteAllPasskeys(ctx context.Context, userID int64) (int, error) {
	var n int64

	err := s.passkeyTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET cred_version = cred_version + 1 WHERE id = ?`, userID)
		if err != nil {
			return err
		}
		if rows, _ := res.RowsAffected(); rows == 0 {
			return ErrNotFound
		}

		res, err = tx.ExecContext(ctx, `DELETE FROM passkeys WHERE user_id = ?`, userID)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()

		return nil
	})

	return int(n), err
}

// TouchPasskey records a successful sign-in with a passkey.
func (s *Store) TouchPasskey(ctx context.Context, id int64, signCount uint32, backupState bool, ip string, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE passkeys SET sign_count = ?, backup_state = ?, last_used_at = ?, last_used_ip = ? WHERE id = ?`,
		signCount, backupState, fromTime(at), ip, id)
	if err != nil {
		return fmt.Errorf("recording passkey use: %w", err)
	}

	return nil
}

func (s *Store) passkeyTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting passkey change: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit()
}

func truncateName(name string) string {
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > PasskeyNameMax {
		name = string(r[:PasskeyNameMax])
	}

	return name
}
