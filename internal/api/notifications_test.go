package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

type noteRig struct {
	api   humatest.TestAPI
	st    *store.Store
	svc   *notify.Service
	me    store.User
	other store.User
}

func newNoteRig(t *testing.T) *noteRig {
	t.Helper()
	st := openAccountStore(t)
	svc := &notify.Service{Store: st, Log: slog.Default()}
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Notify: svc})
	}

	me := localAdmin(t, st, "246813")
	other, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "other", Email: "other@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if other, err = st.SetRole(t.Context(), other.ID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if other, err = st.SetAdmission(t.Context(), other.ID, store.AdmissionActive); err != nil {
		t.Fatal(err)
	}

	return &noteRig{api: api, st: st, svc: svc, me: me, other: other}
}

func (r *noteRig) as(t *testing.T, u store.User, sudo bool) *http.Request {
	t.Helper()
	p := auth.Principal{User: u}
	if sudo {
		p.SudoUntil = time.Now().Add(time.Minute)
	}
	return (&http.Request{}).WithContext(auth.WithPrincipal(t.Context(), p))
}

func (r *noteRig) notify(t *testing.T, key, severity string) {
	t.Helper()
	if _, err := r.svc.Notify(t.Context(), notify.Event{Kind: "x.test", Severity: severity, Title: "Event " + key, DedupeKey: key, Link: "/keys"}); err != nil {
		t.Fatal(err)
	}
}

type listBody struct {
	Notifications []store.UserNotification
	Next          int64
}

func TestNotificationListPagingAndFilters(t *testing.T) {
	r := newNoteRig(t)
	for i := range 5 {
		sev := notify.Info
		if i == 2 {
			sev = notify.Critical
		}
		r.notify(t, strconv.Itoa(i), sev)
	}
	on := r.as(t, r.me, false).Context()

	resp := r.api.DoCtx(on, http.MethodGet, "/api/notifications?limit=2")
	var page listBody
	_ = json.Unmarshal(resp.Body.Bytes(), &page)
	if resp.Code != http.StatusOK || len(page.Notifications) != 2 || page.Next == 0 || page.Notifications[0].Title != "Event 4" {
		t.Fatalf("page 1: %d %s", resp.Code, resp.Body)
	}

	resp = r.api.DoCtx(on, http.MethodGet, "/api/notifications?limit=10&before="+strconv.FormatInt(page.Next, 10))
	page = listBody{}
	_ = json.Unmarshal(resp.Body.Bytes(), &page)
	if len(page.Notifications) != 3 || page.Next != 0 {
		t.Fatalf("page 2: %s", resp.Body)
	}

	resp = r.api.DoCtx(on, http.MethodGet, "/api/notifications?severity=critical")
	page = listBody{}
	_ = json.Unmarshal(resp.Body.Bytes(), &page)
	if len(page.Notifications) != 1 || page.Notifications[0].Severity != notify.Critical {
		t.Fatalf("critical: %s", resp.Body)
	}

	if resp = r.api.DoCtx(on, http.MethodGet, "/api/notifications?severity=urgent"); resp.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad severity: %d", resp.Code)
	}

	resp = r.api.DoCtx(on, http.MethodGet, "/api/notifications/unread")
	if !strings.Contains(resp.Body.String(), `"unread":5`) || !strings.Contains(resp.Body.String(), `"critical":1`) {
		t.Errorf("unread: %s", resp.Body)
	}
}

