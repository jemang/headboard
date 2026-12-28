package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// LocalIssuer marks an account that signs in with a password rather than
// through an identity provider. It occupies the oidc_iss column so that one
// uniqueness rule covers both kinds of account; no real issuer can collide with
// it, because a real issuer is an absolute URL.
const LocalIssuer = "local"

// Role is what a person may do in Headboard. It is Headboard's concept, not
// Headscale's — Headscale has no notion of an admin versus a member.
type Role string

const (
	// RoleOwner is the first identity to log in. Cannot be demoted by
	// anyone but another owner, so the tailnet cannot be locked out.
	RoleOwner Role = "owner"

	// RoleAdmin can do everything except change owners.
	RoleAdmin Role = "admin"

	// RoleNetworkAdmin manages the policy and routes but not people.
	RoleNetworkAdmin Role = "network-admin"

	// RoleAuditor reads everything, changes nothing.
	RoleAuditor Role = "auditor"

	// RoleMember sees only their own devices.
	RoleMember Role = "member"
)

// Rank orders roles for comparison. A higher rank includes every capability of
// the ranks below it, except that network-admin and auditor are deliberately
// narrow rather than "admin minus a bit".
func (r Role) Rank() int {
	switch r {
	case RoleOwner:
		return 50
	case RoleAdmin:
		return 40
	case RoleNetworkAdmin:
		return 30
	case RoleAuditor:
		return 20
	case RoleMember:
		return 10
	default:
		return 0
	}
}

// Valid reports whether the role is one Headboard knows.
func (r Role) Valid() bool { return r.Rank() > 0 }

// AdmissionState controls whether an authenticated account may use Headboard.
// It is separate from Role so an approved member remains narrowly scoped.
type AdmissionState string

const (
	AdmissionActive   AdmissionState = "active"
	AdmissionPending  AdmissionState = "pending"
	AdmissionRejected AdmissionState = "rejected"
)

func (s AdmissionState) Valid() bool {
	return s == AdmissionActive || s == AdmissionPending || s == AdmissionRejected
}

// User is a Headboard account: an identity plus the role and the Headscale user
// it maps to.
type User struct {
	ID        int64          `json:"id"`
	Role      Role           `json:"role"`
	Admission AdmissionState `json:"admission"`

	OIDCIssuer  string `json:"-"`
	OIDCSubject string `json:"-"`

	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl,omitempty"`

	// Username is the name Headscale gives this person's user when they sign
	// in to it through Headboard. Empty until an administrator sets it.
	Username string `json:"username,omitempty"`

	// HeadscaleUserID is nil until the identity is linked to a Headscale
	// user. An unlinked member can log in but has no devices to show, which
	// is why the admin link screen exists.
	HeadscaleUserID *int64 `json:"headscaleUserId,omitempty"`

	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`

	// NotifyEmail is where notification e-mails go instead of Email; empty
	// means Email.
	NotifyEmail string `json:"notifyEmail,omitempty"`
	// EmailCritical, EmailImportant and EmailInfo choose which notifications
	// this account also gets by e-mail. In-app notifications are always on.
	EmailCritical  bool `json:"emailCritical"`
	EmailImportant bool `json:"emailImportant"`
	EmailInfo      bool `json:"emailInfo"`

	// PasswordHash is never serialised. Empty for accounts that sign in
	// through an identity provider.
	PasswordHash string `json:"-"`

	// PasswordAccount and PasswordSet say how the account signs in, for the
	// People page: a password account, and whether its owner has chosen the
	// password yet. They are filled in when the row is read.
	PasswordAccount bool `json:"local,omitempty"`
	PasswordSet     bool `json:"passwordSet,omitempty"`

	// PinHash is the sudo PIN, argon2id like the password; empty until set.
	PinHash        string     `json:"-"`
	PinFailures    int        `json:"-"`
	PinLockedUntil *time.Time `json:"-"`

	// CredVersion goes up when a credential is reset; a session from an
	// older version is no longer accepted.
	CredVersion int64 `json:"-"`
}

// Local reports whether this account signs in with a password.
func (u User) Local() bool { return u.OIDCIssuer == LocalIssuer }

// Linked reports whether this identity maps to a Headscale user.
func (u User) Linked() bool { return u.HeadscaleUserID != nil }

// Active reports whether this account has been admitted to Headboard.
func (u User) Active() bool { return u.Admission == AdmissionActive }

const userColumns = `
	id, oidc_iss, oidc_sub, email, display_name, avatar_url,
	headscale_user_id, role, admission, created_at, last_login_at, password_hash,
	pin_hash, pin_failures, pin_locked_until, cred_version,
	notify_email, email_critical, email_important, email_info, username`

// scanner is the shared shape of *sql.Row and *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

func scanUser(row scanner) (User, error) {
	var u User

	err := row.Scan(
		&u.ID, &u.OIDCIssuer, &u.OIDCSubject, &u.Email, &u.DisplayName,
		&u.AvatarURL, &u.HeadscaleUserID, &u.Role,
		&u.Admission,
		intoTime(&u.CreatedAt), intoNullTime(&u.LastLoginAt), &u.PasswordHash,
		&u.PinHash, &u.PinFailures, intoNullTime(&u.PinLockedUntil), &u.CredVersion,
		&u.NotifyEmail, &u.EmailCritical, &u.EmailImportant, &u.EmailInfo, &u.Username,
	)
	if err != nil {
		return User{}, err
	}

	u.PasswordAccount = u.Local()
	u.PasswordSet = u.PasswordHash != ""

	return u, nil
}

// UserByOIDC looks an identity up by issuer and subject.
func (s *Store) UserByOIDC(ctx context.Context, iss, sub string) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT`+userColumns+` FROM users WHERE oidc_iss = ? AND oidc_sub = ?`, iss, sub)

	return scanUser(row)
}

