package store

import (
	"path/filepath"
	"testing"
	"time"
)

// A day is the reader's day: 23:30 UTC on the 1st is already the 2nd at
// UTC+8, and each record is counted in exactly one of the three series.
func TestAuditDailyCountsPerLocalDay(t *testing.T) {
	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "headboard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx := t.Context()

	at := func(s string) string { return s }
	for _, r := range []struct{ action, when string }{
		{"device.rename", at("2026-12-01T10:00:00Z")},
		{"auth.login", at("2026-12-01T10:05:00Z")},
		{"auth.login_failed", at("2026-12-01T23:30:00Z")}, // the 2nd at UTC+8
		{"policy.update", at("2026-12-02T03:00:00Z")},
		{"sudo.start", at("2026-12-02T03:01:00Z")},    // a sign-in family event that is none of the three
		{"device.delete", at("2026-11-20T00:00:00Z")}, // before the window
	} {
		if _, err := st.db.ExecContext(ctx,
			`INSERT INTO audit_log (actor_label, action, target_type, created_at) VALUES ('a@example.com', ?, 'x', ?)`, r.action, r.when); err != nil {
			t.Fatal(err)
		}
	}

	since := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC) // midnight 1 Dec at UTC+8
	got, err := st.AuditDaily(ctx, since, 480)
	if err != nil {
		t.Fatal(err)
	}
	want := []AuditDay{
		{Day: "2026-12-01", Changes: 1, SignIns: 1},
		{Day: "2026-12-02", Changes: 1, FailedSignIns: 1},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("UTC+8: got %+v, want %+v", got, want)
	}

	// At UTC the late failure stays on the 1st.
	utc, _ := st.AuditDaily(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 0)
	if len(utc) != 2 || utc[0].FailedSignIns != 1 || utc[1].FailedSignIns != 0 {
		t.Errorf("UTC: got %+v", utc)
	}
}