func TestNotificationReadStateIsYourOwn(t *testing.T) {
	r := newNoteRig(t)
	r.notify(t, "a", notify.Important)
	r.notify(t, "b", notify.Important)

	mine, _ := r.st.ListNotifications(t.Context(), r.me.ID, store.NotificationFilter{})
	on := r.as(t, r.me, false).Context()

	resp := r.api.DoCtx(on, http.MethodPost, "/api/notifications/"+strconv.FormatInt(mine[0].ID, 10)+"/read")
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"unread":1`) {
		t.Fatalf("read one: %d %s", resp.Code, resp.Body)
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), r.other.ID); n != 2 {
		t.Errorf("marking read touched another admin: %d unread", n)
	}

	// a notification that is not yours is not found, and nothing changes
	member, _ := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "m", Email: "m@example.com"})
	member, _ = r.st.SetAdmission(t.Context(), member.ID, store.AdmissionActive)
	asMember := r.as(t, member, false).Context()
	if resp = r.api.DoCtx(asMember, http.MethodPost, "/api/notifications/"+strconv.FormatInt(mine[1].ID, 10)+"/read"); resp.Code != http.StatusForbidden {
		t.Errorf("member marking read: %d", resp.Code)
	}

	// a notification id that is not yours is not found
	if resp = r.api.DoCtx(on, http.MethodPost, "/api/notifications/999999/read"); resp.Code != http.StatusNotFound {
		t.Errorf("not yours: %d", resp.Code)
	}

	if resp = r.api.DoCtx(on, http.MethodPost, "/api/notifications/read-all"); !strings.Contains(resp.Body.String(), `"unread":0`) {
		t.Errorf("read all: %s", resp.Body)
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), r.other.ID); n != 2 {
		t.Errorf("read-all touched another admin: %d unread", n)
	}

	// reading needs no sudo and writes no audit
	if entries, _ := r.st.ListAudit(t.Context(), store.AuditFilter{}); len(entries) != 0 {
		t.Errorf("audit = %+v", entries)
	}
}

// Regression: a member got 200 with an empty list; notifications are admin-only.
func TestNotificationRoutesAreRefusedToMembers(t *testing.T) {
	r := newNoteRig(t)
	r.notify(t, "a", notify.Critical)
	member, _ := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "m", Email: "m@example.com"})
	member, _ = r.st.SetAdmission(t.Context(), member.ID, store.AdmissionActive)
	asMember := r.as(t, member, false).Context()

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/notifications"},
		{http.MethodGet, "/api/notifications/unread"},
		{http.MethodPost, "/api/notifications/1/read"},
		{http.MethodPost, "/api/notifications/read-all"},
	} {
		if resp := r.api.DoCtx(asMember, c.method, c.path); resp.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", c.method, c.path, resp.Code, resp.Body)
		}
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), r.me.ID); n != 1 {
		t.Errorf("admin state changed: %d", n)
	}
}

func TestNotificationPrefsChangeOnlyYourOwn(t *testing.T) {
	r := newNoteRig(t)
	on := r.as(t, r.me, true).Context()

	resp := r.api.DoCtx(on, http.MethodPut, "/api/me/notifications",
		map[string]any{"email": "pager@example.net", "critical": true, "important": false, "info": true})
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"emailInfo":true`) {
		t.Fatalf("own change: %d %s", resp.Code, resp.Body)
	}
	if got, _ := r.st.UserByID(t.Context(), r.me.ID); got.NotifyEmail != "pager@example.net" || got.EmailImportant || !got.EmailInfo {
		t.Errorf("not saved: %+v", got)
	}

	// naming another account is refused, and theirs stays as it was
	resp = r.api.DoCtx(on, http.MethodPut, "/api/me/notifications",
		map[string]any{"email": "", "critical": false, "important": false, "info": false, "userId": r.other.ID})
	if resp.Code == http.StatusOK {
		t.Errorf("a body naming another account was accepted: %s", resp.Body)
	}
	if got, _ := r.st.UserByID(t.Context(), r.other.ID); !got.EmailCritical || !got.EmailImportant || got.NotifyEmail != "" {
		t.Errorf("another admin's settings changed: %+v", got)
	}

	entries, _ := r.st.ListAudit(t.Context(), store.AuditFilter{Action: "account.notify_prefs"})
	if len(entries) != 1 || entries[0].TargetID != strconv.FormatInt(r.me.ID, 10) ||
		!strings.Contains(string(entries[0].Before), `"important":true`) || !strings.Contains(string(entries[0].After), `"important":false`) {
		t.Errorf("audit = %+v", entries)
	}

	for _, bad := range []string{"not-an-address", "admin@headboard.local", "Ops <ops@example.com>"} {
		if resp = r.api.DoCtx(on, http.MethodPut, "/api/me/notifications", map[string]any{"email": bad, "critical": true, "important": true, "info": false}); resp.Code != http.StatusUnprocessableEntity {
			t.Errorf("email %q: %d", bad, resp.Code)
		}
	}

	// without sudo the UI is asked for the PIN; a member cannot set them at all
	if resp = r.api.DoCtx(r.as(t, r.me, false).Context(), http.MethodPut, "/api/me/notifications", map[string]any{"email": "", "critical": false, "important": false, "info": false}); resp.Code != http.StatusForbidden {
		t.Errorf("without sudo: %d", resp.Code)
	}
	member := r.me
	member.Role = store.RoleMember
	if resp = r.api.DoCtx(r.as(t, member, true).Context(), http.MethodPut, "/api/me/notifications", map[string]any{"email": "", "critical": false, "important": false, "info": false}); resp.Code != http.StatusForbidden {
		t.Errorf("member: %d", resp.Code)
	}
}

