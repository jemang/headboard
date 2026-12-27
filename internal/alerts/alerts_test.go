package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"
	"tailscale.com/tailcfg"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/keyreminder"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/policy"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

type fakeNotifier struct {
	got      []notify.Event
	resolved []string
}

func (f *fakeNotifier) Notify(_ context.Context, e notify.Event) (store.NotifyOutcome, error) {
	f.got = append(f.got, e)
	return store.NotifyOutcome{ID: int64(len(f.got)), Created: true}, nil
}

func (f *fakeNotifier) Resolve(_ context.Context, key string) error {
	f.resolved = append(f.resolved, key)
	return nil
}

func (f *fakeNotifier) kinds() []string {
	var out []string
	for _, e := range f.got {
		out = append(out, e.Kind)
	}
	return out
}

func (f *fakeNotifier) reset() { f.got, f.resolved = nil, nil }

type fakeTailnet struct {
	snap   *tailnet.Snapshot
	status tailnet.ConnectionStatus
}

func (f *fakeTailnet) Current() (*tailnet.Snapshot, error) {
	if f.snap == nil {
		return nil, errors.New("no snapshot")
	}
	return f.snap, nil
}
func (f *fakeTailnet) ConnectionStatus() tailnet.ConnectionStatus { return f.status }

type fakePreAuth struct{ keys []hs.PreAuthKey }

func (f *fakePreAuth) ListPreAuthKeys(context.Context, uint) ([]hs.PreAuthKey, error) {
	return f.keys, nil
}

type rig struct {
	clock time.Time
	st    *store.Store
	notes *fakeNotifier
	tn    *fakeTailnet
	src   *Sources
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	r := &rig{
		clock: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), st: st, notes: &fakeNotifier{},
		tn: &fakeTailnet{snap: &tailnet.Snapshot{PolicySHA256: "a"}, status: tailnet.ConnectionStatus{State: "connected"}},
	}
	r.src = &Sources{
		Notify: r.notes, Store: st, Tailnet: r.tn,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return r.clock },
	}
	return r
}

func (r *rig) user(t *testing.T, email string, role store.Role, admission store.AdmissionState) store.User {
	t.Helper()
	u, err := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: email, Email: email})
	if err != nil {
		t.Fatal(err)
	}
	if u, err = r.st.SetRole(t.Context(), u.ID, role); err != nil {
		t.Fatal(err)
	}
	if u, err = r.st.SetAdmission(t.Context(), u.ID, admission); err != nil {
		t.Fatal(err)
	}
	return u
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// --- security ---

func TestFailedLoginsRaiseOnceTheThresholdIsReached(t *testing.T) {
	r := newRig(t)
	fail := func(ip, email string) {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login_failed", ActorLabel: email, IP: ip, TargetType: "session"})
	}

	for range FailedLoginThreshold - 1 {
		fail("203.0.113.7", "ops@example.com")
		r.clock = r.clock.Add(time.Minute)
	}
	if len(r.notes.got) != 0 {
		t.Fatalf("raised below the threshold: %+v", r.notes.got)
	}

	fail("203.0.113.7", "ops@example.com")
	if len(r.notes.got) != 2 { // per address and per account
		t.Fatalf("got %+v", r.notes.got)
	}
	e := r.notes.got[0]
	if e.Kind != KindFailedLogins || e.Severity != notify.Critical || e.DedupeKey != KindFailedLogins+":ip:203.0.113.7" ||
		!strings.Contains(e.Body, "5 failed sign-ins") || e.ActorUserID != nil {
		t.Errorf("event = %+v", e)
	}

	// outside the window the count starts again
	r.notes.reset()
	r.clock = r.clock.Add(FailedLoginWindow + time.Minute)
	fail("203.0.113.7", "ops@example.com")
	if len(r.notes.got) != 0 {
		t.Errorf("old failures still counted: %+v", r.notes.got)
	}
}

func TestFailedLoginsSpreadOverAddressesStillCountPerAccount(t *testing.T) {
	r := newRig(t)
	for i := range FailedLoginThreshold {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login_failed", ActorLabel: "ops@example.com", IP: "198.51.100." + string(rune('1'+i))})
	}
	if len(r.notes.got) != 1 || r.notes.got[0].DedupeKey != KindFailedLogins+":account:ops@example.com" {
		t.Errorf("got %+v", r.notes.got)
	}
}

func TestSudoLockIsCriticalAndReachesTheLockedAdminToo(t *testing.T) {
	r := newRig(t)
	id := int64(7)
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "sudo.locked", ActorUserID: &id, ActorLabel: "ops@example.com", TargetID: "7"})
	e := r.notes.got[0]
	if e.Kind != KindSudoLocked || e.Severity != notify.Critical || !strings.Contains(e.Title, "ops@example.com") {
		t.Errorf("event = %+v", e)
	}
}

