package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// AuditEntry is one recorded mutation. Headscale keeps no history of its own,
// so this is the only place that can answer "who tagged that node".
type AuditEntry struct {
	ID          int64           `json:"id"`
	ActorUserID *int64          `json:"actorUserId,omitempty"`
	ActorLabel  string          `json:"actorLabel"`
	Action      string          `json:"action"`
	TargetType  string          `json:"targetType"`
	TargetID    string          `json:"targetId,omitempty"`
	TargetLabel string          `json:"targetLabel,omitempty"`
	Before      json.RawMessage `json:"before,omitempty"`
	After       json.RawMessage `json:"after,omitempty"`
	IP          string          `json:"ip,omitempty"`
	// UserAgent is the caller's User-Agent header, as sent; empty for the
	// CLI, agents and rows older than the column.
	UserAgent string    `json:"userAgent,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// Audit records a mutation.
func (s *Store) Audit(ctx context.Context, e AuditEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_log (actor_user_id, actor_label, action, target_type,
		                       target_id, target_label, before, after, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ActorUserID, e.ActorLabel, e.Action, e.TargetType, e.TargetID, e.TargetLabel,
		nullJSON(e.Before), nullJSON(e.After), e.IP, e.UserAgent,
	)
	if err != nil {
		return fmt.Errorf("writing audit entry: %w", err)
	}

	if hook := s.onAudit.Load(); hook != nil {
		if e.CreatedAt.IsZero() {
			e.CreatedAt = time.Now().UTC()
		}
		(*hook)(e)
	}

	return nil
}

// OnAudit registers fn to see every audit entry after it is written. Only one
// observer is kept; nil removes it. fn runs on the writer's goroutine and must
// not block.
func (s *Store) OnAudit(fn func(AuditEntry)) {
	if fn == nil {
		s.onAudit.Store(nil)

		return
	}

	s.onAudit.Store(&fn)
}

// AuditFilter narrows a log query. Zero values mean "no constraint".
type AuditFilter struct {
	Action     string
	TargetType string
	TargetID   string
	// Prefixes keeps actions starting with any of these ("apikey."), so one
	// category can span several action families.
	Prefixes []string
	// Actor matches actor_label exactly: an email, "cli" or "agent:<name>".
	Actor string
	// Search keeps rows whose actor, action, target label, address or
	// browser contains this text. Case-insensitive for ASCII and literal: % and _ match themselves.
	Search string
	// MaskFailedSignIns is for a caller who sees the address of a failed
	// sign-in masked: Actor and Search then never match that address, or a
	// hit would confirm what the mask hides.
	MaskFailedSignIns bool
	Limit             int
	Before            int64
}

// likeContains is s as a LIKE pattern for "contains s", for use with ESCAPE '\'.
func likeContains(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
}

// ListAudit returns entries newest first, keyset-paginated on id.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}

	// The prefixes come from a fixed server-side list, but they are still
	// bound, never spliced; only the count of placeholders is built here.
	masked := 0
	if f.MaskFailedSignIns {
		masked = 1
	}
	like := likeContains(f.Search)
	prefixes, args := "", []any{
		f.Action, f.Action, f.TargetType, f.TargetType,
		f.TargetID, f.TargetID, f.Actor, f.Actor, masked,
		f.Search, like, like, like, like, like, masked,
		f.Before, f.Before,
	}
	if len(f.Prefixes) > 0 {
		parts := make([]string, len(f.Prefixes))
		for i, p := range f.Prefixes {
			parts[i] = "substr(action, 1, length(?)) = ?"
			args = append(args, p, p)
		}
		prefixes = " AND (" + strings.Join(parts, " OR ") + ")"
	}
	args = append(args, f.Limit)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, actor_user_id, actor_label, action, target_type, target_id,
		       target_label, before, after, ip, user_agent, created_at
		FROM audit_log
		WHERE (? = '' OR action = ?)
		  AND (? = '' OR target_type = ?)
		  AND (? = '' OR target_id = ?)
		  AND (? = '' OR (actor_label = ? AND (? = 0 OR action <> 'auth.login_failed')))
		  AND (? = '' OR action LIKE ? ESCAPE '\'
		       OR target_label LIKE ? ESCAPE '\'
		       OR ip LIKE ? ESCAPE '\'
		       OR user_agent LIKE ? ESCAPE '\'
		       OR (actor_label LIKE ? ESCAPE '\' AND (? = 0 OR action <> 'auth.login_failed')))
		  AND (? = 0 OR id < ?)`+prefixes+`
		ORDER BY id DESC
		LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("listing audit log: %w", err)
	}
	defer rows.Close()

	var out []AuditEntry

	for rows.Next() {
		var e AuditEntry

		if err := rows.Scan(&e.ID, &e.ActorUserID, &e.ActorLabel, &e.Action,
			&e.TargetType, &e.TargetID, &e.TargetLabel, intoJSON(&e.Before), intoJSON(&e.After),
			&e.IP, &e.UserAgent, intoTime(&e.CreatedAt)); err != nil {
			return nil, fmt.Errorf("scanning audit entry: %w", err)
		}

		out = append(out, e)
	}

	return out, rows.Err()
}

// AuditDay is one local day of the log, counted three ways for the
// dashboard's activity chart.
type AuditDay struct {
	// Day is the local date, YYYY-MM-DD.
	Day string `json:"day"`
	// Changes are records outside the sign-in families: devices, policy,
	// people, keys, SSH access and settings.
	Changes int `json:"changes"`
	SignIns int `json:"signIns"`
	// FailedSignIns are refused sign-in attempts.
	FailedSignIns int `json:"failedSignIns"`
}

// AuditDaily counts the log per local day from since on. offsetMinutes is the
// reader's distance from UTC (480 for UTC+8), so a day is their day and not
// the server's. Days with nothing recorded are left out.
func (s *Store) AuditDaily(ctx context.Context, since time.Time, offsetMinutes int) ([]AuditDay, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT date(created_at, ?) AS day,
		       SUM(CASE WHEN action NOT LIKE 'auth.%' AND action NOT LIKE 'sudo.%' AND action NOT LIKE 'passkey.%' THEN 1 ELSE 0 END),
		       SUM(CASE WHEN action = 'auth.login' THEN 1 ELSE 0 END),
		       SUM(CASE WHEN action = 'auth.login_failed' THEN 1 ELSE 0 END)
		FROM audit_log
		WHERE created_at >= ?
		GROUP BY day
		ORDER BY day`,
		fmt.Sprintf("%+d minutes", offsetMinutes), since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, fmt.Errorf("counting the audit log per day: %w", err)
	}
	defer rows.Close()

	out := []AuditDay{}

	for rows.Next() {
		var d AuditDay
		if err := rows.Scan(&d.Day, &d.Changes, &d.SignIns, &d.FailedSignIns); err != nil {
			return nil, fmt.Errorf("scanning an audit day: %w", err)
		}

		out = append(out, d)
	}

	return out, rows.Err()
}