// A resolved notification leaves the bell count, its critical state and the
// Unread filter, stays in the full list, and the resolve is pushed to open
// pages (the SSE stream listens to Subscribe).
func TestResolvedNotificationLeavesTheBell(t *testing.T) {
	r := newNoteRig(t)
	on := r.as(t, r.me, false).Context()
	r.notify(t, "down", notify.Critical)

	unread := func() string {
		return r.api.DoCtx(on, http.MethodGet, "/api/notifications/unread").Body.String()
	}
	if got := unread(); !strings.Contains(got, `"unread":1`) || !strings.Contains(got, `"critical":1`) {
		t.Fatalf("before = %s", got)
	}

	signal, stop := r.svc.Subscribe()
	defer stop()
	if err := r.svc.Resolve(t.Context(), "down"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Error("resolve sent no change signal to open pages")
	}

	if got := unread(); !strings.Contains(got, `"unread":0`) || !strings.Contains(got, `"critical":0`) {
		t.Errorf("after = %s", got)
	}

	var only listBody
	_ = json.Unmarshal(r.api.DoCtx(on, http.MethodGet, "/api/notifications?unread=true").Body.Bytes(), &only)
	if len(only.Notifications) != 0 {
		t.Errorf("unread filter = %+v", only.Notifications)
	}

	var all listBody
	_ = json.Unmarshal(r.api.DoCtx(on, http.MethodGet, "/api/notifications").Body.Bytes(), &all)
	if len(all.Notifications) != 1 || all.Notifications[0].ResolvedAt == nil {
		t.Errorf("all = %+v, want the resolved one", all.Notifications)
	}
}

type prefsBody struct {
	Critical, Important, Info bool
	Kinds                     []struct {
		Kind, Label, Description, Severity string
		Email, Overridden                  bool
	}
}