func TestNewSignInSourceForAnAdmin(t *testing.T) {
	r := newRig(t)
	owner := r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	member := r.user(t, "member@example.com", store.RoleMember, store.AdmissionActive)
	login := func(u store.User, ip string) {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login", ActorUserID: &u.ID, ActorLabel: u.Email, IP: ip})
	}

	login(owner, "203.0.113.7") // first one seen: learnt, not reported
	login(owner, "203.0.113.7")
	if len(r.notes.got) != 0 {
		t.Fatalf("got %+v", r.notes.got)
	}

	login(owner, "198.51.100.9")
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindNewSource || r.notes.got[0].Severity != notify.Important ||
		!strings.Contains(r.notes.got[0].Body, "198.51.100.9") || r.notes.got[0].ActorUserID == nil || *r.notes.got[0].ActorUserID != owner.ID {
		t.Fatalf("got %+v", r.notes.got)
	}
	login(owner, "198.51.100.9")
	if len(r.notes.got) != 1 {
		t.Errorf("a known address reported again")
	}

	// remembered across restarts, through the store
	r.src = &Sources{Notify: r.notes, Store: r.st, Log: r.src.Log, Now: r.src.Now}
	login(owner, "203.0.113.7")
	if len(r.notes.got) != 1 {
		t.Errorf("restart forgot the known addresses")
	}

	// members are not watched
	login(member, "203.0.113.7")
	login(member, "192.0.2.1")
	if len(r.notes.got) != 1 {
		t.Errorf("member sign-ins reported: %+v", r.notes.got)
	}
}

func TestPendingAccountIsRaisedAndResolvedOnApproval(t *testing.T) {
	r := newRig(t)
	r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	newcomer, _ := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "new", Email: "new@example.com"})
	if newcomer.Admission != store.AdmissionPending {
		t.Fatalf("admission = %s", newcomer.Admission)
	}

	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login", ActorUserID: &newcomer.ID, ActorLabel: newcomer.Email, IP: "192.0.2.1"})
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindAccountPending || r.notes.got[0].Link != "/people" {
		t.Fatalf("got %+v", r.notes.got)
	}

	adminID := int64(1)
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "account.admission", ActorUserID: &adminID, ActorLabel: "owner@example.com",
		TargetID: "2", TargetLabel: "new@example.com", Before: mustJSON("pending"), After: mustJSON("active")})
	if len(r.notes.resolved) != 1 || r.notes.resolved[0] != KindAccountPending+":2" {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
	if last := r.notes.got[len(r.notes.got)-1]; last.Title != "owner@example.com set the access of new@example.com to active" || *last.ActorUserID != 1 {
		t.Errorf("admission event = %+v", last)
	}
}

func TestAdminActionsNameTheActorAndCarryNoContent(t *testing.T) {
	r := newRig(t)
	actor := int64(3)
	cases := []struct {
		entry          store.AuditEntry
		kind, severity string
		title          string
	}{
		{store.AuditEntry{Action: "apikey.create", TargetLabel: "hbNewKey9"}, KindAPIKeyChanged, notify.Important, "ops@example.com created Headscale API key hbNewKey9"},
		{store.AuditEntry{Action: "apikey.delete", TargetLabel: "hbOldKey1"}, KindAPIKeyChanged, notify.Important, "ops@example.com deleted Headscale API key hbOldKey1"},
		{store.AuditEntry{Action: "preauthkey.revoke_active"}, KindPreAuthChanged, notify.Important, "ops@example.com revoked every active pre-auth key"},
		{store.AuditEntry{Action: "policy.save", After: mustJSON(map[string]string{"hujson": `{"acls":[{"secret":"x"}]}`})}, KindPolicySaved, notify.Important, "ops@example.com saved the access policy"},
		{store.AuditEntry{Action: "account.role", TargetID: "9", TargetLabel: "bob@example.com", Before: mustJSON(map[string]string{"role": "member"}), After: mustJSON(map[string]string{"role": "admin"})},
			KindAccountChanged, notify.Important, "New admin: bob@example.com, made one by ops@example.com"},
		{store.AuditEntry{Action: "account.role", TargetID: "9", TargetLabel: "bob@example.com", Before: mustJSON(map[string]string{"role": "admin"}), After: mustJSON(map[string]string{"role": "auditor"})},
			KindAccountChanged, notify.Important, "ops@example.com changed the role of bob@example.com from admin to auditor"},
		{store.AuditEntry{Action: "account.link", TargetID: "9", TargetLabel: "bob@example.com", Before: mustJSON(map[string]any{}), After: mustJSON(map[string]any{"headscaleUserId": 4})}, KindAccountChanged, notify.Important, "ops@example.com changed which Headscale user bob@example.com is linked to"},
		{store.AuditEntry{Action: "device.delete", TargetID: "4", TargetLabel: "web-1"}, KindDeviceChanged, notify.Info, "ops@example.com deleted device web-1"},
		{store.AuditEntry{Action: "device.reassign", TargetID: "4", TargetLabel: "web-1"}, KindDeviceChanged, notify.Info, "ops@example.com reassigned device web-1"},
	}
	for _, c := range cases {
		r.notes.reset()
		c.entry.ActorUserID, c.entry.ActorLabel = &actor, "ops@example.com"
		r.src.HandleAudit(t.Context(), c.entry)
		if len(r.notes.got) != 1 {
			t.Errorf("%s: %d events", c.entry.Action, len(r.notes.got))
			continue
		}
		e := r.notes.got[0]
		if e.Kind != c.kind || e.Severity != c.severity || e.Title != c.title || e.ActorUserID == nil || *e.ActorUserID != actor {
			t.Errorf("%s: %+v", c.entry.Action, e)
		}
		if strings.Contains(e.Title+e.Body, "secret") {
			t.Errorf("%s leaks content: %+v", c.entry.Action, e)
		}
	}

	// reads and routine actions raise nothing
	r.notes.reset()
	for _, a := range []string{"auth.logout", "device.rename", "account.password", "sudo.grant", "ssh_key.add"} {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: a, ActorUserID: &actor})
	}
	if len(r.notes.got) != 0 {
		t.Errorf("noise: %+v", r.notes.got)
	}
}

