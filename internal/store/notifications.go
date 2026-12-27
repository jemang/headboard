package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Notification severities.
const (
	SeverityCritical  = "critical"
	SeverityImportant = "important"
	SeverityInfo      = "info"
)

// E-mail states of one recipient row.
const (
	EmailNone    = "none"
	EmailPending = "pending"
	EmailSent    = "sent"
	EmailSkipped = "skipped"
	EmailFailed  = "failed"
)

// NotificationInput is one event to record. The store merges it into an open
// notification with the same dedupe key, or creates a new one with a snapshot
// of the recipients.
type NotificationInput struct {
	Kind, Severity, Title, Body, Link, DedupeKey string

	// ActorUserID is the admin whose action caused the event. Unless the
	// event is critical, they get it in-app as already read and no e-mail:
	// they know what they just did.
	ActorUserID *int64

	// Count is how many events a new notification starts with, when the
	// source already counted some before raising it (failed sign-ins raise at
	// the fifth). Zero means one. A merged repeat always adds one.
	Count int

	// Email queues an e-mail to every recipient (each one's preferences are
	// applied when it is sent). False for in-app only.
	Email bool

	// Window merges into an open notification only if it was last seen
	// within this long; zero merges for as long as it stays unresolved.
	Window time.Duration

	// Remail re-sends the e-mail and marks the notification unread again when
	// a merged event arrives this long after the last e-mail; zero never
	// re-sends.
	Remail time.Duration

	// HourlyCap bounds new notifications of one kind per hour; past it,
	// events are counted on one overflow notification instead. Zero is no cap.
	HourlyCap int

	// MailCooldown holds back the e-mail of a new notification when one with
	// the same dedupe key, resolved or not, was e-mailed within this long. The
	// notification itself is still recorded and shown. Zero always e-mails.
	MailCooldown time.Duration
}

// NotifyOutcome says what RecordNotification did.
type NotifyOutcome struct {
	ID       int64
	Created  bool
	Mailed   bool // an e-mail was queued (new, or re-mailed on merge)
	Overflow bool // merged into the kind's overflow notification
}

// OverflowSuffix marks a kind's overflow dedupe key.
const OverflowSuffix = "#overflow"

