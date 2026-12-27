package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/jemang/headboard/internal/sshsync"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

//go:embed ssh_agent_install.sh
var installScript []byte

// snapshotSource is the part of *tailnet.Watcher the agent API needs, so
// tests can supply a snapshot without polling a Headscale.
type snapshotSource interface {
	Current() (*tailnet.Snapshot, error)
	ConnectionStatus() tailnet.ConnectionStatus
}

const (
	// maxAgentWait is how long a sync may be held open. It stays under the
	// 30 s request timeout and the read timeouts of common reverse proxies.
	maxAgentWait = 25 * time.Second
	// agentSeenEvery spaces the last-seen writes of an idle agent, which asks
	// several times a minute and has nothing else to say.
	agentSeenEvery = 2 * time.Minute
	// scanEvery is how often looking at SSH access may wake every agent to
	// look at its host again.
	scanEvery = time.Minute
	// updateRequestLife is how long a request to update is passed on. An
	// agent that has not acted by then is not going to: the request is
	// dropped so a host that comes back days later is not updated by surprise.
	updateRequestLife = 15 * time.Minute
)

// waitHeader tells an agent this Headboard holds a sync open until something
// changes, so it may ask again at once instead of sleeping between polls.
const waitHeader = "X-Headboard-Wait"

type sshAgentAPI struct {
	store     *store.Store
	snapshots snapshotSource

	// tick is how often a held sync looks for a change. Zero means a second.
	tick time.Duration
	// version is the Headboard version, which is also the agent it serves.
	version string
}

// updateWanted reports whether an agent should be told to update: someone
// asked, not long ago, and it does not run this version yet. running is the
// version the agent says it runs right now, when it said so.
func updateWanted(a store.SSHAgent, running, version string, now time.Time) bool {
	if running == "" {
		running = a.Version
	}

	return a.UpdateRequestedAt != nil && now.Sub(*a.UpdateRequestedAt) < updateRequestLife && running != version
}

// agentVersion reads "headboard-agent/1.2.3" from a User-Agent. An agent
// from before it sent one gives "".
func agentVersion(userAgent string) string {
	v, ok := strings.CutPrefix(userAgent, "headboard-agent/")
	if !ok || len(v) > 64 {
		return ""
	}

	return v
}

// scanEpoch is part of every agent's ETag. Moving it wakes the agents to
// discover and report, which is how a new container shows up while someone
// is looking; nobody looking, nobody scanning.
type scanEpoch struct {
	mu   sync.Mutex
	n    uint64
	last time.Time
}

func (e *scanEpoch) value() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.n
}

func (e *scanEpoch) request(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if now.Sub(e.last) >= scanEvery {
		e.n++
		e.last = now
	}
}

// sshScans starts at a random value, so every agent looks at its host once
// after Headboard restarts.
var sshScans = func() *scanEpoch {
	seed := make([]byte, 4)
	_, _ = rand.Read(seed)

	return &scanEpoch{n: uint64(binary.BigEndian.Uint32(seed))}
}()

type agentSyncInput struct {
	Authorization string `header:"Authorization"`
	IfNoneMatch   string `header:"If-None-Match"`
	UserAgent     string `header:"User-Agent"`
	Wait          int    `query:"wait" minimum:"0" maximum:"60" doc:"Seconds to hold the request while the ETag is still current. Capped by the server."`
}

type agentSyncOutput struct {
	ETag         string `header:"ETag"`
	CacheControl string `header:"Cache-Control"`
	Wait         string `header:"X-Headboard-Wait"`
	Body         sshsync.SyncResponse
}

type agentReportInput struct {
	Authorization string `header:"Authorization"`
	Body          sshsync.Report
}

func (h sshAgentAPI) agent(ctx context.Context, header string) (store.SSHAgent, error) {
	raw, ok := bearerToken(header)
	if !ok {
		return store.SSHAgent{}, huma.Error401Unauthorized("agent token required")
	}

	a, err := h.store.SSHAgentByTokenHash(ctx, hashAgentToken(raw))
	if errors.Is(err, store.ErrNotFound) {
		return store.SSHAgent{}, huma.Error401Unauthorized("agent token is not valid")
	}
	if err != nil {
		return store.SSHAgent{}, huma.Error500InternalServerError("could not check the token", err)
	}

	return a, nil
}