func TestObserveNeverBlocksTheWriter(t *testing.T) {
	r := newRig(t)
	done := make(chan struct{})
	go func() {
		for range 1000 {
			r.src.Observe(store.AuditEntry{Action: "device.rename"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Observe blocked with nobody draining")
	}
}

// --- maintenance ---

func TestHeadscaleDownAfterFiveMinutesThenRecovered(t *testing.T) {
	r := newRig(t)
	last := r.clock.Add(-time.Minute)
	r.tn.status = tailnet.ConnectionStatus{State: "stale", LastSynced: &last}

	r.src.Check(t.Context())
	r.clock = r.clock.Add(HeadscaleDownAfter - time.Second)
	r.src.Check(t.Context())
	if len(r.notes.got) != 0 {
		t.Fatalf("raised too early: %+v", r.notes.got)
	}

	r.clock = r.clock.Add(time.Second)
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindHeadscaleDown || r.notes.got[0].Severity != notify.Critical {
		t.Fatalf("got %+v", r.notes.got)
	}

	// not repeated every pass, but again after the re-mail interval
	r.clock = r.clock.Add(time.Hour)
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 {
		t.Errorf("repeated within the interval")
	}
	r.clock = r.clock.Add(HeadscaleRemail)
	r.src.Check(t.Context())
	if len(r.notes.got) != 2 {
		t.Errorf("not repeated after %s", HeadscaleRemail)
	}

	r.tn.status = tailnet.ConnectionStatus{State: "connected"}
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 1 || r.notes.resolved[0] != KindHeadscaleDown {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
	if last := r.notes.got[len(r.notes.got)-1]; last.Kind != KindHeadscaleBack || last.Severity != notify.Info {
		t.Errorf("recovery = %+v", last)
	}

	// a blip shorter than five minutes says nothing at all
	r.notes.reset()
	r.tn.status = tailnet.ConnectionStatus{State: "stale"}
	r.src.Check(t.Context())
	r.tn.status = tailnet.ConnectionStatus{State: "connected"}
	r.clock = r.clock.Add(time.Minute)
	r.src.Check(t.Context())
	if len(r.notes.got) != 0 || len(r.notes.resolved) != 0 {
		t.Errorf("blip: %+v %q", r.notes.got, r.notes.resolved)
	}
}

type versions struct {
	p     hs.Probe
	known bool
}

func (v *versions) Current() (hs.Probe, bool) { return v.p, v.known }

func TestVersionMismatchFromTheStartupProbe(t *testing.T) {
	r := newRig(t)
	r.src.Versions = &versions{p: hs.Probe{Server: "v0.28.0", CompiledAgainst: "v0.29.3", Match: false}, known: true}
	r.src.Check(t.Context())
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindVersionMismatch || r.notes.got[0].Severity != notify.Important {
		t.Errorf("got %+v", r.notes.got)
	}
}

// Retest 2 item 29: the notification stayed open after Headscale was back on
// the right version, until Headboard restarted.
func TestVersionMismatchResolvesWhenTheVersionsAgreeAgain(t *testing.T) {
	r := newRig(t)
	v := &versions{}
	r.src.Versions = v

	r.src.Check(t.Context()) // no answer yet: nothing raised or resolved
	if len(r.notes.got) != 0 || len(r.notes.resolved) != 0 {
		t.Fatalf("unknown: %+v %q", r.notes.got, r.notes.resolved)
	}

	v.p, v.known = hs.Probe{Server: "v0.28.0", CompiledAgainst: "v0.29.3"}, true
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 {
		t.Fatalf("mismatch: %+v", r.notes.got)
	}

	v.p = hs.Probe{Server: "v0.29.3", CompiledAgainst: "v0.29.3", Match: true}
	r.src.Check(t.Context())
	if len(r.notes.resolved) == 0 || r.notes.resolved[len(r.notes.resolved)-1] != KindVersionMismatch {
		t.Errorf("match: resolved %q, want %q", r.notes.resolved, KindVersionMismatch)
	}

	// A later mismatch is raised again.
	v.p = hs.Probe{Server: "v0.30.0", CompiledAgainst: "v0.29.3"}
	r.src.Check(t.Context())
	if len(r.notes.got) != 2 || !strings.Contains(r.notes.got[1].Title, "v0.30.0") {
		t.Errorf("second mismatch: %+v", r.notes.got)
	}
}

func node(id uint64, name string) types.Node {
	return types.Node{ID: types.NodeID(id), GivenName: name, Hostname: name}
}

func TestNodeExpiryRoutesAndOfflineServers(t *testing.T) {
	r := newRig(t)
	soon := r.clock.Add(3 * 24 * time.Hour)
	later := r.clock.Add(30 * 24 * time.Hour)
	seen := r.clock.Add(-2 * time.Hour)
	recently := r.clock.Add(-5 * time.Minute)
	online, offline := true, false

	expiring := node(1, "laptop")
	expiring.Expiry = &soon
	fine := node(2, "phone")
	fine.Expiry = &later
	router := node(3, "gw")
	router.Hostinfo = &tailcfg.Hostinfo{RoutableIPs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("0.0.0.0/0")}}
	router.ApprovedRoutes = types.Prefixes{netip.MustParsePrefix("10.0.0.0/24")}
	server := node(4, "db")
	server.Tags = []string{"tag:server"}
	server.IsOnline, server.LastSeen = &offline, &seen
	blip := node(5, "web")
	blip.Tags = []string{"tag:server"}
	blip.IsOnline, blip.LastSeen = &offline, &recently
	userLaptop := node(6, "desk")
	userLaptop.IsOnline, userLaptop.LastSeen = &offline, &seen

	// db and web are marked important, and so is the laptop "desk"; the
	// tagged-but-unmarked "quiet" must stay silent however long it is off.
	quiet := node(8, "quiet")
	quiet.Tags = []string{"tag:server"}
	quiet.IsOnline, quiet.LastSeen = &offline, &seen
	r.src.Important = func(context.Context) (map[uint64]bool, error) { return map[uint64]bool{4: true, 5: true}, nil }

	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{expiring, fine, router, server, blip, userLaptop, quiet}}
	r.src.Check(t.Context())
	r.src.Check(t.Context())

	got := map[string]notify.Event{}
	for _, e := range r.notes.got {
		got[e.Kind] = e
	}
	if len(r.notes.got) != 3 {
		t.Fatalf("events = %+v", r.notes.got)
	}
	if e := got[KindNodeExpiring]; !strings.HasPrefix(e.Title, "Device laptop expires ") || !strings.HasSuffix(e.Title, " UTC") || strings.Contains(e.Title, " in ") || e.Link != "/devices?device=1" {
		t.Errorf("expiry = %+v", e)
	}
	if e := got[KindRoutesPending]; !strings.Contains(e.Body, "It asks to be an exit node.") || e.Severity != notify.Important {
		t.Errorf("routes = %+v", e)
	}
	if e := got[KindServerOffline]; e.Title != "Device db is offline" {
		t.Errorf("offline = %+v", e)
	}

	// fixed: approved, back online, expiry extended
	router.ApprovedRoutes = append(router.ApprovedRoutes, netip.MustParsePrefix("0.0.0.0/0"))
	server.IsOnline = &online
	expiring.Expiry = &later
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{expiring, fine, router, server}}
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 3 {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
}

func TestBrokenPolicyAndFailingTests(t *testing.T) {
	r := newRig(t)
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "bad", PolicyErr: `user "ghost@" not found`}
	r.src.Check(t.Context())
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindPolicyBroken || r.notes.got[0].Severity != notify.Critical {
		t.Fatalf("got %+v", r.notes.got)
	}

	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "good"}
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 1 || r.notes.resolved[0] != KindPolicyBroken {
		t.Errorf("resolved = %q", r.notes.resolved)
	}

	// failing assertions in the live policy, tested once per policy version
	r.notes.reset()
	fake := &fakeManager{run: policy.TestRun{Ran: true, Assertions: []policy.Assertion{{Passed: true}, {Passed: false}}}}
	r.src.policy(t.Context(), "", "v2", fake)
	r.src.policy(t.Context(), "", "v2", fake)
	if fake.calls != 1 || len(r.notes.got) != 1 || r.notes.got[0].Kind != KindPolicyTests || !strings.Contains(r.notes.got[0].Body, "1 of 2") {
		t.Fatalf("calls %d, got %+v", fake.calls, r.notes.got)
	}

	fake.run = policy.TestRun{Ran: true, AllPassed: true}
	r.src.policy(t.Context(), "", "v3", fake)
	if len(r.notes.resolved) != 1 || !strings.HasPrefix(r.notes.resolved[0], KindPolicyTests) {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
}

type fakeManager struct {
	run   policy.TestRun
	calls int
}

func (f *fakeManager) RunTests(string) (policy.TestRun, error) {
	f.calls++
	return f.run, nil
}

func TestPreAuthKeysAndDatabaseSizeHourly(t *testing.T) {
	r := newRig(t)
	soon := r.clock.Add(2 * 24 * time.Hour)
	gone := r.clock.Add(-time.Hour)
	far := r.clock.Add(30 * 24 * time.Hour)
	pa := &fakePreAuth{keys: []hs.PreAuthKey{
		{ID: "11", User: "ci", Reusable: true, Expiry: &soon, Key: "hskey-auth-must-never-appear"},
		{ID: "12", User: "ci", Expiry: &gone},
		{ID: "13", User: "ci", Expiry: &far},
		{ID: "14", User: "ci", Used: true, Expiry: &soon},
	}}
	size := int64(DatabaseSizeWarning + 1)
	r.src.PreAuth = pa
	r.src.DatabaseSize = func() (int64, error) { return size, nil }

	r.src.Check(t.Context())
	var titles []string
	for _, e := range r.notes.got {
		titles = append(titles, e.Title)
		if strings.Contains(e.Title+e.Body, "hskey-") {
			t.Errorf("key material in %+v", e)
		}
	}
	if len(r.notes.got) != 3 || r.notes.got[0].Severity != notify.Info {
		t.Fatalf("got %q", titles)
	}
	if !strings.Contains(strings.Join(titles, "|"), "Pre-auth key 11 for ci expires ") || strings.Contains(strings.Join(titles, "|"), "expires in") ||
		!strings.Contains(strings.Join(titles, "|"), "Pre-auth key 12 for ci has expired") ||
		!strings.Contains(strings.Join(titles, "|"), "database is 512 MB") {
		t.Errorf("titles = %q", titles)
	}

	// not checked again within the hour
	pa.keys = nil
	size = 1
	r.clock = r.clock.Add(30 * time.Minute)
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 0 {
		t.Errorf("checked again too soon")
	}
	r.clock = r.clock.Add(time.Hour)
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 3 {
		t.Errorf("resolved = %q", r.notes.resolved)
	}
}

// End to end: an audit entry written through the store becomes a
// notification for the other admins, not for the one who acted.
func TestAuditHookToNotificationEndToEnd(t *testing.T) {
	r := newRig(t)
	actor := r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	other := r.user(t, "admin@example.com", store.RoleAdmin, store.AdmissionActive)

	svc := &notify.Service{Store: r.st, Log: r.src.Log, Now: r.src.Now}
	r.src.Notify = svc
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go r.src.Run(ctx, time.Hour)
	r.st.OnAudit(r.src.Observe)

	if err := r.st.Audit(t.Context(), store.AuditEntry{ActorUserID: &actor.ID, ActorLabel: actor.Email, Action: "policy.save", TargetType: "policy"}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n, _, _ := r.st.UnreadNotifications(t.Context(), other.ID); n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), other.ID); n != 1 {
		t.Fatalf("other admin unread = %d", n)
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), actor.ID); n != 0 {
		t.Errorf("the actor got their own action as unread")
	}
}

