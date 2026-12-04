package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jemang/headboard/internal/store"
)

func admin(t *testing.T, st *store.Store, sub string, role store.Role, admission store.AdmissionState) store.User {
	t.Helper()
	ctx := t.Context()

	u, err := st.UpsertLogin(ctx, identity("https://idp.example", sub, sub+"@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if u, err = st.SetRole(ctx, u.ID, role); err != nil {
		t.Fatal(err)
	}
	if u, err = st.SetAdmission(ctx, u.ID, admission); err != nil {
		t.Fatal(err)
	}

	return u
}

func event(key string) store.NotificationInput {
	return store.NotificationInput{
		Kind: "test.kind", Severity: store.SeverityImportant, Title: "Something happened", Body: "short",
		Link: "/keys", DedupeKey: key, Email: true,
	}
}

func TestNotificationRecipientsAreASnapshotOfActiveAdmins(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	owner := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)
	adm := admin(t, st, "admin", store.RoleAdmin, store.AdmissionActive)
	member := admin(t, st, "member", store.RoleMember, store.AdmissionActive)
	pending := admin(t, st, "pending", store.RoleAdmin, store.AdmissionPending)

	out, err := st.RecordNotification(ctx, event("k1"), now)
	if err != nil || !out.Created || !out.Mailed {
		t.Fatalf("record: %+v %v", out, err)
	}

	for _, u := range []store.User{owner, adm} {
		list, _ := st.ListNotifications(ctx, u.ID, store.NotificationFilter{})
		if len(list) != 1 || list[0].EmailState != store.EmailPending || list[0].ReadAt != nil {
			t.Errorf("%s: %+v", u.Email, list)
		}
	}
	for _, u := range []store.User{member, pending} {
		if list, _ := st.ListNotifications(ctx, u.ID, store.NotificationFilter{}); len(list) != 0 {
			t.Errorf("%s sees %d notifications", u.Email, len(list))
		}
	}

	// a later admin does not inherit it
	late := admin(t, st, "late", store.RoleAdmin, store.AdmissionActive)
	if list, _ := st.ListNotifications(ctx, late.ID, store.NotificationFilter{}); len(list) != 0 {
		t.Errorf("a later admin got an old notification")
	}
}

func TestNotificationMergesWhileOpenAndRemailsAfterCooldown(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	owner := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)

	in := event("login:1.2.3.4")
	in.Remail = time.Hour

	first, _ := st.RecordNotification(ctx, in, now)
	if _, err := st.MarkNotificationRead(ctx, owner.ID, first.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkEmailSent(ctx, first.ID, owner.ID, now); err != nil {
		t.Fatal(err)
	}

	// within the cooldown: counted, stays read, no new mail
	second, _ := st.RecordNotification(ctx, in, now.Add(10*time.Minute))
	if second.ID != first.ID || second.Created || second.Mailed {
		t.Fatalf("second = %+v", second)
	}
	list, _ := st.ListNotifications(ctx, owner.ID, store.NotificationFilter{})
	if len(list) != 1 || list[0].Occurrences != 2 || list[0].ReadAt == nil || list[0].EmailState != store.EmailSent {
		t.Fatalf("after merge: %+v", list)
	}

	// after the cooldown: unread again and mailed again
	third, _ := st.RecordNotification(ctx, in, now.Add(2*time.Hour))
	if third.ID != first.ID || !third.Mailed {
		t.Fatalf("third = %+v", third)
	}
	list, _ = st.ListNotifications(ctx, owner.ID, store.NotificationFilter{Unread: true})
	if len(list) != 1 || list[0].Occurrences != 3 || list[0].EmailState != store.EmailPending {
		t.Fatalf("after cooldown: %+v", list)
	}
	if !list[0].FirstSeen.Equal(now) || !list[0].LastSeen.Equal(now.Add(2*time.Hour)) {
		t.Errorf("seen = %s .. %s", list[0].FirstSeen, list[0].LastSeen)
	}

	// resolved: the next event opens a new notification
	if n, _ := st.ResolveNotifications(ctx, in.DedupeKey, now.Add(3*time.Hour)); n != 1 {
		t.Errorf("resolved %d", n)
	}
	fourth, _ := st.RecordNotification(ctx, in, now.Add(4*time.Hour))
	if !fourth.Created || fourth.ID == first.ID {
		t.Errorf("fourth = %+v", fourth)
	}
}

func TestNotificationWindowEndsTheMerge(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)

	in := event("w")
	in.Window = 30 * time.Minute
	a, _ := st.RecordNotification(ctx, in, now)
	b, _ := st.RecordNotification(ctx, in, now.Add(20*time.Minute))
	c, _ := st.RecordNotification(ctx, in, now.Add(time.Hour+time.Minute))
	if a.ID != b.ID || c.ID == a.ID || !c.Created {
		t.Errorf("a=%+v b=%+v c=%+v", a, b, c)
	}
}

