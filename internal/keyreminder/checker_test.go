package keyreminder

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

const ownPrefix = "hbOwnKey12"

type fakeKeys struct {
	keys []hs.APIKey
	err  error
}

func (f *fakeKeys) ListAPIKeys(context.Context) ([]hs.APIKey, error) { return f.keys, f.err }

type fakeNotifier struct {
	got      []notify.Event
	resolved []string
	fail     error
}

func (f *fakeNotifier) Notify(_ context.Context, e notify.Event) (store.NotifyOutcome, error) {
	if f.fail != nil {
		return store.NotifyOutcome{}, f.fail
	}
	f.got = append(f.got, e)
	return store.NotifyOutcome{ID: int64(len(f.got)), Created: true}, nil
}

func (f *fakeNotifier) Resolve(_ context.Context, key string) error {
	f.resolved = append(f.resolved, key)
	return nil
}

func openStore(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func key(prefix string, exp *time.Time) hs.APIKey {
	return hs.APIKey{ID: prefix, Prefix: prefix, Expiration: exp}
}

func at(t time.Time) *time.Time { return &t }

type rig struct {
	clock   time.Time
	keys    *fakeKeys
	notes   *fakeNotifier
	st      *store.Store
	checker *Checker
}

func newRig(t *testing.T, path string, now time.Time) *rig {
	r := &rig{clock: now, keys: &fakeKeys{}, notes: &fakeNotifier{}, st: openStore(t, path)}
	r.checker = &Checker{
		Keys: r.keys, Store: r.st, Notify: r.notes,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:       func() time.Time { return r.clock },
		OwnPrefix: ownPrefix,
	}
	return r
}

func TestCheckerRaisesEachThresholdOnce(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(20 * day)
	r := newRig(t, filepath.Join(t.TempDir(), "hb.db"), now)
	r.keys.keys = []hs.APIKey{key(ownPrefix, &exp)}

	for _, offset := range []time.Duration{0, 6 * day, 6*day + time.Hour, 13 * day, 17 * day, 19 * day, 19*day + time.Hour, 20 * day, 21 * day} {
		r.clock = now.Add(offset)
		r.checker.Check(t.Context())
	}

	if len(r.notes.got) != 5 {
		t.Fatalf("notifications = %d %+v, want 14d, 7d, 3d, 1d, expired once each", len(r.notes.got), r.notes.got)
	}
	wants := []struct{ title, severity string }{
		{"expires in 14 days", notify.Important},
		{"expires in 7 days", notify.Important},
		{"expires in 3 days", notify.Critical},
		{"expires in 1 day", notify.Critical},
		{"has expired", notify.Critical},
	}
	for i, w := range wants {
		e := r.notes.got[i]
		if !strings.Contains(e.Title, w.title) || e.Severity != w.severity || e.Kind != Kind || e.Link != "/keys#apikeys" {
			t.Errorf("notification %d = %+v, want %q %s", i, e, w.title, w.severity)
		}
	}

	e := r.notes.got[0]
	if !strings.Contains(e.Title, "Headboard's own") || !strings.Contains(e.Body, ownPrefix) || !strings.Contains(e.Body, "HEADSCALE_API_KEY") {
		t.Errorf("first = %+v", e)
	}

	// raising the 7-day reminder closes the 14-day one
	if len(r.notes.resolved) == 0 || r.notes.resolved[0] != DedupeKey(ownPrefix, exp, Threshold14d) {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
}

func TestCheckerRestartNeitherRepeatsNorSkips(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(10 * day)
	path := filepath.Join(t.TempDir(), "hb.db")

	first := newRig(t, path, now)
	first.keys.keys = []hs.APIKey{key(ownPrefix, &exp)}
	first.checker.Check(t.Context())
	if len(first.notes.got) != 1 {
		t.Fatalf("first run = %d", len(first.notes.got))
	}
	first.st.Close()

	// a fresh process on the same database, an hour later
	second := newRig(t, path, now.Add(time.Hour))
	second.keys.keys = first.keys.keys
	second.checker.Check(t.Context())
	if len(second.notes.got) != 0 {
		t.Errorf("restart repeated the 14d reminder")
	}

	second.clock = exp.Add(-7 * day)
	second.checker.Check(t.Context())
	if len(second.notes.got) != 1 || !strings.Contains(second.notes.got[0].Title, "7 day") {
		t.Errorf("restart skipped the 7d reminder: %+v", second.notes.got)
	}
}

func TestCheckerNewKeyResetsTheSchedule(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := newRig(t, filepath.Join(t.TempDir(), "hb.db"), now)
	r.keys.keys = []hs.APIKey{key(ownPrefix, at(now.Add(2*day)))}
	r.checker.Check(t.Context())

	// replaced: Headboard restarted with a new key, new prefix and expiry
	r.checker.OwnPrefix = "hbNewKey99"
	r.keys.keys = []hs.APIKey{key(ownPrefix, at(now.Add(2*day))), key("hbNewKey99", at(now.Add(13*day)))}
	r.checker.Check(t.Context())

	if len(r.notes.got) != 2 || !strings.Contains(r.notes.got[1].Body, "hbNewKey99") || !strings.Contains(r.notes.got[1].Title, "13 day") {
		t.Errorf("notifications = %+v", r.notes.got)
	}

	// the same key extended gets a new expiration: its schedule starts again
	r.keys.keys = []hs.APIKey{key("hbNewKey99", at(now.Add(12*day)))}
	r.checker.Check(t.Context())
	if len(r.notes.got) != 3 {
		t.Errorf("extended key not re-armed: %d", len(r.notes.got))
	}
}

func TestCheckerIgnoresKeysWithoutExpiryAndOtherKeysByDefault(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := newRig(t, filepath.Join(t.TempDir(), "hb.db"), now)
	r.keys.keys = []hs.APIKey{key(ownPrefix, nil), key("otherKey01", at(now.Add(day)))}
	r.checker.Check(t.Context())
	if len(r.notes.got) != 0 {
		t.Errorf("notifications = %+v", r.notes.got)
	}

	r.checker.AllKeys = func() bool { return true }
	r.checker.Check(t.Context())
	if len(r.notes.got) != 1 || !strings.Contains(r.notes.got[0].Title, "otherKey01") || strings.Contains(r.notes.got[0].Title, "own") {
		t.Errorf("with AllKeys = %+v", r.notes.got)
	}
}

func TestCheckerExpiredOwnKeyStillRaisedWhenHeadscaleRefuses(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(10 * day)
	r := newRig(t, filepath.Join(t.TempDir(), "hb.db"), now)
	r.keys.keys = []hs.APIKey{key(ownPrefix, &exp)}
	r.checker.Check(t.Context()) // 14d, and the expiration is remembered

	r.keys.keys, r.keys.err = nil, errors.New("401 Unauthorized")
	r.clock = exp.Add(time.Hour)
	r.checker.Check(t.Context())
	if len(r.notes.got) != 2 || !strings.Contains(r.notes.got[1].Title, "has expired") || r.notes.got[1].Severity != notify.Critical {
		t.Errorf("notifications = %+v", r.notes.got)
	}
}

func TestCheckerFailedRecordIsRetried(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := newRig(t, filepath.Join(t.TempDir(), "hb.db"), now)
	r.keys.keys = []hs.APIKey{key(ownPrefix, at(now.Add(5*day)))}

	var logs strings.Builder
	r.checker.Log = slog.New(slog.NewTextHandler(&logs, nil))
	r.notes.fail = errors.New("database is locked")
	r.checker.Check(t.Context())
	if !strings.Contains(logs.String(), "will retry") {
		t.Errorf("failure not logged: %s", logs.String())
	}

	r.notes.fail = nil
	r.clock = now.Add(time.Hour)
	r.checker.Check(t.Context())
	if len(r.notes.got) != 1 {
		t.Errorf("failed reminder not retried: %d", len(r.notes.got))
	}
}

// End to end with the real notification service: the reminder becomes an
// ordinary notification for every admin.
func TestReminderBecomesANotificationForEveryAdmin(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	st := openStore(t, filepath.Join(t.TempDir(), "hb.db"))
	owner, _ := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "o", Email: "owner@example.com"})

	svc := &notify.Service{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	c := &Checker{
		Keys: &fakeKeys{keys: []hs.APIKey{key(ownPrefix, at(now.Add(2*day)))}}, Store: st, Notify: svc,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }, OwnPrefix: ownPrefix,
	}
	c.Check(t.Context())
	c.Check(t.Context())

	list, err := st.ListNotifications(t.Context(), owner.ID, store.NotificationFilter{})
	if err != nil || len(list) != 1 || list[0].Severity != notify.Critical || list[0].Occurrences != 1 || list[0].Kind != Kind {
		t.Errorf("notifications = %+v %v", list, err)
	}
}