// --- regressions from the browser test ---

// Bug 2: saving an account without changing it raised account.changed and
// overwrote the merged title.
func TestNoOpAccountChangesRaiseNothing(t *testing.T) {
	r := newRig(t)
	actor := int64(3)
	linked := int64(4)
	for _, e := range []store.AuditEntry{
		{Action: "account.role", Before: mustJSON(map[string]string{"role": "network-admin"}), After: mustJSON(map[string]string{"role": "network-admin"})},
		{Action: "account.admission", Before: mustJSON("active"), After: mustJSON("active")},
		{Action: "account.link", Before: mustJSON(map[string]any{"headscaleUserId": linked}), After: mustJSON(map[string]any{"headscaleUserId": linked})},
	} {
		e.ActorUserID, e.ActorLabel, e.TargetID, e.TargetLabel = &actor, "ops@example.com", "9", "bob@example.com"
		r.src.HandleAudit(t.Context(), e)
	}
	if len(r.notes.got) != 0 {
		t.Errorf("no-op changes raised %+v", r.notes.got)
	}

	// a real change still does
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "account.link", ActorUserID: &actor, TargetID: "9",
		Before: mustJSON(map[string]any{}), After: mustJSON(map[string]any{"headscaleUserId": linked})})
	if len(r.notes.got) != 1 {
		t.Errorf("a real link change raised %d", len(r.notes.got))
	}
}