func TestOwnActionIsReadAndNotMailedUnlessCritical(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	actor := admin(t, st, "actor", store.RoleOwner, store.AdmissionActive)
	other := admin(t, st, "other", store.RoleAdmin, store.AdmissionActive)

	in := event("policy")
	in.ActorUserID = &actor.ID
	if _, err := st.RecordNotification(ctx, in, now); err != nil {
		t.Fatal(err)
	}

	mine, _ := st.ListNotifications(ctx, actor.ID, store.NotificationFilter{})
	theirs, _ := st.ListNotifications(ctx, other.ID, store.NotificationFilter{})
	if len(mine) != 1 || mine[0].ReadAt == nil || mine[0].EmailState != store.EmailNone {
		t.Errorf("actor: %+v", mine)
	}
	if len(theirs) != 1 || theirs[0].ReadAt != nil || theirs[0].EmailState != store.EmailPending {
		t.Errorf("other: %+v", theirs)
	}

	crit := event("locked")
	crit.Severity = store.SeverityCritical
	crit.ActorUserID = &actor.ID
	if _, err := st.RecordNotification(ctx, crit, now); err != nil {
		t.Fatal(err)
	}
	mine, _ = st.ListNotifications(ctx, actor.ID, store.NotificationFilter{Severity: store.SeverityCritical})
	if len(mine) != 1 || mine[0].ReadAt != nil || mine[0].EmailState != store.EmailPending {
		t.Errorf("critical for the actor: %+v", mine)
	}
}

func TestHourlyCapFoldsIntoOneOverflowNotification(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	owner := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)

	for i := range 5 {
		in := event("device:" + string(rune('a'+i)))
		in.HourlyCap = 3
		out, err := st.RecordNotification(ctx, in, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if want := i >= 3; out.Overflow != want || (want && out.Mailed) {
			t.Errorf("event %d: %+v", i, out)
		}
	}

	list, _ := st.ListNotifications(ctx, owner.ID, store.NotificationFilter{})
	if len(list) != 4 || list[0].Occurrences != 2 || list[0].EmailState != store.EmailNone {
		t.Errorf("list = %+v", list)
	}

	total, _, _ := st.UnreadNotifications(ctx, owner.ID)
	if total != 4 {
		t.Errorf("unread = %d", total)
	}
}

func TestReadStateIsPerRecipient(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := admin(t, st, "a", store.RoleOwner, store.AdmissionActive)
	b := admin(t, st, "b", store.RoleAdmin, store.AdmissionActive)

	crit := event("c")
	crit.Severity = store.SeverityCritical
	first, _ := st.RecordNotification(ctx, crit, now)
	st.RecordNotification(ctx, event("d"), now)

	if ok, _ := st.MarkNotificationRead(ctx, a.ID, first.ID, now); !ok {
		t.Fatal("not marked")
	}
	if total, critical, _ := st.UnreadNotifications(ctx, a.ID); total != 1 || critical != 0 {
		t.Errorf("a unread = %d/%d", total, critical)
	}
	if total, critical, _ := st.UnreadNotifications(ctx, b.ID); total != 2 || critical != 1 {
		t.Errorf("b unread = %d/%d", total, critical)
	}

	// b cannot mark a notification of someone else's: it is not theirs
	outsider := admin(t, st, "outsider", store.RoleMember, store.AdmissionActive)
	if ok, _ := st.MarkNotificationRead(ctx, outsider.ID, first.ID, now); ok {
		t.Error("marked a notification the account never got")
	}

	if n, _ := st.MarkAllNotificationsRead(ctx, b.ID, now); n != 2 {
		t.Errorf("mark all = %d", n)
	}
	if total, _, _ := st.UnreadNotifications(ctx, a.ID); total != 1 {
		t.Errorf("mark all touched another recipient")
	}
}

func TestEmailQueueRetryAndGiveUp(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	owner := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)
	out, _ := st.RecordNotification(ctx, event("m"), now)

	due, err := st.DueEmails(ctx, now, 10)
	if err != nil || len(due) != 1 || due[0].User.ID != owner.ID || due[0].Title != "Something happened" {
		t.Fatalf("due = %+v %v", due, err)
	}

	next := now.Add(5 * time.Minute)
	if err := st.MarkEmailFailed(ctx, out.ID, owner.ID, "connection refused", &next); err != nil {
		t.Fatal(err)
	}
	if due, _ = st.DueEmails(ctx, now.Add(time.Minute), 10); len(due) != 0 {
		t.Errorf("retried before its time")
	}
	if due, _ = st.DueEmails(ctx, next, 10); len(due) != 1 || due[0].Attempts != 1 {
		t.Errorf("retry not due: %+v", due)
	}

	if err := st.MarkEmailFailed(ctx, out.ID, owner.ID, "connection refused", nil); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListNotifications(ctx, owner.ID, store.NotificationFilter{})
	if list[0].EmailState != store.EmailFailed || list[0].EmailError != "connection refused" {
		t.Errorf("gave up: %+v", list[0])
	}
}