// UserByID looks an account up by its Headboard id.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT`+userColumns+` FROM users WHERE id = ?`, id)

	return scanUser(row)
}

// ListUsers returns every Headboard account, newest last.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT`+userColumns+` FROM users ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	defer rows.Close()

	var out []User

	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning user: %w", err)
		}

		out = append(out, u)
	}

	return out, rows.Err()
}

// UpsertLogin records a successful OIDC login, creating the account on first
// sight.
//
// The first identity to log in becomes owner. That is done in the same
// statement as the insert, so two simultaneous first logins cannot both win the
// role: the second sees a non-empty table.
func (s *Store) UpsertLogin(ctx context.Context, u User) (User, error) {
	now := nowText()

	row := s.db.QueryRowContext(ctx, `
		INSERT INTO users (oidc_iss, oidc_sub, email, display_name, avatar_url,
		                   headscale_user_id, role, admission, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?,
		        CASE WHEN EXISTS (SELECT 1 FROM users) THEN ? ELSE ? END,
		        CASE WHEN EXISTS (SELECT 1 FROM users) THEN ? ELSE ? END,
		        ?)
		ON CONFLICT (oidc_iss, oidc_sub) DO UPDATE SET
			email         = excluded.email,
			display_name  = excluded.display_name,
			avatar_url    = excluded.avatar_url,
			last_login_at = excluded.last_login_at
		RETURNING`+userColumns,
		u.OIDCIssuer, u.OIDCSubject, u.Email, u.DisplayName, u.AvatarURL,
		u.HeadscaleUserID, string(RoleMember), string(RoleOwner),
		string(AdmissionPending), string(AdmissionActive), now,
	)

	return scanUser(row)
}

// ErrLinkTaken is returned when a Headscale user is already claimed.
var ErrLinkTaken = errors.New("that headscale user is already linked to another account")

// LinkHeadscaleUser points a Headboard account at a Headscale user. Passing nil
// unlinks it.
func (s *Store) LinkHeadscaleUser(ctx context.Context, id int64, headscaleUserID *int64) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`UPDATE users SET headscale_user_id = ? WHERE id = ? RETURNING`+userColumns,
		headscaleUserID, id)

	u, err := scanUser(row)
	if isUniqueViolation(err) {
		return User{}, ErrLinkTaken
	}

	return u, err
}

// SetRole changes an account's role.
func (s *Store) SetRole(ctx context.Context, id int64, role Role) (User, error) {
	return s.setRole(ctx, id, role, false)
}

// SetRoleKeepingOwner is SetRole for a change a person asks for: it refuses,
// with ErrLastOwner, to demote the only owner who can sign in.
func (s *Store) SetRoleKeepingOwner(ctx context.Context, id int64, role Role) (User, error) {
	return s.setRole(ctx, id, role, true)
}

func (s *Store) setRole(ctx context.Context, id int64, role Role, keepOwner bool) (User, error) {
	if !role.Valid() {
		return User{}, fmt.Errorf("unknown role %q", role)
	}

	guard := ""
	if keepOwner && role != RoleOwner {
		guard = keepsAnOwner
	}

	row := s.db.QueryRowContext(ctx,
		`UPDATE users SET role = ? WHERE id = ?`+guard+` RETURNING`+userColumns, string(role), id)

	return s.orLastOwner(ctx, id, row)
}

// ErrLastOwner is returned when a change would leave no owner who can sign in.
var ErrLastOwner = errors.New("this is the only owner who can sign in")