// RecordNotification creates or merges a notification in one transaction.
func (s *Store) RecordNotification(ctx context.Context, in NotificationInput, now time.Time) (NotifyOutcome, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NotifyOutcome{}, fmt.Errorf("recording notification: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	out, err := recordNotification(ctx, tx, in, now)
	if err != nil {
		return NotifyOutcome{}, err
	}

	if err := tx.Commit(); err != nil {
		return NotifyOutcome{}, fmt.Errorf("recording notification: %w", err)
	}

	return out, nil
}

func recordNotification(ctx context.Context, tx *sql.Tx, in NotificationInput, now time.Time) (NotifyOutcome, error) {
	nowS := now.UTC().Format(timeFormat)

	merged, err := mergeOpen(ctx, tx, in, now)
	if err != nil || merged.ID != 0 {
		return merged, err
	}

	if in.HourlyCap > 0 {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM notifications WHERE kind = ? AND created_at >= ? AND dedupe_key NOT LIKE '%' || ?`,
			in.Kind, now.Add(-time.Hour).UTC().Format(timeFormat), OverflowSuffix).Scan(&n); err != nil {
			return NotifyOutcome{}, fmt.Errorf("counting notifications: %w", err)
		}

		if n >= in.HourlyCap {
			over := in
			over.DedupeKey = in.Kind + OverflowSuffix
			over.Title = "More of: " + in.Title
			over.Body = "More events of this kind arrived within the hour. They are counted here instead of one by one; the Activity page has each of them."
			over.Email, over.Remail, over.Window, over.HourlyCap = false, 0, time.Hour, 0
			over.ActorUserID = nil

			out, err := recordNotification(ctx, tx, over, now)
			out.Overflow = true

			return out, err
		}
	}

	if in.Email && in.MailCooldown > 0 {
		var last sql.NullString
		if err := tx.QueryRowContext(ctx,
			`SELECT max(last_mailed_at) FROM notifications WHERE dedupe_key = ?`,
			in.DedupeKey).Scan(&last); err != nil {
			return NotifyOutcome{}, fmt.Errorf("finding the last e-mail: %w", err)
		}
		if last.Valid && last.String >= now.Add(-in.MailCooldown).UTC().Format(timeFormat) {
			in.Email = false
		}
	}

	res, err := tx.ExecContext(ctx, `
		INSERT INTO notifications (kind, severity, title, body, link, dedupe_key, occurrences,
		                           first_seen, last_seen, last_mailed_at, actor_user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Kind, in.Severity, in.Title, in.Body, in.Link, in.DedupeKey, max(in.Count, 1),
		nowS, nowS, nullIf(in.Email, nowS), in.ActorUserID, nowS)
	if err != nil {
		return NotifyOutcome{}, fmt.Errorf("creating notification: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return NotifyOutcome{}, err
	}

	// The recipients are a snapshot: the active owners and admins now. An
	// admin added later does not inherit the history.
	ownAction := in.ActorUserID != nil && in.Severity != SeverityCritical
	actor := int64(0)
	if in.ActorUserID != nil {
		actor = *in.ActorUserID
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO notification_recipients (notification_id, user_id, read_at, email_state, next_attempt_at)
		SELECT ?, id,
		       CASE WHEN ? AND id = ? THEN ? END,
		       CASE WHEN ? AND NOT (? AND id = ?) THEN 'pending' ELSE 'none' END,
		       CASE WHEN ? AND NOT (? AND id = ?) THEN ? END
		FROM users
		WHERE admission = 'active' AND role IN ('owner', 'admin')`,
		id,
		ownAction, actor, nowS,
		in.Email, ownAction, actor,
		in.Email, ownAction, actor, nowS,
	); err != nil {
		return NotifyOutcome{}, fmt.Errorf("adding notification recipients: %w", err)
	}

	return NotifyOutcome{ID: id, Created: true, Mailed: in.Email}, nil
}

// mergeOpen folds the event into an open notification with the same key.
// ID is zero when there is none.
func mergeOpen(ctx context.Context, tx *sql.Tx, in NotificationInput, now time.Time) (NotifyOutcome, error) {
	nowS := now.UTC().Format(timeFormat)

	since := ""
	if in.Window > 0 {
		since = now.Add(-in.Window).UTC().Format(timeFormat)
	}

	var (
		id         int64
		lastMailed *time.Time
	)

	err := tx.QueryRowContext(ctx, `
		SELECT id, last_mailed_at FROM notifications
		WHERE dedupe_key = ? AND resolved_at IS NULL AND (? = '' OR last_seen >= ?)
		ORDER BY id DESC LIMIT 1`,
		in.DedupeKey, since, since).Scan(&id, intoNullTime(&lastMailed))
	if errors.Is(err, sql.ErrNoRows) {
		return NotifyOutcome{}, nil
	}
	if err != nil {
		return NotifyOutcome{}, fmt.Errorf("finding open notification: %w", err)
	}

	remail := in.Email && in.Remail > 0 && (lastMailed == nil || now.Sub(*lastMailed) >= in.Remail)

	if _, err := tx.ExecContext(ctx, `
		UPDATE notifications
		SET occurrences = occurrences + 1, last_seen = ?, title = ?, body = ?, link = ?,
		    severity = ?, last_mailed_at = CASE WHEN ? THEN ? ELSE last_mailed_at END
		WHERE id = ?`,
		nowS, in.Title, in.Body, in.Link, in.Severity, remail, nowS, id); err != nil {
		return NotifyOutcome{}, fmt.Errorf("merging notification: %w", err)
	}

	if remail {
		if _, err := tx.ExecContext(ctx, `
			UPDATE notification_recipients
			SET read_at = NULL, email_state = 'pending', email_attempts = 0,
			    next_attempt_at = ?, email_error = ''
			WHERE notification_id = ?`, nowS, id); err != nil {
			return NotifyOutcome{}, fmt.Errorf("re-queueing notification e-mail: %w", err)
		}
	}

	return NotifyOutcome{ID: id, Mailed: remail}, nil
}

func nullIf(ok bool, v string) any {
	if !ok {
		return nil
	}

	return v
}

// OpenNotificationKeys lists the dedupe keys of notifications that are still
// open, so a restarted process knows what it had raised.
func (s *Store) OpenNotificationKeys(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT dedupe_key FROM notifications WHERE resolved_at IS NULL AND dedupe_key <> ''`)
	if err != nil {
		return nil, fmt.Errorf("listing open notifications: %w", err)
	}
	defer rows.Close()

	var out []string

	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scanning an open notification: %w", err)
		}

		out = append(out, key)
	}

	return out, rows.Err()
}

// ResolveNotifications closes every open notification with this dedupe key.
// It reports how many were open.
func (s *Store) ResolveNotifications(ctx context.Context, dedupeKey string, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET resolved_at = ? WHERE dedupe_key = ? AND resolved_at IS NULL`,
		now.UTC().Format(timeFormat), dedupeKey)
	if err != nil {
		return 0, fmt.Errorf("resolving notification: %w", err)
	}

	return res.RowsAffected()
}

// UserNotification is one notification as one recipient sees it.
type UserNotification struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Severity    string     `json:"severity"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Link        string     `json:"link"`
	Occurrences int        `json:"occurrences"`
	FirstSeen   time.Time  `json:"firstSeen"`
	LastSeen    time.Time  `json:"lastSeen"`
	CreatedAt   time.Time  `json:"createdAt"`
	ResolvedAt  *time.Time `json:"resolvedAt,omitempty"`
	ReadAt      *time.Time `json:"readAt,omitempty"`
	EmailState  string     `json:"emailState"`
	EmailError  string     `json:"emailError,omitempty"`
}

// NotificationFilter narrows a recipient's list. Zero values mean no filter.
type NotificationFilter struct {
	// Unread keeps only what needs attention: unread and not resolved, the
	// same set UnreadNotifications counts for the bell.
	Unread   bool
	Severity string
	// Before pages backwards: only notifications with a smaller id.
	Before int64
	Limit  int
}

// ListNotifications returns a recipient's notifications, newest first.
func (s *Store) ListNotifications(ctx context.Context, userID int64, f NotificationFilter) ([]UserNotification, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT n.id, n.kind, n.severity, n.title, n.body, n.link, n.occurrences,
		       n.first_seen, n.last_seen, n.created_at, n.resolved_at,
		       r.read_at, r.email_state, r.email_error
		FROM notification_recipients r
		JOIN notifications n ON n.id = r.notification_id
		WHERE r.user_id = ?
		  AND (? = 0 OR (r.read_at IS NULL AND n.resolved_at IS NULL))
		  AND (? = '' OR n.severity = ?)
		  AND (? = 0 OR n.id < ?)
		ORDER BY n.id DESC
		LIMIT ?`,
		userID, f.Unread, f.Severity, f.Severity, f.Before, f.Before, f.Limit)
	if err != nil {
		return nil, fmt.Errorf("listing notifications: %w", err)
	}
	defer rows.Close()

	out := []UserNotification{}

	for rows.Next() {
		var n UserNotification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Severity, &n.Title, &n.Body, &n.Link, &n.Occurrences,
			intoTime(&n.FirstSeen), intoTime(&n.LastSeen), intoTime(&n.CreatedAt), intoNullTime(&n.ResolvedAt),
			intoNullTime(&n.ReadAt), &n.EmailState, &n.EmailError); err != nil {
			return nil, fmt.Errorf("scanning notification: %w", err)
		}

		out = append(out, n)
	}

	return out, rows.Err()
}

// UnreadNotifications counts a recipient's unread notifications, and how many
// of them are critical. A resolved notification is not counted: the condition
// it reported is over, so it must not keep the bell lit or red. It stays in
// the list, marked resolved.
func (s *Store) UnreadNotifications(ctx context.Context, userID int64) (total, critical int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT count(*), coalesce(sum(n.severity = 'critical'), 0)
		FROM notification_recipients r
		JOIN notifications n ON n.id = r.notification_id
		WHERE r.user_id = ? AND r.read_at IS NULL AND n.resolved_at IS NULL`, userID).Scan(&total, &critical)
	if err != nil {
		return 0, 0, fmt.Errorf("counting notifications: %w", err)
	}

	return total, critical, nil
}

