package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

type fakeMailer struct {
	mu   sync.Mutex
	got  []mailed
	fail error
}

type mailed struct {
	to            []string
	subject, body string
}

func (f *fakeMailer) Send(_ context.Context, to []string, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.got = append(f.got, mailed{to, subject, body})
	return nil
}

type rig struct {
	clock time.Time
	st    *store.Store
	mail  *fakeMailer
	svc   *Service
	logs  *strings.Builder
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	r := &rig{clock: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), st: st, mail: &fakeMailer{}, logs: &strings.Builder{}}
	r.svc = &Service{
		Store: st, Mailer: r.mail, PublicURL: "https://headboard.example",
		Log: slog.New(slog.NewTextHandler(r.logs, nil)),
		Now: func() time.Time { return r.clock },
	}
	return r
}

func (r *rig) admin(t *testing.T, email string, role store.Role) store.User {
	t.Helper()
	u, err := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: email, Email: email})
	if err != nil {
		t.Fatal(err)
	}
	if u, err = r.st.SetRole(t.Context(), u.ID, role); err != nil {
		t.Fatal(err)
	}
	if u, err = r.st.SetAdmission(t.Context(), u.ID, store.AdmissionActive); err != nil {
		t.Fatal(err)
	}
	return u
}

func (r *rig) list(t *testing.T, u store.User) []store.UserNotification {
	t.Helper()
	l, err := r.st.ListNotifications(t.Context(), u.ID, store.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestNotifyMailsEachAdminAtTheirAddress(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	adm := r.admin(t, "admin@headboard.local", store.RoleAdmin)
	if _, err := r.st.SetNotifyPrefs(t.Context(), adm.ID, store.NotifyPrefs{Email: "pager@example.net", Critical: true, Important: true}); err != nil {
		t.Fatal(err)
	}

	out, err := r.svc.Notify(t.Context(), Event{Kind: "x.test", Severity: Critical, Title: "Something broke", Body: "Two lines\nof detail", Link: "/keys"})
	if err != nil || !out.Created || !out.Mailed {
		t.Fatalf("notify: %+v %v", out, err)
	}
	if n := r.svc.Deliver(t.Context()); n != 2 {
		t.Fatalf("delivered %d", n)
	}

	to := map[string]mailed{}
	for _, m := range r.mail.got {
		if len(m.to) != 1 {
			t.Fatalf("one message per recipient, got %q", m.to)
		}
		to[m.to[0]] = m
	}
	m, ok := to["owner@example.com"]
	if !ok || to["pager@example.net"].subject == "" {
		t.Fatalf("recipients = %v", to)
	}
	if m.subject != "[Headboard] Critical: Something broke" ||
		!strings.Contains(m.body, "Severity: Critical") || !strings.Contains(m.body, "When:     2026-12-01 12:00 UTC") ||
		!strings.Contains(m.body, "Two lines\nof detail") || !strings.Contains(m.body, "https://headboard.example/notifications") {
		t.Errorf("mail = %+v", m)
	}

	if l := r.list(t, owner); l[0].EmailState != store.EmailSent {
		t.Errorf("state = %+v", l[0])
	}

	// nothing more to send
	if n := r.svc.Deliver(t.Context()); n != 0 {
		t.Errorf("sent twice: %d", n)
	}
}

func TestPreferencesDecideAtSendTime(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	off := r.admin(t, "off@example.com", store.RoleAdmin)
	local := r.admin(t, "admin@headboard.local", store.RoleAdmin)
	if _, err := r.st.SetNotifyPrefs(t.Context(), off.ID, store.NotifyPrefs{}); err != nil {
		t.Fatal(err)
	}

	r.svc.Notify(t.Context(), Event{Kind: "x.info", Severity: Info, Title: "FYI"})
	r.svc.Notify(t.Context(), Event{Kind: "x.important", Severity: Important, Title: "Look"})
	r.svc.Deliver(t.Context())

	// info is in-app only by default; important reaches the owner only
	if len(r.mail.got) != 1 || r.mail.got[0].to[0] != "owner@example.com" || !strings.Contains(r.mail.got[0].subject, "Look") {
		t.Errorf("mails = %+v", r.mail.got)
	}
	for _, c := range []struct {
		u      store.User
		reason string
	}{{off, "preferences"}, {local, "no address"}} {
		for _, n := range r.list(t, c.u) {
			if n.EmailState != store.EmailSkipped && n.EmailState != store.EmailNone {
				t.Errorf("%s: %+v", c.u.Email, n)
			}
			if n.Severity == Important && !strings.Contains(n.EmailError, c.reason) {
				t.Errorf("%s reason = %q", c.u.Email, n.EmailError)
			}
		}
	}
	// everyone still has them in-app
	for _, u := range []store.User{owner, off, local} {
		if len(r.list(t, u)) != 2 {
			t.Errorf("%s in-app = %d", u.Email, len(r.list(t, u)))
		}
	}
}

func TestFailedMailIsRetriedWithBackoffThenGivenUp(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	r.mail.fail = errors.New("dial tcp: connection refused")

	r.svc.Notify(t.Context(), Event{Kind: "x.c", Severity: Critical, Title: "Down"})
	start := r.clock

	for i := range Backoff {
		if n := r.svc.Deliver(t.Context()); n != 0 {
			t.Fatalf("attempt %d sent", i)
		}
		l := r.list(t, owner)
		got := l[len(l)-1] // the oldest: the one being retried
		if got.Kind != "x.c" || got.EmailState != store.EmailPending || !strings.Contains(got.EmailError, "connection refused") {
			t.Fatalf("after attempt %d: %+v", i+1, got)
		}
		// not before its time
		r.clock = r.clock.Add(Backoff[i] - time.Second)
		r.svc.Deliver(t.Context())
		r.clock = r.clock.Add(time.Second)
	}
	r.svc.Deliver(t.Context())
	if l := r.list(t, owner); len(l) < 1 {
		t.Fatal("lost the notification")
	}

	var failed store.UserNotification
	for _, n := range r.list(t, owner) {
		if n.Kind == "x.c" {
			failed = n
		}
	}
	if failed.EmailState != store.EmailFailed {
		t.Errorf("not given up after %s: %+v", r.clock.Sub(start), failed)
	}
	if strings.Contains(r.logs.String(), "password") {
		t.Errorf("log mentions a password: %s", r.logs.String())
	}
}

func TestMailFailureIsAnInAppNotificationThatNeverMails(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	r.mail.fail = errors.New("535 authentication failed")

	for i := range MailFailingAfter {
		r.svc.Notify(t.Context(), Event{Kind: "x.e", Severity: Important, Title: "Event", DedupeKey: string(rune('a' + i))})
	}
	r.svc.Deliver(t.Context())

	var alarm *store.UserNotification
	for _, n := range r.list(t, owner) {
		if n.Kind == KindMailFailing {
			alarm = &n
		}
	}
	if alarm == nil || alarm.EmailState != store.EmailNone || alarm.Severity != Important || !strings.Contains(alarm.Body, "535") {
		t.Fatalf("alarm = %+v", alarm)
	}

	// more failures do not mail about mail, and do not pile up alarms
	r.clock = r.clock.Add(time.Hour)
	for range 3 {
		r.svc.Deliver(t.Context())
		r.clock = r.clock.Add(time.Hour)
	}
	alarms := 0
	for _, n := range r.list(t, owner) {
		if n.Kind == KindMailFailing {
			alarms++
		}
	}
	if alarms != 1 {
		t.Errorf("alarms = %d", alarms)
	}

	// once mail works again the alarm is resolved
	r.mail.fail = nil
	r.svc.Notify(t.Context(), Event{Kind: "x.e", Severity: Important, Title: "Later", DedupeKey: "later"})
	r.svc.Deliver(t.Context())
	for _, n := range r.list(t, owner) {
		if n.Kind == KindMailFailing && n.ResolvedAt == nil {
			t.Errorf("alarm still open: %+v", n)
		}
	}
	for _, m := range r.mail.got {
		if strings.Contains(m.subject, "failing") {
			t.Errorf("mailed about mail: %+v", m)
		}
	}
}

func TestNoMailerMeansInAppOnly(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	r.svc.Mailer = nil

	out, err := r.svc.Notify(t.Context(), Event{Kind: "x", Severity: Critical, Title: "T"})
	if err != nil || out.Mailed {
		t.Fatalf("out = %+v %v", out, err)
	}
	if l := r.list(t, owner); len(l) != 1 || l[0].EmailState != store.EmailNone {
		t.Errorf("list = %+v", l)
	}
	if _, err := r.svc.SendTest(t.Context()); err == nil {
		t.Error("test mail without a mailer")
	}
}

func TestNotifyRejectsBadEventsAndCleansText(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	for _, e := range []Event{
		{Kind: "x", Severity: "urgent", Title: "T"},
		{Kind: "x", Severity: Info},
		{Kind: "x", Severity: Info, Title: "T", Link: "https://elsewhere.example/"},
	} {
		if _, err := r.svc.Notify(t.Context(), e); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}

	r.svc.Notify(t.Context(), Event{Kind: "x", Severity: Info, Title: "a\r\nBcc: evil@example.com", Body: strings.Repeat("b", 2000) + "\x00"})
	l := r.list(t, owner)
	if len(l) != 1 || strings.ContainsAny(l[0].Title, "\r\n") || len([]rune(l[0].Body)) > 600 || strings.Contains(l[0].Body, "\x00") {
		t.Errorf("stored = %+v", l)
	}
}

func TestSubscribersHearChanges(t *testing.T) {
	r := newRig(t)
	r.admin(t, "owner@example.com", store.RoleOwner)
	ch, stop := r.svc.Subscribe()
	defer stop()

	r.svc.Notify(t.Context(), Event{Kind: "x", Severity: Info, Title: "T"})
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no signal")
	}
}

func TestSendTestAndRecipients(t *testing.T) {
	r := newRig(t)
	r.admin(t, "owner@example.com", store.RoleOwner)
	off := r.admin(t, "off@example.com", store.RoleAdmin)
	r.admin(t, "admin@headboard.local", store.RoleAdmin)
	r.admin(t, "member@example.com", store.RoleMember)
	r.st.SetNotifyPrefs(t.Context(), off.ID, store.NotifyPrefs{Info: true})

	if n, err := r.svc.Recipients(t.Context()); n != 1 || err != nil {
		t.Errorf("recipients = %d %v", n, err)
	}
	n, err := r.svc.SendTest(t.Context())
	if err != nil || n != 1 || len(r.mail.got) != 1 || !strings.Contains(r.mail.got[0].subject, "Test") ||
		!strings.Contains(r.mail.got[0].body, "not a notification") {
		t.Errorf("test = %d %v %+v", n, err, r.mail.got)
	}
	// a test creates no notification
	if l, _ := r.st.ListNotifications(t.Context(), 1, store.NotificationFilter{}); len(l) != 0 {
		t.Errorf("test created %d notifications", len(l))
	}

	r.st.SetNotifyPrefs(t.Context(), 1, store.NotifyPrefs{})
	if _, err := r.svc.SendTest(t.Context()); !errors.Is(err, ErrNoRecipients) {
		t.Errorf("err = %v", err)
	}
}

func TestDeliverable(t *testing.T) {
	for addr, want := range map[string]bool{
		"ops@example.com":         true,
		"first.last@mail.co.uk":   true,
		"":                        false,
		"ops":                     false,
		"ops@localhost":           false,
		"admin@headboard.local":   false,
		"a@b.localhost":           false,
		"a@x.invalid":             false,
		"Ops <ops@example.com>":   false,
		"a@example.com, b@x.org":  false,
		"a@example.com\r\nBcc: x": false,
		"a@printer.corp.internal": false,
	} {
		if got := Deliverable(addr); got != want {
			t.Errorf("Deliverable(%q) = %v, want %v", addr, got, want)
		}
	}
}

// End to end: the service, the real store and the fake SMTP server.
func TestNotificationMailThroughFakeSMTP(t *testing.T) {
	serverTLS, pool := selfSigned(t)
	f := startFakeSMTP(t, TLSStartTLS, serverTLS)
	r := newRig(t)
	r.admin(t, "a@example.com", store.RoleOwner)
	r.admin(t, "b@example.com", store.RoleAdmin)
	r.svc.Mailer = SMTP{Host: "127.0.0.1", Port: f.port(), Username: "headboard", Password: testPassword,
		From: "headboard@example.com", TLS: TLSStartTLS, Timeout: 5 * time.Second,
		tlsConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}}
	r.svc.Log = slog.New(slog.NewTextHandler(io.Discard, nil))

	r.svc.Notify(t.Context(), Event{Kind: "apikey.expiry", Severity: Critical, Title: "Headboard's own API key (hbOwnKey12) expires in 3 day(s)", Link: "/keys#apikeys"})
	if n := r.svc.Deliver(t.Context()); n != 2 {
		t.Fatalf("delivered %d", n)
	}
	r.svc.Deliver(t.Context())

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sessions != 2 || len(f.rcpts) != 2 {
		t.Errorf("sessions = %d rcpts = %q, want one each, no resend", f.sessions, f.rcpts)
	}
	for _, want := range []string{"Subject: [Headboard] Critical: Headboard's own API key (hbOwnKey12) expires in 3 day(s)",
		"https://headboard.example/notifications"} {
		if !strings.Contains(f.data, want) {
			t.Errorf("mail lacks %q:\n%s", want, f.data)
		}
	}
	if strings.Contains(f.data, testPassword) {
		t.Error("password in the message")
	}
}

