package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/go-chi/chi/v5"
	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/sshsync"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

type fakeSnapshots struct {
	snap  *tailnet.Snapshot
	state string
}

func (f fakeSnapshots) Current() (*tailnet.Snapshot, error) { return f.snap, nil }
func (f fakeSnapshots) ConnectionStatus() tailnet.ConnectionStatus {
	return tailnet.ConnectionStatus{State: f.state}
}

func agentFixture(t *testing.T) (sshAgentAPI, string, *store.Store) {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	raw, hash, _ := newAgentToken()
	a, _ := st.CreateSSHAgent(t.Context(), "pve1", hash)
	owner, _ := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "i", OIDCSubject: "s", Email: "o@x"})
	st.ApproveSSHTarget(t.Context(), store.SSHTarget{HostName: "app", AgentID: a.ID, TargetRef: "105", ApprovedIP: "192.0.2.10"}, owner.ID)
	st.SetSSHRow(t.Context(), "app", "sysadmin", []uint64{1})
	st.AddSSHKey(t.Context(), store.SSHKey{HeadscaleUserID: 1, PublicKey: "ssh-ed25519 AAAA1", Fingerprint: "SHA256:1"}, owner.ID)

	alice := types.User{Name: "alice"}
	alice.ID = 1
	snap := &tailnet.Snapshot{
		Users:    []types.User{alice},
		Policy:   hs.Policy{HuJSON: `{"hosts": {"app": "192.0.2.10"}}`},
		Revision: 3,
	}

	return sshAgentAPI{store: st, snapshots: fakeSnapshots{snap: snap, state: "connected"}}, raw, st
}

func status(err error) int {
	var se huma.StatusError
	if errors.As(err, &se) {
		return se.GetStatus()
	}
	return 0
}

func TestSyncReturnsDesiredStateAndETag(t *testing.T) {
	h, raw, _ := agentFixture(t)

	out, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}
	if out.ETag == "" || out.Body.Protocol != sshsync.Protocol || len(out.Body.Targets) != 1 {
		t.Fatalf("out = %+v", out)
	}
	if got := out.Body.Targets[0].Users["sysadmin"]; len(got) != 1 || got[0] != "ssh-ed25519 AAAA1 alice" {
		t.Fatalf("sysadmin = %q", got)
	}

	_, err = h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: out.ETag})
	if status(err) != http.StatusNotModified {
		t.Fatalf("same ETag err = %v", err)
	}
}

func TestSyncRejectsBadToken(t *testing.T) {
	h, _, _ := agentFixture(t)

	for _, hdr := range []string{"", "Bearer hbk_wrong", "Bearer nothbk"} {
		if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: hdr}); status(err) != http.StatusUnauthorized {
			t.Errorf("%q err = %v", hdr, err)
		}
	}
}

func TestSyncRefusesStaleSnapshot(t *testing.T) {
	h, raw, _ := agentFixture(t)
	f := h.snapshots.(fakeSnapshots)
	f.state = "stale"
	h.snapshots = f

	if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw}); status(err) != http.StatusServiceUnavailable {
		t.Fatalf("stale err = %v", err)
	}
}

func TestSyncRefusesUnparseablePolicy(t *testing.T) {
	h, raw, _ := agentFixture(t)
	f := h.snapshots.(fakeSnapshots)
	f.snap = &tailnet.Snapshot{Policy: hs.Policy{HuJSON: `{"hosts": `}}
	h.snapshots = f

	if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw}); status(err) != http.StatusServiceUnavailable {
		t.Fatalf("broken policy err = %v", err)
	}
}

func TestReportRecordsAppliedAndDropsInvalidUnixUsers(t *testing.T) {
	h, raw, st := agentFixture(t)

	in := &agentReportInput{Authorization: "Bearer " + raw}
	in.Body = sshsync.Report{
		Mode:    "proxmox",
		Version: "1.0.0",
		Applied: []sshsync.Pair{{Ref: "105", UnixUser: "sysadmin"}, {Ref: "105", UnixUser: "../root"}},
	}
	if _, err := h.report(t.Context(), in); err != nil {
		t.Fatal(err)
	}

	m, _ := st.ListSSHManaged(t.Context())
	if len(m) != 1 || m[0].UnixUser != "sysadmin" {
		t.Fatalf("managed = %+v", m)
	}
}