// PolicyRevision is one accepted version of the ACL document.
type PolicyRevision struct {
	ID           int64     `json:"id"`
	SHA256       string    `json:"sha256"`
	Body         string    `json:"body,omitempty"`
	AuthorUserID *int64    `json:"authorUserId,omitempty"`
	Note         string    `json:"note,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// SavePolicyRevision snapshots a policy document.
func (s *Store) SavePolicyRevision(ctx context.Context, rev PolicyRevision) (PolicyRevision, error) {
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO policy_revisions (sha256, body, author_user_id, note)
		VALUES (?, ?, ?, ?)
		RETURNING id, sha256, body, author_user_id, note, created_at`,
		rev.SHA256, rev.Body, rev.AuthorUserID, rev.Note)

	var out PolicyRevision

	err := row.Scan(&out.ID, &out.SHA256, &out.Body, &out.AuthorUserID, &out.Note,
		intoTime(&out.CreatedAt))
	if err != nil {
		return PolicyRevision{}, fmt.Errorf("saving policy revision: %w", err)
	}

	return out, nil
}

// ListPolicyRevisions returns the history, newest first, without bodies.
func (s *Store) ListPolicyRevisions(ctx context.Context, limit int) ([]PolicyRevision, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, sha256, author_user_id, note, created_at
		FROM policy_revisions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing policy revisions: %w", err)
	}
	defer rows.Close()

	var out []PolicyRevision

	for rows.Next() {
		var r PolicyRevision

		if err := rows.Scan(&r.ID, &r.SHA256, &r.AuthorUserID, &r.Note,
			intoTime(&r.CreatedAt)); err != nil {
			return nil, fmt.Errorf("scanning policy revision: %w", err)
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

// PolicyRevision returns one revision including its body.
func (s *Store) PolicyRevision(ctx context.Context, id int64) (PolicyRevision, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, sha256, body, author_user_id, note, created_at
		FROM policy_revisions WHERE id = ?`, id)

	var r PolicyRevision

	err := row.Scan(&r.ID, &r.SHA256, &r.Body, &r.AuthorUserID, &r.Note,
		intoTime(&r.CreatedAt))

	return r, err
}

// LatestPolicyRevision returns the most recent snapshot, if any.
func (s *Store) LatestPolicyRevision(ctx context.Context) (PolicyRevision, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, sha256, body, author_user_id, note, created_at
		FROM policy_revisions ORDER BY id DESC LIMIT 1`)

	var r PolicyRevision

	err := row.Scan(&r.ID, &r.SHA256, &r.Body, &r.AuthorUserID, &r.Note,
		intoTime(&r.CreatedAt))

	return r, err
}

func nullJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}

	// String rather than []byte: the column is TEXT, and a []byte would be
	// stored as a BLOB, which reads back as base64 through the JSON API.
	return string(raw)
}

// jsonScanner reads a nullable JSON column into a json.RawMessage.
type jsonScanner struct{ dst *json.RawMessage }

func intoJSON(dst *json.RawMessage) jsonScanner { return jsonScanner{dst: dst} }

func (j jsonScanner) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*j.dst = nil
	case []byte:
		*j.dst = json.RawMessage(append([]byte(nil), v...))
	case string:
		*j.dst = json.RawMessage(v)
	default:
		return fmt.Errorf("cannot read %T as json", src)
	}

	return nil
}
