// Package tailnet keeps a current picture of the Headscale tailnet.
//
// Headscale has no event stream, so this polls. Everything the UI reads comes
// from one snapshot taken at a point in time, which means a device list and the
// rules shown next to it always describe the same instant rather than two
// requests a second apart.
package tailnet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"
	"tailscale.com/tailcfg"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/policy"
)

// Snapshot is one consistent read of the tailnet.
type Snapshot struct {
	Nodes []types.Node
	Users []types.User

	// Policy is the ACL document as stored, comments intact.
	Policy hs.Policy

	// PolicySHA256 identifies the exact text this snapshot was built from.
	// The ACL editor compares against it to refuse a write when another
	// admin changed the document underneath.
	PolicySHA256 string

	// Manager answers effective-rules questions for this snapshot.
	Manager *policy.Manager

	// PolicyErr is why the policy did not compile, on one line. Empty when
	// Manager is set, and also when there is no policy at all.
	PolicyErr string

	// ClientVersions is true when Nodes carry Tailscale client versions
	// (Hostinfo.IPNVersion): a version source is configured and has answered
	// at least once. False means the versions are unknown, not absent.
	ClientVersions bool

	// Revision increments whenever anything changed. Browsers use it to
	// tell a real change from a keepalive.
	Revision uint64

	FetchedAt time.Time
}

// ConnectionStatus is the safe summary of the authenticated poller. It
// intentionally omits the upstream error, which could contain internal
// connection details and is not useful in the browser.
type ConnectionStatus struct {
	State      string
	LastSynced *time.Time

	// Reason is why the last poll failed, as one coarse word (see the
	// Reason* constants); empty while connected. "unauthorized" tells an
	// attacker that the key is dead, so it is shown to signed-in admins
	// only, never on the anonymous health endpoint.
	Reason string
}

// Why the last poll failed.
const (
	// ReasonUnauthorized: Headscale answered 401 or 403. Headboard's API key
	// was rejected, usually because it expired or was revoked. Waiting does
	// not fix it; replacing the key does.
	ReasonUnauthorized = "unauthorized"
	// ReasonUnreachable: no answer (refused, DNS, timeout) or a proxy in
	// front of Headscale reporting that it is down (502, 503, 504).
	ReasonUnreachable = "unreachable"
	// ReasonError: Headscale answered, with some other failure.
	ReasonError = "error"
)

// FailureReason classifies a poll error. It never returns the error text.
func FailureReason(err error) string {
	if err == nil {
		return ""
	}

	var api *hs.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case 401, 403:
			return ReasonUnauthorized
		case 502, 503, 504:
			return ReasonUnreachable
		}

		return ReasonError
	}

	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) {
		return ReasonUnreachable
	}

	return ReasonError
}

// Watcher polls Headscale and fans changes out to subscribers.
type Watcher struct {
	client   hs.Client
	interval time.Duration
	log      *slog.Logger

	mu   sync.RWMutex
	snap *Snapshot
	err  error

	// pollMu serialises polls: the background loop and a write's Refresh
	// must not install snapshots out of order.
	pollMu sync.Mutex

	// refresh carries out-of-band refresh requests. Buffered to one: a
	// burst of mutations only needs one refresh after the last of them.
	refresh chan struct{}

	subsMu sync.Mutex
	subs   map[int]chan Snapshot
	nextID int

	// The client-version cache. Only fetch touches it, under pollMu.
	versionSrc   ClientVersionSource
	versionEvery time.Duration
	versionAt    time.Time
	versions     map[types.NodeID]string
	versionsOK   bool
	versionErr   string
	// versionsDue asks the next poll to re-read versions now (a setting
	// changed). Atomic: it is set from outside the poll.
	versionsDue atomic.Bool
}

// ErrClientVersionsOff is what a ClientVersionSource returns when reading
// versions is turned off: the versions are dropped, and nothing is logged.
var ErrClientVersionsOff = errors.New("client versions are off")

// RefreshClientVersions re-reads client versions at the next poll and polls
// now, so a changed source shows without waiting out the interval.
func (w *Watcher) RefreshClientVersions() {
	w.versionsDue.Store(true)
	w.Invalidate()
}