// Bug 3: auth events carried no actor, so an admin's own sign-in from a new
// address arrived unread and was mailed to them.
func TestOwnSignInIsTheActor(t *testing.T) {
	r := newRig(t)
	admin := r.user(t, "admin2@example.com", store.RoleAdmin, store.AdmissionActive)
	login := func(ip string) {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login", ActorUserID: &admin.ID, ActorLabel: admin.Email, IP: ip})
	}
	login("203.0.113.7")
	login("198.51.100.9")
	if len(r.notes.got) != 1 || r.notes.got[0].ActorUserID == nil || *r.notes.got[0].ActorUserID != admin.ID {
		t.Fatalf("got %+v", r.notes.got)
	}

	pending, _ := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "p", Email: "p@example.com"})
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login", ActorUserID: &pending.ID, ActorLabel: pending.Email, IP: "192.0.2.1"})
	if last := r.notes.got[len(r.notes.got)-1]; last.Kind != KindAccountPending || last.ActorUserID == nil || *last.ActorUserID != pending.ID {
		t.Errorf("pending = %+v", last)
	}
}

// Bug 3, end to end: the admin who signed in gets it read and not mailed; the
// other admin gets it unread and mailed.
func TestOwnSignInNotMailedEndToEnd(t *testing.T) {
	r := newRig(t)
	owner := r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	admin := r.user(t, "admin2@example.com", store.RoleAdmin, store.AdmissionActive)
	mail := &countingMailer{}
	svc := &notify.Service{Store: r.st, Log: r.src.Log, Now: r.src.Now, Mailer: mail}
	r.src.Notify = svc

	for _, ip := range []string{"203.0.113.7", "198.51.100.9"} {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login", ActorUserID: &admin.ID, ActorLabel: admin.Email, IP: ip})
	}
	svc.Deliver(t.Context())

	if n, _, _ := r.st.UnreadNotifications(t.Context(), admin.ID); n != 0 {
		t.Errorf("the admin who signed in has %d unread", n)
	}
	if n, _, _ := r.st.UnreadNotifications(t.Context(), owner.ID); n != 1 {
		t.Errorf("the owner has %d unread", n)
	}
	if len(mail.to) != 1 || mail.to[0] != "owner@example.com" {
		t.Errorf("mailed %q", mail.to)
	}
}