func TestAgentBinaryHandlerServesOnlyKnownArches(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "headboard-agent-linux-amd64"), []byte("ELF"), 0o644)

	r := chi.NewRouter()
	r.Get("/api/ssh/agent/bin/{arch}", agentBinaryHandler(dir))

	for path, want := range map[string]int{
		"/api/ssh/agent/bin/amd64":             http.StatusOK,
		"/api/ssh/agent/bin/arm64":             http.StatusNotFound,
		"/api/ssh/agent/bin/..%2Fetc%2Fpasswd": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestInstallScriptRefusesHTTP(t *testing.T) {
	rec := httptest.NewRecorder()
	installScriptHandler()(rec, httptest.NewRequest(http.MethodGet, "/api/ssh/agent/install.sh", nil))

	body := rec.Body.String()
	for _, want := range []string{"https://*)", "--proto '=https'", "/dev/tty", "systemctl enable headboard-agent"} {
		if !strings.Contains(body, want) {
			t.Errorf("installer lacks %q", want)
		}
	}
}

func TestReportDropsUnsafeRefs(t *testing.T) {
	h, raw, st := agentFixture(t)

	in := &agentReportInput{Authorization: "Bearer " + raw}
	in.Body = sshsync.Report{Mode: "proxmox", Applied: []sshsync.Pair{{Ref: "105'; reboot; '", UnixUser: "deploy"}}}
	if _, err := h.report(t.Context(), in); err != nil {
		t.Fatal(err)
	}

	if m, _ := st.ListSSHManaged(t.Context()); len(m) != 0 {
		t.Fatalf("managed = %+v", m)
	}
}

// addKey gives alice a second key, which changes what the fixture's agent
// must hold.
func addKey(t *testing.T, st *store.Store) {
	t.Helper()

	// Error, not Fatal: some tests call this from a second goroutine.
	owner, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "i", OIDCSubject: "s", Email: "o@x"})
	if err != nil {
		t.Error(err)

		return
	}
	if _, err := st.AddSSHKey(t.Context(), store.SSHKey{HeadscaleUserID: 1, PublicKey: "ssh-ed25519 AAAA2", Fingerprint: "SHA256:2"}, owner.ID); err != nil {
		t.Error(err)
	}
}

// The ETag names what the agent must hold, so it is still good after a
// restart when nothing changed, and never good once something did.
func TestSyncETagFollowsTheStateAcrossRestarts(t *testing.T) {
	h, raw, st := agentFixture(t)

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	restarted := sshAgentAPI{store: st, snapshots: h.snapshots}
	if _, err := restarted.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag}); status(err) != http.StatusNotModified {
		t.Fatalf("status %d after a restart with nothing changed, want 304", status(err))
	}

	addKey(t, st)

	after, err := restarted.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag})
	if err != nil || after.ETag == before.ETag {
		t.Fatalf("a changed key kept the ETag: %v", err)
	}
}

// A device going online moves the tailnet revision. That is no reason for an
// agent to read every authorized_keys on its host again.
func TestSyncIgnoresTailnetChangesThatDoNotTouchItsKeys(t *testing.T) {
	h, raw, _ := agentFixture(t)

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	moved := *h.snapshots.(fakeSnapshots).snap
	moved.Revision += 7
	h.snapshots = fakeSnapshots{snap: &moved, state: "connected"}

	if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag}); status(err) != http.StatusNotModified {
		t.Fatalf("status %d after an unrelated tailnet change, want 304", status(err))
	}
}

func TestHeldSyncAnswersAsSoonAsTheAgentsKeysChange(t *testing.T) {
	h, raw, st := agentFixture(t)
	h.tick = 10 * time.Millisecond

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		time.Sleep(60 * time.Millisecond)
		addKey(t, st)
	}()

	started := time.Now()
	after, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag, Wait: 20})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("the held sync took %s to notice a new key", took)
	}
	if after.ETag == before.ETag || len(after.Body.Targets[0].Users["sysadmin"]) != 2 || after.Wait == "" {
		t.Fatalf("after = %+v", after)
	}
}