// A device that goes offline again and again gets a notification for every
// episode but one e-mail per cooldown, and a restart does not reset that:
// the last e-mail is read from the notifications themselves.
func TestMailCooldownHoldsBackRepeatEpisodesOfOneKey(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	SetRule("x.offline", Rule{Window: 0, HourlyCap: 20, MailCooldown: 6 * time.Hour})

	episode := func(key string) episodeResult {
		t.Helper()
		out, err := r.svc.Notify(t.Context(), Event{Kind: "x.offline", Severity: Important, Title: "Server " + key + " is offline", DedupeKey: "x.offline:" + key})
		if err != nil || !out.Created {
			t.Fatalf("notify: %+v %v", out, err)
		}
		r.svc.Deliver(t.Context())
		r.clock = r.clock.Add(20 * time.Minute)
		if err := r.svc.Resolve(t.Context(), "x.offline:"+key); err != nil {
			t.Fatal(err)
		}

		return episodeResult{Mailed: out.Mailed, Sent: len(r.mail.got)}
	}

	if o := episode("db"); !o.Mailed || o.Sent != 1 {
		t.Fatalf("episode 1: %+v", o)
	}

	// back online and offline again two hours later, after a restart
	r.clock = r.clock.Add(2 * time.Hour)
	r.svc = &Service{Store: r.st, Mailer: r.mail, PublicURL: "https://headboard.example", Log: r.svc.Log, Now: func() time.Time { return r.clock }}
	if o := episode("db"); o.Mailed || o.Sent != 1 {
		t.Fatalf("episode 2 within the cooldown: %+v", o)
	}
	// another device is not held back by the first
	if o := episode("web"); !o.Mailed || o.Sent != 2 {
		t.Fatalf("other device: %+v", o)
	}

	// past six hours since the first e-mail
	r.clock = r.clock.Add(4 * time.Hour)
	if o := episode("db"); !o.Mailed || o.Sent != 3 {
		t.Fatalf("episode 3 after the cooldown: %+v", o)
	}

	// every episode is listed in-app
	n := 0
	for _, l := range r.list(t, owner) {
		if strings.HasPrefix(l.Title, "Server db") {
			n++
		}
	}
	if n != 3 {
		t.Errorf("db episodes listed = %d, want 3", n)
	}

	// zero e-mails every episode
	SetRule("x.offline", Rule{Window: 0, HourlyCap: 20})
	if o := episode("db"); !o.Mailed {
		t.Errorf("no cooldown: %+v", o)
	}
}