type countingMailer struct{ to []string }

func (m *countingMailer) Send(_ context.Context, to []string, _, _ string) error {
	m.to = append(m.to, to...)
	return nil
}

// Bug 4: six failed attempts showed as 2 occurrences.
func TestFailedLoginCountMatchesAttempts(t *testing.T) {
	r := newRig(t)
	r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	svc := &notify.Service{Store: r.st, Log: r.src.Log, Now: r.src.Now}
	r.src.Notify = svc

	for range 6 {
		r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login_failed", ActorLabel: "ops@example.com", IP: "203.0.113.7"})
		r.clock = r.clock.Add(30 * time.Second)
	}
	list, err := r.st.ListNotifications(t.Context(), 1, store.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 { // per address and per account
		t.Fatalf("got %d notifications", len(list))
	}
	for _, n := range list {
		if n.Occurrences != 6 {
			t.Errorf("%s: occurrences %d, want 6", n.Title, n.Occurrences)
		}
	}
}

// QA finding 1: a rejected key read as "unreachable" and pointed nowhere.
func TestHeadscaleDownNamesARejectedKey(t *testing.T) {
	r := newRig(t)
	r.tn.status = tailnet.ConnectionStatus{State: "stale", Reason: tailnet.ReasonUnauthorized}
	r.src.Check(t.Context())
	r.clock = r.clock.Add(HeadscaleDownAfter)
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 {
		t.Fatalf("got %+v", r.notes.got)
	}
	e := r.notes.got[0]
	if e.Kind != KindHeadscaleDown || e.Severity != notify.Critical || e.Title != "Headscale rejected Headboard's API key" ||
		e.Link != "/keys#apikeys" || !strings.Contains(e.Body, "HEADSCALE_API_KEY") || strings.Contains(e.Body, "Unauthorized") {
		t.Errorf("event = %+v", e)
	}

	for reason, title := range map[string]string{tailnet.ReasonUnreachable: "Headscale is unreachable", tailnet.ReasonError: "Headscale is failing"} {
		if got := downEvent(reason, "since x", "6 minutes"); got.Title != title || got.Link != "/devices" {
			t.Errorf("%s: %+v", reason, got)
		}
	}
}

func TestPasskeyChangesOnAdminAccountsAndClones(t *testing.T) {
	r := newRig(t)
	owner := r.user(t, "owner@example.com", store.RoleOwner, store.AdmissionActive)
	member := r.user(t, "member@example.com", store.RoleMember, store.AdmissionActive)

	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "passkey.add", ActorUserID: &owner.ID, ActorLabel: owner.Email,
		After: mustJSON(map[string]any{"passkey_id": 1, "name": "Laptop"})})
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindPasskeyChanged || r.notes.got[0].Severity != notify.Important ||
		r.notes.got[0].Title != "owner@example.com added a passkey" || *r.notes.got[0].ActorUserID != owner.ID {
		t.Fatalf("admin passkey add: %+v", r.notes.got)
	}

	r.notes.reset()
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "passkey.remove", ActorUserID: &owner.ID, ActorLabel: owner.Email})
	if len(r.notes.got) != 1 || r.notes.got[0].Title != "owner@example.com removed a passkey" {
		t.Errorf("admin passkey remove: %+v", r.notes.got)
	}

	// a member's own passkeys are theirs: audit only
	r.notes.reset()
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "passkey.add", ActorUserID: &member.ID, ActorLabel: member.Email})
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "passkey.rename", ActorUserID: &member.ID, ActorLabel: member.Email})
	if len(r.notes.got) != 0 {
		t.Errorf("member passkey noise: %+v", r.notes.got)
	}

	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "passkey.remove_all", ActorUserID: &owner.ID, ActorLabel: owner.Email,
		TargetID: "2", TargetLabel: member.Email, After: mustJSON(map[string]int{"removed": 2})})
	if len(r.notes.got) != 1 || r.notes.got[0].Title != "owner@example.com removed every passkey of member@example.com" || r.notes.got[0].Link != "/people" {
		t.Errorf("remove all: %+v", r.notes.got)
	}

	r.notes.reset()
	r.src.HandleAudit(t.Context(), store.AuditEntry{Action: "auth.login_failed", ActorUserID: &member.ID, ActorLabel: member.Email, IP: "203.0.113.7",
		After: mustJSON(map[string]string{"method": "passkey", "reason": "possible cloned key"})})
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindPasskeyClone || r.notes.got[0].Severity != notify.Critical ||
		!strings.Contains(r.notes.got[0].Title, "member@example.com") {
		t.Errorf("clone: %+v", r.notes.got)
	}
}