// changeKey is cheap to read and moves whenever an agent's desired state can
// have moved. It says when to recompute, never what the answer is.
type changeKey struct {
	rev      int64
	snapshot uint64
	scan     uint64
}

func (h sshAgentAPI) changeKey(ctx context.Context) (changeKey, error) {
	snap, err := h.snapshots.Current()
	if err != nil || snap == nil {
		return changeKey{}, huma.Error503ServiceUnavailable("headscale state is not available yet")
	}

	rev, err := h.store.SSHRevision(ctx)
	if err != nil {
		return changeKey{}, huma.Error500InternalServerError("could not read the revision", err)
	}

	return changeKey{rev: rev, snapshot: snap.Revision, scan: sshScans.value()}, nil
}

// desired is what the agent must hold now, and the ETag that names it. The
// ETag is a hash of that agent's own targets: a device going online, or a
// change on another agent's servers, leaves it as it was. A stale or
// unreadable snapshot is a 503, never an empty answer, so an outage cannot
// read as "revoke everything".
func (h sshAgentAPI) desired(ctx context.Context, agent store.SSHAgent, key changeKey, update bool) (string, []sshsync.Target, error) {
	if h.snapshots.ConnectionStatus().State != "connected" {
		return "", nil, huma.Error503ServiceUnavailable("headscale state is not current; try again")
	}

	snap, err := h.snapshots.Current()
	if err != nil || snap == nil {
		return "", nil, huma.Error503ServiceUnavailable("headscale state is not available yet")
	}

	s, err := loadSSHState(ctx, h.store, snap)
	if err != nil {
		return "", nil, huma.Error503ServiceUnavailable("could not read the policy hosts", err)
	}
	if err := s.implausible(); err != nil {
		return "", nil, huma.Error503ServiceUnavailable("refusing to revoke every server: " + err.Error()) // fixed local text, safe to show
	}

	targets := s.desired(agent.ID)

	raw, err := json.Marshal(targets)
	if err != nil {
		return "", nil, huma.Error500InternalServerError("could not encode the targets", err)
	}

	// A request to update is part of what the agent must act on, so it has
	// to change the ETag like a key does.
	if update {
		raw = append(raw, "|update"...)
	}

	sum := sha256.Sum256(raw)

	return fmt.Sprintf(`"%s.%d"`, hex.EncodeToString(sum[:12]), key.scan), targets, nil
}

// sync serves what the calling agent must hold. With wait, an agent whose
// ETag is still current is held until its state changes or the wait ends, so
// an idle agent sleeps in one request instead of polling.
func (h sshAgentAPI) sync(ctx context.Context, in *agentSyncInput) (*agentSyncOutput, error) {
	agent, err := h.agent(ctx, in.Authorization)
	if err != nil {
		return nil, err
	}

	// The request itself shows the agent is alive: an idle one sends no report.
	if agent.LastSeenAt == nil || time.Since(*agent.LastSeenAt) >= agentSeenEvery {
		if err := h.store.TouchSSHAgent(ctx, agent.ID); err != nil {
			return nil, huma.Error500InternalServerError("could not record the agent", err)
		}
	}

	until := time.Now().Add(min(time.Duration(in.Wait)*time.Second, maxAgentWait))

	for {
		// Read before the state, so a change between the two is seen by the wait.
		key, err := h.changeKey(ctx)
		if err != nil {
			return nil, err
		}

		update := updateWanted(agent, agentVersion(in.UserAgent), h.version, time.Now())

		etag, targets, err := h.desired(ctx, agent, key, update)
		if err != nil {
			return nil, err
		}

		if in.IfNoneMatch != etag {
			out := &agentSyncOutput{ETag: etag, CacheControl: "no-store", Wait: "1"}
			out.Body = sshsync.SyncResponse{
				Rev:      etag[1 : len(etag)-1],
				Protocol: sshsync.Protocol,
				Targets:  targets,
				Update:   update,
			}

			return out, nil
		}

		if !h.waitForChange(ctx, key, until) {
			return nil, huma.ErrorWithHeaders(huma.Status304NotModified(), http.Header{waitHeader: {"1"}})
		}

		// The agent's own row may be what changed: a request to update, or a
		// token rotated while it slept.
		if agent, err = h.agent(ctx, in.Authorization); err != nil {
			return nil, err
		}
	}
}