func TestHeldSyncEndsWithA304ThatSaysHeadboardWaits(t *testing.T) {
	h, raw, _ := agentFixture(t)
	h.tick = 10 * time.Millisecond

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	_, err = h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag, Wait: 1})
	if status(err) != http.StatusNotModified {
		t.Fatalf("status %d, want 304", status(err))
	}
	if took := time.Since(started); took < 900*time.Millisecond {
		t.Fatalf("answered after %s; the sync was not held for the second it was given", took)
	}

	var withHeaders huma.HeadersError
	if !errors.As(err, &withHeaders) || withHeaders.GetHeaders().Get(waitHeader) == "" {
		t.Fatal("the 304 does not tell the agent that Headboard holds syncs")
	}
}

// A held sync ends with the request: an agent that went away must not keep
// a goroutine ticking.
func TestHeldSyncStopsWhenTheRequestEnds(t *testing.T) {
	h, raw, _ := agentFixture(t)
	h.tick = 10 * time.Millisecond

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()

	started := time.Now()
	_, _ = h.sync(ctx, &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag, Wait: 20})
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("the sync ran %s past a cancelled request", took)
	}
}

// An idle agent sends no report, so the sync itself is what keeps it online.
func TestSyncRecordsThatTheAgentWasHeardFrom(t *testing.T) {
	h, raw, st := agentFixture(t)

	if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw}); err != nil {
		t.Fatal(err)
	}

	agents, err := st.ListSSHAgents(t.Context())
	if err != nil || len(agents) != 1 || agents[0].LastSeenAt == nil {
		t.Fatalf("agents = %+v, %v; want a last-seen time from the sync alone", agents, err)
	}
}

func TestScanIsAskedForAtMostOnceAMinute(t *testing.T) {
	var e scanEpoch
	now := time.Now()

	e.request(now)
	first := e.value()
	e.request(now.Add(scanEvery - time.Second))
	if e.value() != first {
		t.Fatal("a second look within the minute asked for another scan")
	}

	e.request(now.Add(scanEvery))
	if e.value() == first {
		t.Fatal("a look a minute later asked for no scan")
	}
}

// The shell reads SSH access on every page. If that asked for a scan, agents
// would look at their hosts every minute whenever Headboard is open anywhere.
func TestReadingSSHAccessAsksForNoScan(t *testing.T) {
	_, _, st := agentFixture(t)

	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st})
	}

	owner := auth.WithPrincipal(t.Context(), auth.Principal{User: store.User{ID: 1, Role: store.RoleOwner, Admission: store.AdmissionActive, PinHash: "set"}})
	before := sshScans.value()

	// This fixture has no tailnet watcher, so the read gets past the role
	// check and then has nothing to read from. What matters is that getting
	// that far moved nothing.
	func() {
		defer func() { _ = recover() }()
		api.DoCtx(owner, http.MethodGet, "/api/ssh/access")
	}()
	if sshScans.value() != before {
		t.Fatal("reading SSH access asked the agents for a scan")
	}

	// Far enough from any earlier request in this test binary to count.
	sshScans.mu.Lock()
	sshScans.last = time.Time{}
	sshScans.mu.Unlock()

	if resp := api.DoCtx(owner, http.MethodPost, "/api/ssh/scan"); resp.Code != http.StatusNoContent {
		t.Fatalf("POST /api/ssh/scan = %d: %s", resp.Code, resp.Body.String())
	}
	if sshScans.value() == before {
		t.Fatal("the scan request did not move the epoch")
	}
}

// Asking for a scan wakes the agents: it has to show in the ETag.
func TestAScanRequestChangesTheETag(t *testing.T) {
	h, raw, _ := agentFixture(t)

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
	if err != nil {
		t.Fatal(err)
	}

	sshScans.request(time.Now().Add(2 * scanEvery))

	after, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw, IfNoneMatch: before.ETag})
	if err != nil || after.ETag == before.ETag {
		t.Fatalf("the ETag did not move with the scan request: %v", err)
	}
}

func TestInstallScriptRestoresEchoOnInterrupt(t *testing.T) {
	script := string(installScript)
	trap := strings.Index(script, "trap 'stty echo </dev/tty")
	off := strings.Index(script, "stty -echo")
	if trap < 0 || trap > off {
		t.Fatal("echo is turned off before a trap restores it on Ctrl-C")
	}
}

func TestInstallScriptTakesTokenFromEnvironment(t *testing.T) {
	script := string(installScript)
	env := strings.Index(script, `token=${HEADBOARD_AGENT_TOKEN:-}`)
	prompt := strings.Index(script, "Agent token (hbk_...)")
	if env < 0 || prompt < 0 || env > prompt {
		t.Fatal("installer must read HEADBOARD_AGENT_TOKEN before falling back to the prompt")
	}
}