func TestPurgeKeepsUnreadInfoAndImportantForLonger(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := old.Add(100 * 24 * time.Hour)
	owner := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)

	readInfo := event("read-info")
	readInfo.Severity = store.SeverityInfo
	r, _ := st.RecordNotification(ctx, readInfo, old)
	st.MarkNotificationRead(ctx, owner.ID, r.ID, old)

	unreadInfo := event("unread-info")
	unreadInfo.Severity = store.SeverityInfo
	st.RecordNotification(ctx, unreadInfo, old)
	st.RecordNotification(ctx, event("important"), old)

	n, err := st.PurgeNotifications(ctx, now, 90*24*time.Hour, 365*24*time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if n, _ = st.PurgeNotifications(ctx, old.Add(366*24*time.Hour), 90*24*time.Hour, 365*24*time.Hour); n != 2 {
		t.Errorf("after a year purged %d", n)
	}
}

func TestNotifyPrefsAndState(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	u := admin(t, st, "owner", store.RoleOwner, store.AdmissionActive)

	if !u.EmailCritical || !u.EmailImportant || u.EmailInfo {
		t.Errorf("defaults = %+v", u)
	}
	u, err := st.SetNotifyPrefs(ctx, u.ID, store.NotifyPrefs{Email: " pager@example.net ", Critical: true, Info: true})
	if err != nil || u.NotifyEmail != "pager@example.net" || u.EmailImportant || !u.EmailInfo {
		t.Errorf("prefs = %+v %v", u, err)
	}

	if _, ok, _ := st.NotifyState(ctx, "k"); ok {
		t.Error("state before set")
	}
	st.SetNotifyState(ctx, "k", "v1", time.Now())
	st.SetNotifyState(ctx, "k", "v2", time.Now())
	if v, ok, _ := st.NotifyState(ctx, "k"); !ok || v != "v2" {
		t.Errorf("state = %q %v", v, ok)
	}
}

func TestAuditObserverSeesEveryEntry(t *testing.T) {
	st := openStore(t)
	var got []string
	st.OnAudit(func(e store.AuditEntry) { got = append(got, e.Action) })
	st.Audit(t.Context(), store.AuditEntry{ActorLabel: "x", Action: "policy.save", TargetType: "policy"})
	st.OnAudit(nil)
	st.Audit(t.Context(), store.AuditEntry{ActorLabel: "x", Action: "device.delete", TargetType: "device"})
	if len(got) != 1 || got[0] != "policy.save" {
		t.Errorf("observed %q", got)
	}
}

// Migration 0010 carries the key-expiry opt-out over: whoever opted out gets
// no notification e-mail.
func TestMigrationKeepsTheKeyReminderOptOut(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hb.db")

	// build a database at migration 0009 with one opted-out admin
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	u := admin(t, st, "out", store.RoleOwner, store.AdmissionActive)
	keep := admin(t, st, "in", store.RoleAdmin, store.AdmissionActive)
	st.Close()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE name = '0010_notifications.sql'`,
		`DROP TABLE notify_state`, `DROP TABLE notification_recipients`, `DROP TABLE notifications`,
		`ALTER TABLE users DROP COLUMN email_critical`, `ALTER TABLE users DROP COLUMN email_important`,
		`ALTER TABLE users DROP COLUMN email_info`,
		`ALTER TABLE users ADD COLUMN key_reminder_opt_out INTEGER NOT NULL DEFAULT 0`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET key_reminder_opt_out = 1 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	db.Close()

	st, err = store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	got, _ := st.UserByID(ctx, u.ID)
	if got.EmailCritical || got.EmailImportant || got.EmailInfo {
		t.Errorf("opted-out admin now gets e-mail: %+v", got)
	}
	if got, _ = st.UserByID(ctx, keep.ID); !got.EmailCritical || !got.EmailImportant {
		t.Errorf("others lost their e-mail: %+v", got)
	}
}

// A resolved notification stops counting toward the bell (and its red
// state) and leaves the Unread filter, but stays in the full list.
func TestResolvedNotificationIsNotUnread(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := admin(t, st, "a", store.RoleOwner, store.AdmissionActive)

	crit := event("down")
	crit.Severity = store.SeverityCritical
	st.RecordNotification(ctx, crit, now)
	st.RecordNotification(ctx, event("other"), now)

	if total, critical, _ := st.UnreadNotifications(ctx, a.ID); total != 2 || critical != 1 {
		t.Fatalf("before resolve = %d/%d", total, critical)
	}

	if n, _ := st.ResolveNotifications(ctx, "down", now.Add(time.Minute)); n != 1 {
		t.Fatalf("resolved %d", n)
	}

	if total, critical, _ := st.UnreadNotifications(ctx, a.ID); total != 1 || critical != 0 {
		t.Errorf("after resolve = %d/%d, want 1/0", total, critical)
	}

	unread, _ := st.ListNotifications(ctx, a.ID, store.NotificationFilter{Unread: true})
	if len(unread) != 1 || unread[0].ResolvedAt != nil {
		t.Errorf("unread filter = %+v, want only the open one", unread)
	}

	all, _ := st.ListNotifications(ctx, a.ID, store.NotificationFilter{})
	resolved := 0
	for _, n := range all {
		if n.ResolvedAt != nil {
			resolved++
		}
	}
	if len(all) != 2 || resolved != 1 {
		t.Errorf("all = %d with %d resolved, want 2 with 1", len(all), resolved)
	}
}