// ClientVersionSource reports each node's Tailscale client version. Headscale's
// REST API does not, so this is a separate, optional source (hs.Debug).
type ClientVersionSource interface {
	ClientVersions(ctx context.Context) (map[types.NodeID]string, error)
}

// WithClientVersions adds a client-version source, asked at most once per
// every. Client versions change only when someone upgrades a node, so there is
// no point fetching every node's full record on each poll. Call before Run.
func (w *Watcher) WithClientVersions(src ClientVersionSource, every time.Duration) *Watcher {
	w.versionSrc = src
	w.versionEvery = every

	return w
}

// New builds a watcher. Nothing is fetched until Run.
func New(client hs.Client, interval time.Duration, log *slog.Logger) *Watcher {
	return &Watcher{
		client:   client,
		interval: interval,
		log:      log,
		refresh:  make(chan struct{}, 1),
		subs:     make(map[int]chan Snapshot),
	}
}

// Run polls until the context is cancelled.
func (w *Watcher) Run(ctx context.Context) {
	// Fetch immediately so the first request after startup does not have to
	// wait out a tick.
	w.poll(ctx)

	t := time.NewTicker(w.interval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.poll(ctx)
		case <-w.refresh:
			w.poll(ctx)
			// Reset the ticker so an out-of-band refresh does not
			// leave a full interval's worth of staleness behind it.
			t.Reset(w.interval)
		}
	}
}

// Invalidate asks for a refresh now rather than at the next tick. Mutating
// handlers call it so the change is visible immediately instead of up to one
// poll interval later.
func (w *Watcher) Invalidate() {
	select {
	case w.refresh <- struct{}{}:
	default:
		// A refresh is already queued; one is enough.
	}
}

// Refresh polls now and returns once the result is installed, so a write
// followed straight away by a read sees its own change. The caller's
// cancellation is ignored: a browser that hangs up mid-write must not leave
// the console reporting Headscale unreachable.
func (w *Watcher) Refresh(ctx context.Context) {
	w.poll(context.WithoutCancel(ctx))
}

// Current returns the latest snapshot, or the reason there is none.
func (w *Watcher) Current() (*Snapshot, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.snap == nil {
		return nil, w.err
	}

	return w.snap, nil
}

// ConnectionStatus reports whether the latest authenticated Headscale poll
// succeeded. A failed poll retains its last good snapshot, which is useful but
// stale and must not be presented as a live connection.
func (w *Watcher) ConnectionStatus() ConnectionStatus {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.snap == nil {
		return ConnectionStatus{State: "unavailable", Reason: FailureReason(w.err)}
	}

	lastSynced := w.snap.FetchedAt
	if w.err != nil {
		return ConnectionStatus{State: "stale", LastSynced: &lastSynced, Reason: FailureReason(w.err)}
	}

	return ConnectionStatus{State: "connected", LastSynced: &lastSynced}
}

func (w *Watcher) poll(ctx context.Context) {
	w.pollMu.Lock()
	defer w.pollMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, w.interval*2+5*time.Second)
	defer cancel()

	snap, err := w.fetch(ctx)
	if err != nil {
		w.mu.Lock()
		w.err = err
		w.mu.Unlock()

		// Keep serving the previous snapshot. A Headscale blip should
		// show as stale data with a warning, not as an empty console.
		w.log.Warn("tailnet poll failed; serving the previous snapshot", "err", err)

		return
	}

	w.mu.Lock()

	var changed bool

	if prev := w.snap; prev == nil {
		snap.Revision = 1
		w.snap = snap
		changed = true
	} else {
		changed = w.applyLocked(prev, snap)
	}

	w.err = nil
	w.mu.Unlock()

	if changed {
		w.broadcast(*snap)
	}
}

// applyLocked installs a new snapshot over an existing one and reports whether
// anything a browser would care about changed. Caller holds the write lock and
// has already handled the first-snapshot case.
func (w *Watcher) applyLocked(prev, next *Snapshot) bool {
	changed := prev.PolicySHA256 != next.PolicySHA256 ||
		!sameNodes(prev.Nodes, next.Nodes) ||
		!sameUsers(prev.Users, next.Users)

	next.Revision = prev.Revision
	if changed {
		next.Revision++
	}

	// Reuse the compiled policy engine when nothing it reads changed.
	// Rebuilding recompiles every rule and throws away the attribution
	// cache, which is wasted work on a tick where only last-seen moved.
	if !changed {
		next.Manager = prev.Manager
	}

	w.snap = next

	return changed
}