// Re-running the installer is how an agent is upgraded or re-tokened, so it
// must restart a unit that is already running, not only start a stopped one.
// The installer must not carry its own copy of the unit: the agent's copy is
// the one `headboard-agent update` keeps current.
func TestInstallScriptTakesTheUnitFromTheAgent(t *testing.T) {
	script := string(installScript)
	if !strings.Contains(script, "/usr/local/bin/headboard-agent unit > /etc/systemd/system/headboard-agent.service") {
		t.Fatal("install.sh does not write the unit the agent carries")
	}
	if strings.Contains(script, "[Service]") {
		t.Fatal("install.sh still has a unit of its own")
	}
}

func TestInstallScriptRestartsTheAgent(t *testing.T) {
	if !strings.Contains(string(installScript), "systemctl restart headboard-agent") {
		t.Fatal("installer does not restart an already running agent")
	}
}

// A valid policy that lost its hosts block, or a Headscale answering with no
// users, would turn every binding into a clear. That is far likelier to be a
// mistake than an intent, so sync refuses rather than revoke every server.
func TestSyncRefusesAnEmptyWorldThatWouldRevokeEverything(t *testing.T) {
	for name, mutate := range map[string]func(*tailnet.Snapshot){
		"no hosts": func(s *tailnet.Snapshot) { s.Policy = hs.Policy{HuJSON: `{"acls": []}`} },
		"no users": func(s *tailnet.Snapshot) { s.Users = nil },
	} {
		t.Run(name, func(t *testing.T) {
			h, raw, _ := agentFixture(t)
			snap := *h.snapshots.(fakeSnapshots).snap
			mutate(&snap)
			h.snapshots = fakeSnapshots{snap: &snap, state: "connected"}

			_, err := h.sync(t.Context(), &agentSyncInput{Authorization: "Bearer " + raw})
			if status(err) != http.StatusServiceUnavailable {
				t.Fatalf("err = %v, want 503", err)
			}
		})
	}
}

// Uninstall asks what it wrote, clears it, then retires. The agent and its
// token go only when nothing it wrote is left on any server.
func TestAgentRetiresOnlyAfterClearingEverythingItWrote(t *testing.T) {
	h, raw, st := agentFixture(t)
	auth := "Bearer " + raw

	rep := &agentReportInput{Authorization: auth}
	rep.Body = sshsync.Report{Mode: "proxmox", Applied: []sshsync.Pair{{Ref: "105", UnixUser: "sysadmin"}, {Ref: "106", UnixUser: "ops"}}}
	if _, err := h.report(t.Context(), rep); err != nil {
		t.Fatal(err)
	}

	got, err := h.managed(t.Context(), &agentAuthInput{Authorization: auth})
	if err != nil || len(got.Body.Managed) != 2 {
		t.Fatalf("managed = %+v, %v", got, err)
	}

	in := &agentRetireInput{Authorization: auth}
	in.Body.Cleared = []sshsync.Pair{{Ref: "105", UnixUser: "sysadmin"}}
	out, err := h.retire(t.Context(), in)
	if err != nil || out.Body.Retired || len(out.Body.Remaining) != 1 || out.Body.Remaining[0].Ref != "106" {
		t.Fatalf("partial retire = %+v, %v", out, err)
	}

	in.Body.Cleared = []sshsync.Pair{{Ref: "106", UnixUser: "ops"}}
	out, err = h.retire(t.Context(), in)
	if err != nil || !out.Body.Retired {
		t.Fatalf("retire = %+v, %v", out, err)
	}

	if _, err := h.sync(t.Context(), &agentSyncInput{Authorization: auth}); status(err) != http.StatusUnauthorized {
		t.Fatalf("token still works after retire: %v", err)
	}
	if ts, _ := st.ListSSHTargets(t.Context()); len(ts) != 0 {
		t.Fatalf("bindings left behind: %+v", ts)
	}
	if e, _ := st.ListAudit(t.Context(), store.AuditFilter{Action: "ssh_agent.retire"}); len(e) != 1 || e[0].ActorLabel != "agent:pve1" {
		t.Fatalf("retire audit = %+v", e)
	}
}