// waitForChange reports whether the change key moved before until. It gives
// up early when the request ends.
func (h sshAgentAPI) waitForChange(ctx context.Context, was changeKey, until time.Time) bool {
	tick := h.tick
	if tick <= 0 {
		tick = time.Second
	}

	for time.Now().Before(until) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(tick, time.Until(until))):
		}

		now, err := h.changeKey(ctx)
		if err != nil || now != was {
			return true
		}
	}

	return false
}

func pairs(ps []sshsync.Pair) []store.SSHManaged {
	out := make([]store.SSHManaged, 0, len(ps))
	for _, p := range ps {
		if sshsync.ValidUnixUser(p.UnixUser) && sshsync.ValidRef(p.Ref) {
			out = append(out, store.SSHManaged{TargetRef: p.Ref, UnixUser: p.UnixUser})
		}
	}

	return out
}

func (h sshAgentAPI) report(ctx context.Context, in *agentReportInput) (*struct{}, error) {
	agent, err := h.agent(ctx, in.Authorization)
	if err != nil {
		return nil, err
	}

	raw, err := json.Marshal(in.Body)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("could not encode the report")
	}

	// Bindings this report will suspend, read first so the audit names only
	// real changes, not a mismatch repeated on every poll.
	var suspending []string
	if len(in.Body.Mismatched) > 0 {
		targets, err := h.store.ListSSHTargets(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read bindings", err)
		}
		for _, t := range targets {
			if t.AgentID == agent.ID && !t.Suspended && slices.Contains(in.Body.Mismatched, t.TargetRef) {
				suspending = append(suspending, t.HostName)
			}
		}
	}

	err = h.store.RecordSSHReport(ctx, agent.ID, store.SSHReport{
		Mode:       in.Body.Mode,
		Version:    in.Body.Version,
		Raw:        raw,
		Applied:    pairs(in.Body.Applied),
		Cleared:    pairs(in.Body.Cleared),
		Mismatched: in.Body.Mismatched,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError("could not record the report", err)
	}

	if len(suspending) > 0 {
		h.agentAudit(ctx, agent, "ssh_target.suspend", map[string]any{"servers": suspending, "refs": in.Body.Mismatched})
	}

	// The update that was asked for has landed.
	if agent.UpdateRequestedAt != nil && in.Body.Version == h.version {
		if err := h.store.SetSSHAgentUpdate(ctx, agent.ID, false); err != nil {
			return nil, huma.Error500InternalServerError("could not record the update", err)
		}

		h.agentAudit(ctx, agent, "ssh_agent.updated", map[string]any{"from": agent.Version, "to": in.Body.Version})
	}

	return nil, nil
}

// agentAudit records a change an agent made, under "agent:<name>". A failed
// audit write is not a failed report: the agent has already acted.
func (h sshAgentAPI) agentAudit(ctx context.Context, agent store.SSHAgent, action string, after any) {
	_ = h.store.Audit(ctx, store.AuditEntry{
		ActorLabel:  "agent:" + agent.Name,
		Action:      action,
		TargetType:  "ssh_agent",
		TargetLabel: agent.Name,
		TargetID:    fmt.Sprint(agent.ID),
		After:       mustJSON(after),
	})
}

type agentAuthInput struct {
	Authorization string `header:"Authorization"`
}

type agentManagedOutput struct {
	Body struct {
		Managed []sshsync.Pair `json:"managed"`
	}
}

type agentRetireInput struct {
	Authorization string `header:"Authorization"`
	Body          struct {
		Cleared []sshsync.Pair `json:"cleared" maxItems:"10000"`
	}
}