// keepsAnOwner is added to an UPDATE that demotes or shuts out an account. It
// matches no row when that account is the only active owner, so the check and
// the change are one statement: two requests at once cannot each see the
// other's owner and remove both.
const keepsAnOwner = ` AND NOT (role = 'owner' AND admission = 'active' AND NOT EXISTS (
	SELECT 1 FROM users o WHERE o.role = 'owner' AND o.admission = 'active' AND o.id <> users.id))`

// orLastOwner reads the row a guarded UPDATE returned. No row means either no
// such account or the guard refused; the two are told apart here.
func (s *Store) orLastOwner(ctx context.Context, id int64, row scanner) (User, error) {
	u, err := scanUser(row)
	if !errors.Is(err, ErrNotFound) {
		return u, err
	}

	var exists int
	if s.db.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, id).Scan(&exists) == nil {
		return User{}, ErrLastOwner
	}

	return User{}, ErrNotFound
}

// SetAdmission records an owner's or administrator's access decision.
func (s *Store) SetAdmission(ctx context.Context, id int64, admission AdmissionState) (User, error) {
	return s.setAdmission(ctx, id, admission, false)
}

// SetAdmissionKeepingOwner is SetAdmission for a change a person asks for: it
// refuses, with ErrLastOwner, to shut out the only owner who can sign in.
func (s *Store) SetAdmissionKeepingOwner(ctx context.Context, id int64, admission AdmissionState) (User, error) {
	return s.setAdmission(ctx, id, admission, true)
}

func (s *Store) setAdmission(ctx context.Context, id int64, admission AdmissionState, keepOwner bool) (User, error) {
	if !admission.Valid() {
		return User{}, fmt.Errorf("unknown admission state %q", admission)
	}

	guard := ""
	if keepOwner && admission != AdmissionActive {
		guard = keepsAnOwner
	}

	row := s.db.QueryRowContext(ctx,
		`UPDATE users SET admission = ? WHERE id = ?`+guard+` RETURNING`+userColumns, admission, id)

	return s.orLastOwner(ctx, id, row)
}

// CountOwners reports how many owners can sign in, so the last one cannot be
// demoted or deleted into a locked-out tailnet. A rejected owner does not
// count: they cannot act, so they are no one to fall back on.
func (s *Store) CountOwners(ctx context.Context) (int, error) {
	var n int

	err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM users WHERE role = ? AND admission = ?`, string(RoleOwner), string(AdmissionActive)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting owners: %w", err)
	}

	return n, nil
}

// DeleteUser removes a Headboard account. The Headscale user is untouched.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting user %d: %w", id, err)
	}

	return nil
}

// CountUsers reports how many accounts exist. Used at startup to decide whether
// this is a first run.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int

	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting users: %w", err)
	}

	return n, nil
}

// UserByLocalEmail looks up a password account.
func (s *Store) UserByLocalEmail(ctx context.Context, email string) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT`+userColumns+` FROM users WHERE oidc_iss = ? AND oidc_sub = ?`,
		LocalIssuer, normaliseEmail(email))

	return scanUser(row)
}

// CreateLocalOwner creates the first password account, as owner.
//
// It refuses if any account already exists: this runs unattended at startup,
// and quietly minting an owner into a populated database would be a way in that
// nobody asked for.
func (s *Store) CreateLocalOwner(ctx context.Context, email, hash string) (User, error) {
	n, err := s.CountUsers(ctx)
	if err != nil {
		return User{}, err
	}

	if n > 0 {
		return User{}, errors.New("accounts already exist")
	}

	row := s.db.QueryRowContext(ctx, `
		INSERT INTO users (oidc_iss, oidc_sub, password_hash, email, display_name, role, admission)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING`+userColumns,
		LocalIssuer, normaliseEmail(email), hash, email, "Administrator", string(RoleOwner), string(AdmissionActive))

	return scanUser(row)
}