// The token is written into a key=value config, so a newline in it would add
// a line of its own (a second url=, say). The installer's check is run here
// for real, cut out of the script by its markers.
func TestInstallScriptAcceptsOnlyWellFormedTokens(t *testing.T) {
	script := string(installScript)
	start, end := strings.Index(script, "# token-check:begin"), strings.Index(script, "# token-check:end")
	if start < 0 || end < start {
		t.Fatal("token check markers missing")
	}
	check := script[start:end]

	for token, ok := range map[string]bool{
		"hbk_e1FVwJ2n-_X9":                 true,
		"hbk_":                             false,
		"hbk_ab\nurl=https://evil.example": false,
		"hbk_ab cd":                        false,
		"nope":                             false,
	} {
		err := exec.Command("sh", "-c", "token=$1\n"+check+"echo ok", "sh", token).Run()
		if (err == nil) != ok {
			t.Errorf("token %q: accepted = %v, want %v", token, err == nil, ok)
		}
	}
}

// Written through a temp file and installed 0600 in one step, so the token is
// never in a file other users can read, even for a moment or on a re-run.
func TestInstallScriptWritesTheConfigPrivately(t *testing.T) {
	if !strings.Contains(string(installScript), "install -m 0600 \"$cfg\" /etc/headboard-agent/config") {
		t.Fatal("config is not installed with mode 0600")
	}
}

// Guest-reported text is stored and shown to admins; the schema bounds each
// field rather than leaning on the 64 KiB body cap alone.
func TestReportSchemaBoundsGuestReportedFields(t *testing.T) {
	h, raw, _ := agentFixture(t)
	_, api := humatest.New(t)
	h.register(api)

	report := func(extra map[string]any) map[string]any {
		b := map[string]any{"mode": "proxmox", "version": "1.0.0", "protocol": sshsync.Protocol}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}

	ok := api.Post("/api/ssh/agent/report", "Authorization: Bearer "+raw, report(map[string]any{
		"discovered": []any{map[string]any{"ref": "105", "hostname": "app-1", "ips": []string{"192.0.2.10"}}},
		"warnings":   []any{map[string]any{"ref": "105", "message": "fine"}},
		// The most an agent ever sends: the schema and the agent's cap must agree.
		"unmanaged": []any{map[string]any{"ref": "105", "unix_user": "sysadmin", "keys": sshsync.MaxUnmanagedKeys}},
	}))
	if ok.Code != http.StatusNoContent {
		t.Fatalf("a well-formed report got %d: %s", ok.Code, ok.Body.String())
	}

	ips := make([]string, 40)
	for i := range ips {
		ips[i] = "192.0.2.1"
	}
	for name, extra := range map[string]map[string]any{
		"hostname": {"discovered": []any{map[string]any{"ref": "105", "hostname": strings.Repeat("h", 300)}}},
		"ips":      {"discovered": []any{map[string]any{"ref": "105", "hostname": "a", "ips": ips}}},
		"message":  {"warnings": []any{map[string]any{"ref": "105", "message": strings.Repeat("m", 3000)}}},
		"keys":     {"unmanaged": []any{map[string]any{"ref": "105", "unix_user": "sysadmin", "keys": sshsync.MaxUnmanagedKeys + 1}}},
		"user":     {"unmanaged": []any{map[string]any{"ref": "105", "unix_user": strings.Repeat("u", 40), "keys": 1}}},
	} {
		resp := api.Post("/api/ssh/agent/report", "Authorization: Bearer "+raw, report(extra))
		if resp.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, want 422", name, resp.Code)
		}
	}
}

// An agent suspending a binding changes who can log in; it is recorded like
// an admin's change, under the agent's name.
func TestReportedMismatchIsAudited(t *testing.T) {
	h, raw, st := agentFixture(t)

	in := &agentReportInput{Authorization: "Bearer " + raw}
	in.Body = sshsync.Report{Mode: "proxmox", Mismatched: []string{"105"}}
	if _, err := h.report(t.Context(), in); err != nil {
		t.Fatal(err)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{})
	found := false
	for _, e := range entries {
		found = found || (e.Action == "ssh_target.suspend" && e.ActorLabel == "agent:pve1" && strings.Contains(string(e.After), "app"))
	}
	if !found {
		t.Fatalf("no suspension audit entry in %+v", entries)
	}
}

