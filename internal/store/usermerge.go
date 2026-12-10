package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// MergeMoved is what MergeHeadscaleUser moved from one Headscale user to the
// other in Headboard's own tables.
type MergeMoved struct {
	// SSHKeys is how many SSH public keys now belong to the kept user.
	SSHKeys int `json:"sshKeys"`
	// SSHRows is how many SSH assignments (host, unix user) moved.
	SSHRows int `json:"sshRows"`
	// AccountID is the Headboard account that was linked to the removed
	// user, if any.
	AccountID *int64 `json:"accountId,omitempty"`
	// AccountEmail names that account for the audit log.
	AccountEmail string `json:"accountEmail,omitempty"`
	// AccountUnlinked is true when the kept user already had its own
	// account, so the removed user's account was unlinked rather than
	// repointed (one Headscale user, one account).
	AccountUnlinked bool `json:"accountUnlinked,omitempty"`
}

// ErrMergeCommit wraps a failure to commit after the commit hook succeeded:
// Headscale already applied its side, Headboard's did not.
var ErrMergeCommit = errors.New("headboard could not save the merge after headscale applied it")

// MergeHeadscaleUser moves Headboard's own data from Headscale user from to
// Headscale user to, in one transaction: SSH keys, SSH assignments, and the
// Headboard account linked to from. commit runs inside the transaction after
// the moves and before the commit; when it fails nothing is saved. That is
// where the caller deletes the user in Headscale, so either both sides change
// or neither does (save for the commit itself failing afterwards, reported
// as ErrMergeCommit).
func (s *Store) MergeHeadscaleUser(ctx context.Context, from, to uint64, commit func() error) (MergeMoved, error) {
	var moved MergeMoved

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return moved, err
	}
	defer tx.Rollback()

	keys, err := affected(tx.ExecContext(ctx,
		`UPDATE ssh_keys SET headscale_user_id = ? WHERE headscale_user_id = ?`, to, from))
	if err != nil {
		return moved, fmt.Errorf("moving ssh keys: %w", err)
	}
	moved.SSHKeys = int(keys)

	// Copy each assignment to the kept user (a row it already has stays as
	// it is), then drop the removed user's rows.
	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO ssh_assignments (host_name, unix_user, headscale_user_id, created_at)
		SELECT host_name, unix_user, ?, created_at FROM ssh_assignments WHERE headscale_user_id = ?`, to, from); err != nil {
		return moved, fmt.Errorf("copying ssh assignments: %w", err)
	}

	rows, err := affected(tx.ExecContext(ctx, `DELETE FROM ssh_assignments WHERE headscale_user_id = ?`, from))
	if err != nil {
		return moved, fmt.Errorf("moving ssh assignments: %w", err)
	}
	moved.SSHRows = int(rows)

	if moved.SSHKeys > 0 || moved.SSHRows > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE ssh_revision SET rev = rev + 1 WHERE id = 1`); err != nil {
			return moved, err
		}
	}

	// One Headscale user has at most one account (a unique index), so the
	// removed user's account takes over the kept user only when that one
	// has none of its own.
	fromID, fromEmail, fromLinked, err := linkedAccount(ctx, tx, from)
	if err != nil {
		return moved, fmt.Errorf("reading the linked account: %w", err)
	}

	if fromLinked {
		_, _, toLinked, err := linkedAccount(ctx, tx, to)
		if err != nil {
			return moved, fmt.Errorf("reading the linked account: %w", err)
		}

		moved.AccountID, moved.AccountEmail = &fromID, fromEmail

		if toLinked {
			moved.AccountUnlinked = true
			_, err = tx.ExecContext(ctx, `UPDATE users SET headscale_user_id = NULL WHERE id = ?`, fromID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE users SET headscale_user_id = ? WHERE id = ?`, to, fromID)
		}

		if err != nil {
			return moved, fmt.Errorf("moving the linked account: %w", err)
		}
	}

	if err := commit(); err != nil {
		return MergeMoved{}, err
	}

	if err := tx.Commit(); err != nil {
		return moved, fmt.Errorf("%w: %v", ErrMergeCommit, err)
	}

	return moved, nil
}

// linkedAccount is the account linked to a Headscale user inside tx.
func linkedAccount(ctx context.Context, tx *sql.Tx, hsUser uint64) (int64, string, bool, error) {
	var id int64
	var email string

	err := tx.QueryRowContext(ctx, `SELECT id, email FROM users WHERE headscale_user_id = ?`, hsUser).Scan(&id, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}

	return id, email, err == nil, err
}