func (w *Watcher) fetch(ctx context.Context) (*Snapshot, error) {
	nodes, err := w.client.ListNodes(ctx)
	if err != nil {
		return nil, err
	}

	users, err := w.client.ListUsers(ctx)
	if err != nil {
		return nil, err
	}

	pol, err := w.client.Policy(ctx)
	if err != nil {
		return nil, err
	}

	nodes = w.applyClientVersions(ctx, nodes)

	snap := &Snapshot{
		Nodes:          nodes,
		Users:          users,
		Policy:         pol,
		PolicySHA256:   SHA256(pol.HuJSON),
		ClientVersions: w.versionsOK,
		FetchedAt:      time.Now(),
	}

	// An empty policy is legitimate on a fresh Headscale: there is simply
	// nothing to compile yet, and every node reaches every other node.
	if pol.HuJSON != "" {
		mgr, err := policy.New(pol.HuJSON, users, nodes)
		if err != nil {
			// A policy Headboard cannot compile is worth surfacing,
			// but it must not blank the device list — the ACL editor
			// is exactly where someone would go to fix it.
			w.log.Error("policy did not compile; effective rules are unavailable", "err", err)
			snap.PolicyErr = oneLine(err.Error())
		} else {
			snap.Manager = mgr
		}
	}

	return snap, nil
}

// applyClientVersions returns nodes with the cached client versions copied in,
// refreshing the cache when it is due. The slice and each Hostinfo are copied,
// never written in place: they may be shared with the previous snapshot, and
// changing those would hide the change from sameNodes. It is fail-open: a failed refresh keeps the last
// good versions, and with none the device list still loads without them. The
// failure is logged once per distinct error, not on every refresh.
func (w *Watcher) applyClientVersions(ctx context.Context, nodes []types.Node) []types.Node {
	if w.versionSrc == nil {
		return nodes
	}

	if w.versionsDue.Swap(false) || w.versionAt.IsZero() || time.Since(w.versionAt) >= w.versionEvery {
		w.versionAt = time.Now()

		got, err := w.versionSrc.ClientVersions(ctx)
		switch {
		case errors.Is(err, ErrClientVersionsOff):
			w.versions, w.versionsOK, w.versionErr = nil, false, ""
		case err != nil:
			if msg := err.Error(); msg != w.versionErr {
				w.versionErr = msg
				w.log.Warn("could not read Tailscale client versions from the Headscale debug server", "err", err)
			}
		default:
			if w.versionErr != "" {
				w.log.Info("reading Tailscale client versions again")
			}

			w.versionErr = ""
			w.versions = got
			w.versionsOK = true
		}
	}

	if len(w.versions) == 0 {
		return nodes
	}

	out := slices.Clone(nodes)

	for i := range out {
		v, ok := w.versions[out[i].ID]
		if !ok {
			continue
		}

		// A node that never advertised routes has no synthesised Hostinfo.
		var hi tailcfg.Hostinfo
		if out[i].Hostinfo != nil {
			hi = *out[i].Hostinfo
		}

		hi.IPNVersion = v
		out[i].Hostinfo = &hi
	}

	return out
}

// oneLine flattens a multi-error into one line for display. The policy engine
// reports an ambiguous user once per reference to it, so identical lines are
// dropped.
func oneLine(s string) string {
	var head string

	seen := map[string]bool{}

	var rest []string

	for i, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if i == 0 {
			head = line
			continue
		}

		if line == "" || seen[line] {
			continue
		}

		seen[line] = true
		rest = append(rest, line)
	}

	if len(rest) == 0 {
		return head
	}

	return head + " " + strings.Join(rest, "; ")
}

// SHA256 hashes policy text. Exported because the ACL write path compares
// against it to detect a concurrent edit.
func SHA256(s string) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:])
}