// MarkNotificationRead marks one of the recipient's own notifications read.
// It reports false when the recipient has no such notification.
func (s *Store) MarkNotificationRead(ctx context.Context, userID, id int64, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE notification_recipients SET read_at = coalesce(read_at, ?)
		WHERE user_id = ? AND notification_id = ?`,
		now.UTC().Format(timeFormat), userID, id)
	if err != nil {
		return false, fmt.Errorf("marking notification read: %w", err)
	}

	n, err := res.RowsAffected()

	return n > 0, err
}

// MarkAllNotificationsRead marks every one of the recipient's notifications
// read and reports how many were unread.
func (s *Store) MarkAllNotificationsRead(ctx context.Context, userID int64, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE notification_recipients SET read_at = ? WHERE user_id = ? AND read_at IS NULL`,
		now.UTC().Format(timeFormat), userID)
	if err != nil {
		return 0, fmt.Errorf("marking notifications read: %w", err)
	}

	return res.RowsAffected()
}

// PendingEmail is one notification e-mail due to one recipient, with what the
// sender needs to apply that recipient's preferences at send time.
type PendingEmail struct {
	NotificationID int64
	Kind           string
	Severity       string
	Title          string
	Body           string
	Occurrences    int
	FirstSeen      time.Time
	LastSeen       time.Time
	Attempts       int
	User           User
	// KindEmail is the recipient's own choice for this kind, read at send
	// time; nil means their severity switch decides.
	KindEmail *bool
}