// SetPassword replaces an account's password hash. Passing an empty hash would
// leave an account that cannot be signed into, so it is rejected.
func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	if hash == "" {
		return errors.New("refusing to set an empty password")
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	if err != nil {
		return fmt.Errorf("setting password: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}

// LocalOwner returns the password account with the lowest id, which is the one
// the reset path acts on.
func (s *Store) LocalOwner(ctx context.Context) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT`+userColumns+` FROM users WHERE oidc_iss = ? ORDER BY id LIMIT 1`, LocalIssuer)

	return scanUser(row)
}

// TouchLogin records a successful password login.
func (s *Store) TouchLogin(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = ? WHERE id = ?`, nowText(), id)
	if err != nil {
		return fmt.Errorf("recording login: %w", err)
	}

	return nil
}

// normaliseEmail is what makes the local identity stable: the address is the
// subject, so it must not vary by case or stray whitespace.
func normaliseEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

var _ = sql.ErrNoRows

// NotifyPrefs is an account's own choice of notification e-mails.
type NotifyPrefs struct {
	// Email is where they go; empty means the sign-in address.
	Email     string
	Critical  bool
	Important bool
	Info      bool
}

// SetNotifyPrefs records an account's own notification e-mail choices.
func (s *Store) SetNotifyPrefs(ctx context.Context, id int64, p NotifyPrefs) (User, error) {
	row := s.db.QueryRowContext(ctx,
		`UPDATE users SET notify_email = ?, email_critical = ?, email_important = ?, email_info = ?
		 WHERE id = ? RETURNING`+userColumns,
		strings.TrimSpace(p.Email), p.Critical, p.Important, p.Info, id)

	return scanUser(row)
}

// SetPin stores a new sudo PIN hash and forgets earlier failures.
func (s *Store) SetPin(ctx context.Context, id int64, hash string) error {
	return s.execOne(ctx, `UPDATE users SET pin_hash = ?, pin_failures = 0, pin_locked_until = NULL WHERE id = ?`, hash, id)
}

// ResetPinFailures clears the failure count after a correct PIN.
func (s *Store) ResetPinFailures(ctx context.Context, id int64) error {
	return s.execOne(ctx, `UPDATE users SET pin_failures = 0, pin_locked_until = NULL WHERE id = ?`, id)
}

// RecordPinFailure counts a wrong PIN in one statement, so two requests at
// once cannot both read the old count. Reaching max locks sudo until
// now+lock; the lock is returned when it is set.
func (s *Store) RecordPinFailure(ctx context.Context, id int64, max int, lock time.Duration, now time.Time) (int, *time.Time, error) {
	var (
		n      int
		locked *time.Time
	)

	err := s.db.QueryRowContext(ctx, `
		UPDATE users
		SET pin_failures = pin_failures + 1,
		    pin_locked_until = CASE WHEN pin_failures + 1 >= ? THEN ? ELSE pin_locked_until END
		WHERE id = ?
		RETURNING pin_failures, pin_locked_until`,
		max, now.Add(lock).UTC().Format(timeFormat), id,
	).Scan(&n, intoNullTime(&locked))
	if err != nil {
		return 0, nil, fmt.Errorf("recording pin failure: %w", err)
	}

	return n, locked, nil
}

// execOne runs an update that must touch exactly one account.
func (s *Store) execOne(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("updating account: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}

// BumpCredVersion signs an account out of every session it has.
func (s *Store) BumpCredVersion(ctx context.Context, id int64) error {
	return s.execOne(ctx, `UPDATE users SET cred_version = cred_version + 1 WHERE id = ?`, id)
}

// UsersByEmail lists every account with this email, any sign-in method. More
// than one is normal: a local account and an identity-provider one can share it.
func (s *Store) UsersByEmail(ctx context.Context, email string) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT`+userColumns+` FROM users WHERE lower(email) = ? ORDER BY id`, normaliseEmail(email))
	if err != nil {
		return nil, fmt.Errorf("finding accounts: %w", err)
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning user: %w", err)
		}
		out = append(out, u)
	}

	return out, rows.Err()
}

// ResetPassword sets a new password hash, signs the account out everywhere and
// records the reset, all in one transaction.
func (s *Store) ResetPassword(ctx context.Context, id int64, hash string, entry AuditEntry) error {
	if hash == "" {
		return errors.New("refusing to set an empty password")
	}

	return s.resetCredential(ctx, id, `UPDATE users SET password_hash = ?, cred_version = cred_version + 1 WHERE id = ?`, entry, hash, id)
}

// ResetPin clears the sudo PIN and any lock, signs the account out everywhere
// and records the reset, all in one transaction.
func (s *Store) ResetPin(ctx context.Context, id int64, entry AuditEntry) error {
	return s.resetCredential(ctx, id, `UPDATE users SET pin_hash = '', pin_failures = 0, pin_locked_until = NULL, cred_version = cred_version + 1 WHERE id = ?`, entry, id)
}

func (s *Store) resetCredential(ctx context.Context, id int64, update string, entry AuditEntry, args ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting reset: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit

	res, err := tx.ExecContext(ctx, update, args...)
	if err != nil {
		return fmt.Errorf("resetting credential: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO audit_log (actor_user_id, actor_label, action, target_type,
		                       target_id, target_label, before, after, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ActorUserID, entry.ActorLabel, entry.Action, entry.TargetType, entry.TargetID, entry.TargetLabel,
		nullJSON(entry.Before), nullJSON(entry.After), entry.IP,
	); err != nil {
		return fmt.Errorf("recording reset: %w", err)
	}

	return tx.Commit()
}