func TestServerOfflineThresholdAndMailCooldownAreSettings(t *testing.T) {
	r := newRig(t)
	seen := r.clock.Add(-45 * time.Minute)
	offline := false
	laptop := node(7, "desk-laptop")
	laptop.Tags = []string{"tag:server"}
	laptop.IsOnline, laptop.LastSeen = &offline, &seen
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{laptop}}
	r.src.Important = func(context.Context) (map[uint64]bool, error) { return map[uint64]bool{7: true}, nil }

	// 45 minutes offline is past the 30m default
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 || r.notes.got[0].Kind != KindServerOffline {
		t.Fatalf("default threshold: %+v", r.notes.got)
	}

	// raised to an hour, the same device is not reported yet
	r.notes.reset()
	r2 := newRig(t)
	r2.src.ServerOfflineAfter = time.Hour
	seen2 := r2.clock.Add(-45 * time.Minute)
	laptop.LastSeen = &seen2
	r2.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{laptop}}
	r2.src.Check(t.Context())
	if len(r2.notes.got) != 0 {
		t.Fatalf("1h threshold reported after 45m: %+v", r2.notes.got)
	}

	if got := notify.RuleFor(KindServerOffline).MailCooldown; got != ServerOfflineMailCooldown {
		t.Errorf("default cooldown %s", got)
	}
	SetServerOfflineMailCooldown(0)
	t.Cleanup(func() { SetServerOfflineMailCooldown(ServerOfflineMailCooldown) })
	if r := notify.RuleFor(KindServerOffline); r.MailCooldown != 0 || r.HourlyCap != 20 || r.Window != untilResolved {
		t.Errorf("rule after setting 0: %+v", r)
	}
}