type agentRetireOutput struct {
	Body struct {
		Retired   bool           `json:"retired"`
		Remaining []sshsync.Pair `json:"remaining"`
	}
}

func toPairs(ms []store.SSHManaged) []sshsync.Pair {
	out := make([]sshsync.Pair, 0, len(ms))
	for _, m := range ms {
		out = append(out, sshsync.Pair{Ref: m.TargetRef, UnixUser: m.UnixUser})
	}

	return out
}

// managed lists every block the calling agent has written and not yet
// cleared, which is what uninstall must remove before it leaves.
func (h sshAgentAPI) managed(ctx context.Context, in *agentAuthInput) (*agentManagedOutput, error) {
	agent, err := h.agent(ctx, in.Authorization)
	if err != nil {
		return nil, err
	}

	all, err := h.store.ListSSHManaged(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("could not read managed blocks", err)
	}

	var mine []store.SSHManaged
	for _, m := range all {
		if m.AgentID == agent.ID {
			mine = append(mine, m)
		}
	}

	out := &agentManagedOutput{}
	out.Body.Managed = toPairs(mine)

	return out, nil
}

// retire records what an uninstalling agent cleared and deletes the agent
// once nothing it wrote remains. Until then it says what is left and the
// agent stays, token and all.
func (h sshAgentAPI) retire(ctx context.Context, in *agentRetireInput) (*agentRetireOutput, error) {
	agent, err := h.agent(ctx, in.Authorization)
	if err != nil {
		return nil, err
	}

	left, err := h.store.RetireSSHAgent(ctx, agent.ID, pairs(in.Body.Cleared))
	if err != nil {
		return nil, huma.Error500InternalServerError("could not retire the agent", err)
	}

	if len(left) == 0 {
		h.agentAudit(ctx, agent, "ssh_agent.retire", map[string]any{"cleared": in.Body.Cleared})
	}

	out := &agentRetireOutput{}
	out.Body.Retired = len(left) == 0
	out.Body.Remaining = toPairs(left)

	return out, nil
}

func (h sshAgentAPI) register(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "sshAgentSync",
		Method:      http.MethodGet,
		Path:        "/api/ssh/agent/sync",
		Summary:     "What the calling agent must hold (agent token)",
		Tags:        []string{"ssh-agent"},
	}, h.sync)

	huma.Register(api, huma.Operation{
		OperationID:  "sshAgentReport",
		Method:       http.MethodPost,
		Path:         "/api/ssh/agent/report",
		Summary:      "What the calling agent found, wrote and cleared (agent token)",
		Tags:         []string{"ssh-agent"},
		MaxBodyBytes: 64 << 10,
	}, h.report)

	huma.Register(api, huma.Operation{
		OperationID: "sshAgentManaged",
		Method:      http.MethodGet,
		Path:        "/api/ssh/agent/managed",
		Summary:     "Every block the calling agent has written (agent token)",
		Tags:        []string{"ssh-agent"},
	}, h.managed)

	huma.Register(api, huma.Operation{
		OperationID:  "sshAgentRetire",
		Method:       http.MethodPost,
		Path:         "/api/ssh/agent/retire",
		Summary:      "Record an uninstalling agent's last clears and delete it once none remain (agent token)",
		Tags:         []string{"ssh-agent"},
		MaxBodyBytes: 256 << 10,
	}, h.retire)
}

func installScriptHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(installScript)
	}
}

// agentBinaryHandler serves the agent binaries bundled into the image. Only
// the two known names are ever opened; the path parameter is not a path.
func agentBinaryHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		arch := chi.URLParam(r, "arch")
		if arch != "amd64" && arch != "arm64" {
			http.NotFound(w, r)

			return
		}

		path := filepath.Join(dir, "headboard-agent-linux-"+arch)
		if _, err := os.Stat(path); err != nil {
			http.Error(w, "agent binaries are not bundled in this build", http.StatusNotFound)

			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, path)
	}
}

func init() {
	register(func(api huma.API, deps Deps) {
		if deps.Tailnet == nil {
			return
		}

		sshAgentAPI{store: deps.Store, snapshots: deps.Tailnet, version: deps.Version}.register(api)
	})
}