type episodeResult struct {
	Mailed bool
	Sent   int
}

// Switching HEADBOARD_SERVER_OFFLINE_SEVERITY to info and restarting: the
// first check repeats the event, which merges into the open notification and
// gives it the new severity, without a second e-mail.
func TestOpenNotificationTakesTheNewSeverityOnMerge(t *testing.T) {
	r := newRig(t)
	owner := r.admin(t, "owner@example.com", store.RoleOwner)
	SetRule("x.offline2", Rule{Window: 0, HourlyCap: 20, MailCooldown: 6 * time.Hour})
	e := Event{Kind: "x.offline2", Severity: Important, Title: "Server db is offline", DedupeKey: "x.offline2:db"}
	if _, err := r.svc.Notify(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	r.svc.Deliver(t.Context())

	r.clock = r.clock.Add(time.Hour)
	e.Severity = Info
	out, err := r.svc.Notify(t.Context(), e)
	if err != nil || out.Created || out.Mailed {
		t.Fatalf("merge: %+v %v", out, err)
	}
	r.svc.Deliver(t.Context())
	l := r.list(t, owner)
	if len(l) != 1 || l[0].Severity != Info || len(r.mail.got) != 1 {
		t.Fatalf("list %+v, mails %d", l, len(r.mail.got))
	}
}

// A per-kind choice decides over the severity switch, both ways, for every
// severity; without one the switch decides as before. In-app is untouched.
func TestKindChoiceDecidesOverTheSeveritySwitch(t *testing.T) {
	for _, sev := range []string{Critical, Important, Info} {
		t.Run(sev, func(t *testing.T) {
			r := newRig(t)
			owner := r.admin(t, "owner@example.com", store.RoleOwner)
			// the switch for this severity: on for the "muted" case, off for "forced"
			setSwitch := func(on bool) {
				p := store.NotifyPrefs{Critical: owner.EmailCritical, Important: owner.EmailImportant, Info: owner.EmailInfo}
				switch sev {
				case Critical:
					p.Critical = on
				case Important:
					p.Important = on
				default:
					p.Info = on
				}
				if _, err := r.st.SetNotifyPrefs(t.Context(), owner.ID, p); err != nil {
					t.Fatal(err)
				}
			}
			send := func(kind string) {
				t.Helper()
				if _, err := r.svc.Notify(t.Context(), Event{Kind: kind, Severity: sev, Title: kind + " happened", DedupeKey: kind + ":" + sev}); err != nil {
					t.Fatal(err)
				}
				r.svc.Deliver(t.Context())
			}

			setSwitch(true)
			send("x.plain") // no choice: the switch (on) decides
			if err := r.st.SetKindEmailOverrides(t.Context(), owner.ID, map[string]bool{"x.muted": false, "x.forced": true}, nil); err != nil {
				t.Fatal(err)
			}
			send("x.muted") // switch on, kind off: no e-mail
			setSwitch(false)
			send("x.forced") // switch off, kind on: e-mail
			send("x.plain2") // no choice: the switch (off) decides

			var subjects []string
			for _, m := range r.mail.got {
				subjects = append(subjects, m.subject)
			}
			want := []string{"[Headboard] " + SeverityLabel(sev) + ": x.plain happened", "[Headboard] " + SeverityLabel(sev) + ": x.forced happened"}
			if strings.Join(subjects, "|") != strings.Join(want, "|") {
				t.Errorf("mailed %q, want %q", subjects, want)
			}
			if l := r.list(t, owner); len(l) != 4 {
				t.Errorf("in-app notifications = %d, want 4", len(l))
			}
		})
	}
}

func TestWantsKind(t *testing.T) {
	on, off := true, false
	u := store.User{EmailCritical: true, EmailImportant: false}
	for _, tt := range []struct {
		sev  string
		own  *bool
		want bool
	}{
		{Critical, nil, true}, {Important, nil, false}, {Info, nil, false},
		{Critical, &off, false}, {Important, &on, true}, {Info, &on, true},
	} {
		if got := WantsKind(u, tt.sev, tt.own); got != tt.want {
			t.Errorf("%s %v: %v", tt.sev, tt.own, got)
		}
	}
}