// A request to update reaches the agent through its sync, wakes it like a key
// change does, and stops being passed on once the agent runs the version.
func TestSyncPassesOnARequestToUpdate(t *testing.T) {
	h, raw, st := agentFixture(t)
	h.version = "2.0.0"
	auth := "Bearer " + raw

	before, err := h.sync(t.Context(), &agentSyncInput{Authorization: auth, UserAgent: "headboard-agent/1.0.0"})
	if err != nil || before.Body.Update {
		t.Fatalf("before any request: update %v, err %v", before.Body.Update, err)
	}

	agent, _ := st.SSHAgentByTokenHash(t.Context(), hashAgentToken(raw))
	if err := st.SetSSHAgentUpdate(t.Context(), agent.ID, true); err != nil {
		t.Fatal(err)
	}

	asked, err := h.sync(t.Context(), &agentSyncInput{Authorization: auth, UserAgent: "headboard-agent/1.0.0", IfNoneMatch: before.ETag})
	if err != nil || !asked.Body.Update || asked.ETag == before.ETag {
		t.Fatalf("after the request: %+v, %v; want update and a new ETag", asked, err)
	}

	// The restarted agent says what it runs before it has reported anything.
	current, err := h.sync(t.Context(), &agentSyncInput{Authorization: auth, UserAgent: "headboard-agent/2.0.0"})
	if err != nil || current.Body.Update {
		t.Fatalf("an agent already on 2.0.0 was told to update again: %v", err)
	}
}

func TestARequestToUpdateIsDroppedAfterAWhile(t *testing.T) {
	now := time.Now()
	fresh, stale := now.Add(-time.Minute), now.Add(-updateRequestLife-time.Second)

	if !updateWanted(store.SSHAgent{Version: "1.0.0", UpdateRequestedAt: &fresh}, "", "2.0.0", now) {
		t.Fatal("a request from a minute ago is not passed on")
	}
	if updateWanted(store.SSHAgent{Version: "1.0.0", UpdateRequestedAt: &stale}, "", "2.0.0", now) {
		t.Fatal("a stale request is still passed on: a host that comes back later would update by surprise")
	}
	if updateWanted(store.SSHAgent{Version: "2.0.0", UpdateRequestedAt: &fresh}, "", "2.0.0", now) {
		t.Fatal("an agent on the served version is told to update")
	}
	if updateWanted(store.SSHAgent{Version: "1.0.0"}, "", "2.0.0", now) {
		t.Fatal("an agent nobody asked is told to update")
	}
}

func TestAgentVersionComesFromItsUserAgent(t *testing.T) {
	for ua, want := range map[string]string{
		"headboard-agent/1.2.3": "1.2.3",
		"headboard-agent/dev":   "dev",
		"Go-http-client/2.0":    "",
		"":                      "",
		"headboard-agent/" + strings.Repeat("9", 80): "",
	} {
		if got := agentVersion(ua); got != want {
			t.Errorf("agentVersion(%q) = %q, want %q", ua, got, want)
		}
	}
}

// The report that carries the new version is what ends the request.
func TestAReportOfTheNewVersionEndsTheRequestToUpdate(t *testing.T) {
	h, raw, st := agentFixture(t)
	h.version = "2.0.0"

	agent, _ := st.SSHAgentByTokenHash(t.Context(), hashAgentToken(raw))
	if err := st.SetSSHAgentUpdate(t.Context(), agent.ID, true); err != nil {
		t.Fatal(err)
	}

	report := func(version string) {
		t.Helper()

		in := &agentReportInput{Authorization: "Bearer " + raw}
		in.Body = sshsync.Report{Mode: "proxmox", Version: version}
		if _, err := h.report(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	}

	report("1.0.0")
	if a, _ := st.SSHAgentByTokenHash(t.Context(), hashAgentToken(raw)); a.UpdateRequestedAt == nil {
		t.Fatal("a report of the old version ended the request")
	}

	report("2.0.0")
	if a, _ := st.SSHAgentByTokenHash(t.Context(), hashAgentToken(raw)); a.UpdateRequestedAt != nil {
		t.Fatal("the request is still open after the agent reported 2.0.0")
	}

	entries, err := st.ListAudit(t.Context(), store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, e := range entries {
		found = found || e.Action == "ssh_agent.updated"
	}
	if !found {
		t.Fatal("the finished update is not in the audit log")
	}
}