// DueEmails returns pending e-mails whose next attempt is due.
func (s *Store) DueEmails(ctx context.Context, now time.Time, limit int) ([]PendingEmail, error) {
	if limit <= 0 {
		limit = 100
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT n.id, n.kind, n.severity, n.title, n.body, n.occurrences, n.first_seen, n.last_seen,
		       r.email_attempts, r.user_id
		FROM notification_recipients r
		JOIN notifications n ON n.id = r.notification_id
		WHERE r.email_state = 'pending' AND (r.next_attempt_at IS NULL OR r.next_attempt_at <= ?)
		ORDER BY r.next_attempt_at, n.id
		LIMIT ?`, now.UTC().Format(timeFormat), limit)
	if err != nil {
		return nil, fmt.Errorf("listing due e-mails: %w", err)
	}

	var (
		out []PendingEmail
		ids []int64
	)

	for rows.Next() {
		var (
			p   PendingEmail
			uid int64
		)
		if err := rows.Scan(&p.NotificationID, &p.Kind, &p.Severity, &p.Title, &p.Body, &p.Occurrences,
			intoTime(&p.FirstSeen), intoTime(&p.LastSeen), &p.Attempts, &uid); err != nil {
			rows.Close()

			return nil, fmt.Errorf("scanning due e-mail: %w", err)
		}

		out = append(out, p)
		ids = append(ids, uid)
	}

	if err := rows.Err(); err != nil {
		rows.Close()

		return nil, err
	}

	rows.Close()

	// One connection: the user lookups run after the rows are closed.
	for i, uid := range ids {
		u, err := s.UserByID(ctx, uid)
		if err != nil {
			return nil, err
		}

		out[i].User = u

		if out[i].KindEmail, err = s.KindEmailOverride(ctx, uid, out[i].Kind); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// MarkEmailSent records a delivered e-mail.
func (s *Store) MarkEmailSent(ctx context.Context, notificationID, userID int64, now time.Time) error {
	return s.execOne(ctx, `
		UPDATE notification_recipients
		SET email_state = 'sent', emailed_at = ?, email_error = '', next_attempt_at = NULL,
		    email_attempts = email_attempts + 1
		WHERE notification_id = ? AND user_id = ?`,
		now.UTC().Format(timeFormat), notificationID, userID)
}

// MarkEmailSkipped records that no e-mail goes to this recipient, and why
// (their preference, no deliverable address). The reason is not an error.
func (s *Store) MarkEmailSkipped(ctx context.Context, notificationID, userID int64, reason string) error {
	return s.execOne(ctx, `
		UPDATE notification_recipients
		SET email_state = 'skipped', email_error = ?, next_attempt_at = NULL
		WHERE notification_id = ? AND user_id = ?`,
		reason, notificationID, userID)
}

// MarkEmailFailed records a failed attempt. With a next attempt time it stays
// pending for a retry; without one it has given up.
func (s *Store) MarkEmailFailed(ctx context.Context, notificationID, userID int64, errText string, next *time.Time) error {
	state, nextS := EmailFailed, any(nil)
	if next != nil {
		state, nextS = EmailPending, next.UTC().Format(timeFormat)
	}

	return s.execOne(ctx, `
		UPDATE notification_recipients
		SET email_state = ?, email_error = ?, next_attempt_at = ?, email_attempts = email_attempts + 1
		WHERE notification_id = ? AND user_id = ?`,
		state, errText, nextS, notificationID, userID)
}

// PurgeNotifications deletes old notifications: info ones older than infoAge
// that every recipient has read, and anything older than keepAge.
func (s *Store) PurgeNotifications(ctx context.Context, now time.Time, infoAge, keepAge time.Duration) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM notifications
		WHERE last_seen < ?
		   OR (severity = 'info' AND last_seen < ? AND NOT EXISTS (
		         SELECT 1 FROM notification_recipients r
		         WHERE r.notification_id = notifications.id AND r.read_at IS NULL))`,
		now.Add(-keepAge).UTC().Format(timeFormat), now.Add(-infoAge).UTC().Format(timeFormat))
	if err != nil {
		return 0, fmt.Errorf("purging notifications: %w", err)
	}

	return res.RowsAffected()
}

// NotifyState reads a remembered fact; ok is false when there is none.
func (s *Store) NotifyState(ctx context.Context, key string) (string, bool, error) {
	var v string

	err := s.db.QueryRowContext(ctx, `SELECT value FROM notify_state WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading notify state: %w", err)
	}

	return v, true, nil
}

// SetNotifyState remembers a fact.
func (s *Store) SetNotifyState(ctx context.Context, key, value string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO notify_state (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, now.UTC().Format(timeFormat))
	if err != nil {
		return fmt.Errorf("writing notify state: %w", err)
	}

	return nil
}