func (r *noteRig) prefs(t *testing.T) map[string]struct {
	sev               string
	email, overridden bool
} {
	t.Helper()
	resp := r.api.DoCtx(r.as(t, r.me, false).Context(), http.MethodGet, "/api/me/notifications")
	if resp.Code != http.StatusOK {
		t.Fatalf("get: %d %s", resp.Code, resp.Body)
	}
	var b prefsBody
	if err := json.Unmarshal(resp.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	out := map[string]struct {
		sev               string
		email, overridden bool
	}{}
	for _, k := range b.Kinds {
		if k.Label == "" || k.Description == "" {
			t.Errorf("%s has no label or description", k.Kind)
		}
		out[k.Kind] = struct {
			sev               string
			email, overridden bool
		}{k.Severity, k.Email, k.Overridden}
	}

	return out
}

func TestPerKindEmailChoices(t *testing.T) {
	r := newNoteRig(t)
	on := r.as(t, r.me, true).Context()
	base := map[string]any{"email": "", "critical": true, "important": true, "info": false}
	with := func(kinds ...map[string]any) map[string]any {
		b := map[string]any{}
		for k, v := range base {
			b[k] = v
		}
		b["kinds"] = kinds

		return b
	}

	// every kind, effective from the severity switches, none overridden
	got := r.prefs(t)
	if len(got) != 22 {
		t.Fatalf("%d kinds", len(got))
	}
	if k := got["node.offline"]; k.sev != "important" || !k.email || k.overridden {
		t.Errorf("node.offline = %+v", k)
	}
	if k := got["device.changed"]; k.sev != "info" || k.email || k.overridden {
		t.Errorf("device.changed = %+v", k)
	}

	// mute one important kind, ask for one info kind
	resp := r.api.DoCtx(on, http.MethodPut, "/api/me/notifications", with(
		map[string]any{"kind": "node.offline", "email": false},
		map[string]any{"kind": "device.changed", "email": true}))
	if resp.Code != http.StatusOK {
		t.Fatalf("set: %d %s", resp.Code, resp.Body)
	}
	got = r.prefs(t)
	if k := got["node.offline"]; k.email || !k.overridden {
		t.Errorf("node.offline after mute = %+v", k)
	}
	if k := got["device.changed"]; !k.email || !k.overridden {
		t.Errorf("device.changed after = %+v", k)
	}
	if k := got["routes.pending"]; !k.email || k.overridden {
		t.Errorf("others changed: %+v", k)
	}
	entries, _ := r.st.ListAudit(t.Context(), store.AuditFilter{Action: "account.notify_prefs"})
	if len(entries) != 1 || !strings.Contains(string(entries[0].After), `"node.offline":false`) {
		t.Errorf("audit = %+v", entries)
	}

	// a PUT without kinds leaves the choices alone
	if resp = r.api.DoCtx(on, http.MethodPut, "/api/me/notifications", base); resp.Code != http.StatusOK {
		t.Fatalf("plain put: %d", resp.Code)
	}
	if k := r.prefs(t)["node.offline"]; !k.overridden {
		t.Error("a PUT without kinds cleared a choice")
	}

	// reset one: back to the severity switch
	if resp = r.api.DoCtx(on, http.MethodPut, "/api/me/notifications", with(map[string]any{"kind": "node.offline", "default": true})); resp.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", resp.Code, resp.Body)
	}
	if k := r.prefs(t)["node.offline"]; !k.email || k.overridden {
		t.Errorf("after reset = %+v", k)
	}

	// unknown or repeated kinds are refused, and nothing is saved
	for _, bad := range []map[string]any{
		with(map[string]any{"kind": "x.unknown", "email": true}),
		with(map[string]any{"kind": "mail.failing", "email": true}),
		with(map[string]any{"kind": "node.offline", "email": true}, map[string]any{"kind": "node.offline", "default": true}),
	} {
		if resp = r.api.DoCtx(on, http.MethodPut, "/api/me/notifications", bad); resp.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", bad["kinds"], resp.Code)
		}
	}
	if k := r.prefs(t)["node.offline"]; k.overridden {
		t.Error("a refused request saved a choice")
	}

	// still needs sudo to change, and is admin-only to read
	if resp = r.api.DoCtx(r.as(t, r.me, false).Context(), http.MethodPut, "/api/me/notifications", with(map[string]any{"kind": "node.offline", "email": false})); resp.Code != http.StatusForbidden {
		t.Errorf("without sudo: %d", resp.Code)
	}
	member := r.me
	member.Role = store.RoleMember
	if resp = r.api.DoCtx(r.as(t, member, false).Context(), http.MethodGet, "/api/me/notifications"); resp.Code != http.StatusForbidden {
		t.Errorf("member get: %d", resp.Code)
	}
}