func TestServerOfflineCanBeInfo(t *testing.T) {
	for _, tt := range []struct{ setting, want string }{{"", notify.Important}, {notify.Info, notify.Info}} {
		r := newRig(t)
		setting := tt.setting
		r.src.ServerOfflineSeverity = func() string { return setting }
		r.src.Important = func(context.Context) (map[uint64]bool, error) { return map[uint64]bool{8: true}, nil }
		seen := r.clock.Add(-2 * time.Hour)
		offline := false
		n := node(8, "desk-pc")
		n.Tags = []string{"tag:server"}
		n.IsOnline, n.LastSeen = &offline, &seen
		r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{n}}
		r.src.Check(t.Context())
		if len(r.notes.got) != 1 || r.notes.got[0].Severity != tt.want {
			t.Errorf("setting %q: %+v", tt.setting, r.notes.got)
		}
	}
}

func TestKindListCoversEveryKindOnce(t *testing.T) {
	ks := Kinds()
	if len(ks) != 24 {
		t.Fatalf("%d kinds, want 24", len(ks))
	}
	seen := map[string]bool{}
	count := map[string]int{}
	for _, k := range ks {
		if seen[k.Kind] {
			t.Errorf("%s listed twice", k.Kind)
		}
		seen[k.Kind] = true
		count[k.Severity]++
		if k.Label == "" || k.Description == "" || strings.Contains(k.Description, "\n") {
			t.Errorf("%s: label %q description %q", k.Kind, k.Label, k.Description)
		}
	}
	if count[notify.Critical] != 7 || count[notify.Important] != 13 || count[notify.Info] != 4 {
		t.Errorf("per severity %v", count)
	}
	if seen[notify.KindMailFailing] {
		t.Error("the in-app-only mail failure kind is listed")
	}
	for _, kind := range []string{KindFailedLogins, KindSudoLocked, KindNewSource, KindAccountPending, KindAccountChanged,
		KindAPIKeyChanged, KindPreAuthChanged, KindPolicySaved, KindPolicyBroken, KindPolicyTests, KindDeviceChanged,
		KindRoutesPending, KindHeadscaleDown, KindHeadscaleBack, KindVersionMismatch, KindNodeExpiring, KindServerOffline,
		KindPreAuthExpiring, KindDatabaseSize, KindPasskeyChanged, KindPasskeyClone, KindUserDuplicate, KindUserMerged, keyreminder.Kind} {
		if _, ok := LookupKind(kind); !ok {
			t.Errorf("%s missing", kind)
		}
	}
	if _, ok := LookupKind("x.unknown"); ok {
		t.Error("unknown kind found")
	}
}

func TestServerOfflineIsListedUnderItsConfiguredSeverity(t *testing.T) {
	t.Cleanup(func() { SetServerOfflineSeverity(notify.Important) })
	if k, _ := LookupKind(KindServerOffline); k.Severity != notify.Important {
		t.Errorf("default %s", k.Severity)
	}
	SetServerOfflineSeverity(notify.Info)
	if k, _ := LookupKind(KindServerOffline); k.Severity != notify.Info {
		t.Errorf("info %s", k.Severity)
	}
}

// An alert raised by an earlier run of the process is still open in the
// database. If its cause went away while the process was down, or the rule
// that raised it changed, the first pass must close it: nothing else will.
func TestAlertsOpenBeforeARestartAreSettled(t *testing.T) {
	r := newRig(t)
	seen := r.clock.Add(-2 * time.Hour)
	offline := false
	still := node(4, "db")
	still.IsOnline, still.LastSeen = &offline, &seen
	back := node(5, "web")
	on := true
	back.IsOnline = &on

	r.src.Important = func(context.Context) (map[uint64]bool, error) { return map[uint64]bool{4: true, 5: true}, nil }
	reads := 0
	r.src.OpenKeys = func(context.Context) ([]string, error) {
		reads++

		return []string{KindServerOffline + ":4", KindServerOffline + ":5", KindServerOffline + ":9"}, nil
	}
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Nodes: []types.Node{still, back}}
	r.src.Check(t.Context())
	r.src.Check(t.Context())

	// db is still offline: its open alert stands and is not raised a second time.
	for _, e := range r.notes.got {
		if e.Kind == KindServerOffline {
			t.Errorf("raised again: %+v", e)
		}
	}
	// web came back, and device 9 no longer exists: both are closed, once.
	want := map[string]bool{KindServerOffline + ":5": true, KindServerOffline + ":9": true}
	for _, k := range r.notes.resolved {
		if !want[k] {
			t.Errorf("resolved %q, which should stay open or was resolved twice", k)
		}
		delete(want, k)
	}
	if len(want) != 0 {
		t.Errorf("left open: %v", want)
	}
	if reads != 1 {
		t.Errorf("open keys read %d times, want once", reads)
	}
}
