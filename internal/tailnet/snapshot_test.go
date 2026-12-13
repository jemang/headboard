package tailnet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/hs"
)

func ptr[T any](v T) *T { return &v }

const testPolicy = `{
  "tagOwners": {"tag:prod": ["ops@"]},
  "groups": {"group:eng": ["alice@"]},
  "acls": [{"action": "accept", "src": ["group:eng"], "dst": ["tag:prod:443"]}],
}`

// fakeClient serves whatever the test sets, and counts calls.
type fakeClient struct {
	mu     sync.Mutex
	nodes  []types.Node
	users  []types.User
	policy string
	err    error
	calls  int
}

func (f *fakeClient) set(fn func(*fakeClient)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	fn(f)
}

func (f *fakeClient) Version(context.Context) (hs.Version, error) {
	return hs.Version{Version: "v0.29.3"}, nil
}

func (f *fakeClient) ListNodes(context.Context) ([]types.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls++

	if f.err != nil {
		return nil, f.err
	}

	return f.nodes, nil
}

func (f *fakeClient) ListUsers(context.Context) ([]types.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}

	return f.users, nil
}

func (f *fakeClient) Policy(context.Context) (hs.Policy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return hs.Policy{}, f.err
	}

	return hs.Policy{HuJSON: f.policy}, nil
}

func newFake() *fakeClient {
	users := []types.User{{Name: "alice"}, {Name: "ops"}}
	users[0].ID, users[1].ID = 1, 2

	laptop := types.Node{
		ID: 1, Hostname: "alice-laptop", GivenName: "alice-laptop",
		IPv4:   ptr(netip.MustParseAddr("100.64.0.1")),
		UserID: &users[0].ID, User: &users[0], IsOnline: ptr(false),
	}

	web := types.Node{
		ID: 2, Hostname: "prod-web", GivenName: "prod-web",
		IPv4: ptr(netip.MustParseAddr("100.64.0.2")),
		Tags: types.Strings{"tag:prod"}, IsOnline: ptr(false),
	}

	return &fakeClient{nodes: []types.Node{laptop, web}, users: users, policy: testPolicy}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// waitFor polls a condition rather than sleeping a fixed amount, so the test
// does not depend on how fast the machine is.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)

	for time.Now().Before(deadline) {
		if cond() {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for %s", what)
}

func TestWatcherFetchesImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	// A long interval: if the first fetch waited for a tick, this fails.
	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	snap, err := w.Current()
	if err != nil {
		t.Fatalf("Current: %v", err)
	}

	if len(snap.Nodes) != 2 || len(snap.Users) != 2 {
		t.Errorf("snapshot has %d nodes and %d users, want 2 and 2", len(snap.Nodes), len(snap.Users))
	}

	if snap.Manager == nil {
		t.Fatal("no policy manager was compiled")
	}

	// The snapshot must be usable, not just present.
	if _, err := snap.Manager.Inbound(2); err != nil {
		t.Errorf("Inbound on the snapshot's manager: %v", err)
	}

	if snap.PolicySHA256 == "" {
		t.Error("PolicySHA256 is empty; the ACL write guard depends on it")
	}
}

// A Headscale blip must show as stale data, not as an empty console — the
// console is where an operator would go to find out what is wrong.
func TestPollFailureKeepsPreviousSnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, 20*time.Millisecond, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	before, _ := w.Current()

	f.set(func(c *fakeClient) { c.err = errors.New("headscale is down") })

	callsAt := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()

		return f.calls
	}

	start := callsAt()
	waitFor(t, "two failed polls", func() bool { return callsAt() >= start+2 })

	after, err := w.Current()
	if err != nil {
		t.Fatalf("Current returned an error while a snapshot exists: %v", err)
	}

	if after == nil || after.Revision != before.Revision {
		t.Errorf("the failed poll replaced the snapshot: %+v", after)
	}
}

func TestConnectionStatusReportsStaleAfterPollFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, 20*time.Millisecond, quiet())
	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		snap, err := w.Current()
		return snap != nil && err == nil
	})

	f.set(func(c *fakeClient) { c.err = errors.New("headscale is down") })
	waitFor(t, "a failed poll", func() bool {
		w.mu.RLock()
		defer w.mu.RUnlock()
		return w.err != nil
	})

	status := w.ConnectionStatus()
	if status.State != "stale" || status.LastSynced == nil {
		t.Fatalf("ConnectionStatus = %+v, want stale with a last sync", status)
	}
}

// The whole console re-renders on a revision bump, so a tick where nothing
// meaningful moved must not produce one.
func TestRevisionOnlyMovesOnRealChange(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, 15*time.Millisecond, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	first, _ := w.Current()

	// Several polls with identical data.
	time.Sleep(100 * time.Millisecond)

	same, _ := w.Current()
	if same.Revision != first.Revision {
		t.Errorf("revision moved from %d to %d with no change", first.Revision, same.Revision)
	}

	// The compiled engine should be reused rather than rebuilt.
	if same.Manager != first.Manager {
		t.Error("the policy engine was rebuilt even though nothing it reads changed")
	}

	// A node going online is a real change for the device list.
	f.set(func(c *fakeClient) {
		nodes := make([]types.Node, len(c.nodes))
		copy(nodes, c.nodes)
		nodes[0].IsOnline = ptr(true)
		c.nodes = nodes
	})

	waitFor(t, "the revision to move", func() bool {
		s, _ := w.Current()

		return s.Revision > first.Revision
	})
}

func TestSubscribersReceiveChanges(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, 15*time.Millisecond, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	events, unsubscribe := w.Subscribe()
	defer unsubscribe()

	f.set(func(c *fakeClient) {
		nodes := make([]types.Node, len(c.nodes))
		copy(nodes, c.nodes)
		nodes[0].GivenName = "renamed-laptop"
		c.nodes = nodes
	})

	select {
	case snap := <-events:
		if snap.Nodes[0].GivenName != "renamed-laptop" {
			t.Errorf("subscriber got %q, want renamed-laptop", snap.Nodes[0].GivenName)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("subscriber received nothing after a change")
	}

	unsubscribe()

	if n := w.Subscribers(); n != 0 {
		t.Errorf("subscribers = %d after unsubscribing, want 0", n)
	}

	// Unsubscribing twice must not panic on a closed channel.
	unsubscribe()
}

// A browser that stops reading must not stall the poller for everyone else.
func TestSlowSubscriberDoesNotBlockThePoller(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, 10*time.Millisecond, quiet())

	go w.Run(ctx)

	_, unsubscribe := w.Subscribe() // never read from
	defer unsubscribe()

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	for i := range 5 {
		name := "rename-" + string(rune('a'+i))

		f.set(func(c *fakeClient) {
			nodes := make([]types.Node, len(c.nodes))
			copy(nodes, c.nodes)
			nodes[0].GivenName = name
			c.nodes = nodes
		})

		waitFor(t, "the poller to keep running", func() bool {
			s, _ := w.Current()

			return s.Nodes[0].GivenName == name
		})
	}
}

// A mutation must be visible immediately, not up to a poll interval later.
func TestInvalidateRefreshesNow(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	f.set(func(c *fakeClient) {
		nodes := make([]types.Node, len(c.nodes))
		copy(nodes, c.nodes)
		nodes[0].GivenName = "just-renamed"
		c.nodes = nodes
	})

	w.Invalidate()

	waitFor(t, "the out-of-band refresh", func() bool {
		s, _ := w.Current()

		return s.Nodes[0].GivenName == "just-renamed"
	})

	// Repeated invalidations must coalesce rather than queue up.
	for range 10 {
		w.Invalidate()
	}
}

// An unparseable policy is exactly when someone needs the console most.
func TestBrokenPolicyStillYieldsASnapshot(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	f.policy = `{ "acls": [ {"action": "accept", "src": ["group:nope"], "dst": ["*:*"]} ] }`

	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "a snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	snap, _ := w.Current()

	if len(snap.Nodes) != 2 {
		t.Errorf("the device list was lost when the policy failed to compile: %d nodes", len(snap.Nodes))
	}

	if snap.Manager != nil {
		t.Error("a policy that references an undefined group produced a manager")
	}

	if !strings.Contains(snap.PolicyErr, "group:nope") {
		t.Errorf("the compile error was not kept for the UI: %q", snap.PolicyErr)
	}
}

// Two Headscale users with one name make every reference to that name
// ambiguous. The engine repeats the error once per reference, across lines;
// the UI needs it once, on one line.
func TestDuplicateUserErrorIsOneDedupedLine(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	twin := types.User{Name: "alice"}
	twin.ID = 3
	f.users = append(f.users, twin)
	f.policy = `{
  "groups": {"group:eng": ["alice@"], "group:dev": ["alice@"]},
  "acls": [{"action": "accept", "src": ["group:eng", "group:dev"], "dst": ["*:*"]}],
}`

	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "a snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	snap, _ := w.Current()

	if snap.Manager != nil {
		t.Fatal("an ambiguous user reference produced a manager")
	}

	if strings.ContainsAny(snap.PolicyErr, "\n\t") {
		t.Errorf("the error is not one line: %q", snap.PolicyErr)
	}

	if n := strings.Count(snap.PolicyErr, "multiple users found"); n != 1 {
		t.Errorf("the repeated error appears %d times: %q", n, snap.PolicyErr)
	}
}

func TestEmptyPolicyHasNoError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	f.policy = ""

	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "a snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	if snap, _ := w.Current(); snap.Manager != nil || snap.PolicyErr != "" {
		t.Errorf("an empty policy should leave no manager and no error, got %v / %q", snap.Manager, snap.PolicyErr)
	}
}

// A write waits for Refresh, so the very next request reads the change: two
// quick renames must not see the snapshot from before the first one.
func TestRefreshIsVisibleWhenItReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f := newFake()
	w := New(f, time.Hour, quiet())

	go w.Run(ctx)

	waitFor(t, "the first snapshot", func() bool {
		s, _ := w.Current()

		return s != nil
	})

	f.set(func(c *fakeClient) {
		nodes := make([]types.Node, len(c.nodes))
		copy(nodes, c.nodes)
		nodes[0].GivenName = "just-renamed"
		c.nodes = nodes
	})

	w.Refresh(ctx)

	if s, _ := w.Current(); s.Nodes[0].GivenName != "just-renamed" {
		t.Errorf("after Refresh the snapshot still says %q", s.Nodes[0].GivenName)
	}

	// A caller that has gone away must not mark Headscale unreachable.
	gone, stop := context.WithCancel(t.Context())
	stop()
	w.Refresh(gone)
	if st := w.ConnectionStatus(); st.State != "connected" {
		t.Errorf("a cancelled caller left the status %q", st.State)
	}
}

// A rejected key and an outage need different actions, so the status names
// which one it is, as a word, never the error text.
func TestConnectionStatusNamesTheCause(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{&hs.APIError{Status: 401, Method: "GET", Path: "/api/v1/node", Body: "Unauthorized"}, ReasonUnauthorized},
		{fmt.Errorf("listing nodes: %w", &hs.APIError{Status: 403}), ReasonUnauthorized},
		{&hs.APIError{Status: 502}, ReasonUnreachable},
		{&url.Error{Op: "Get", URL: "https://hs.example", Err: &net.OpError{Op: "dial", Err: errors.New("connection refused")}}, ReasonUnreachable},
		{context.DeadlineExceeded, ReasonUnreachable},
		{&hs.APIError{Status: 500}, ReasonError},
		{errors.New("decoding nodes: bad json"), ReasonError},
	} {
		if got := FailureReason(c.err); got != c.want {
			t.Errorf("FailureReason(%v) = %q, want %q", c.err, got, c.want)
		}
	}

	f := newFake()
	w := New(f, time.Hour, quiet())
	f.set(func(c *fakeClient) { c.err = &hs.APIError{Status: 401, Body: "Unauthorized"} })
	w.Refresh(t.Context())
	if st := w.ConnectionStatus(); st.State != "unavailable" || st.Reason != ReasonUnauthorized {
		t.Errorf("before any snapshot: %+v", st)
	}

	f.set(func(c *fakeClient) { c.err = nil })
	w.Refresh(t.Context())
	if st := w.ConnectionStatus(); st.State != "connected" || st.Reason != "" {
		t.Errorf("connected: %+v", st)
	}

	f.set(func(c *fakeClient) { c.err = &hs.APIError{Status: 401, Body: "Unauthorized"} })
	w.Refresh(t.Context())
	if st := w.ConnectionStatus(); st.State != "stale" || st.Reason != ReasonUnauthorized || st.LastSynced == nil {
		t.Errorf("key rejected: %+v", st)
	}
}

// fakeVersions serves client versions the test sets, or an error.
type fakeVersions struct {
	mu       sync.Mutex
	versions map[types.NodeID]string
	err      error
}

func (f *fakeVersions) set(v map[types.NodeID]string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.versions, f.err = v, err
}

func (f *fakeVersions) ClientVersions(context.Context) (map[types.NodeID]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.versions, f.err
}

func versionOf(s *Snapshot, id types.NodeID) string {
	for _, n := range s.Nodes {
		if n.ID == id && n.Hostinfo != nil {
			return n.Hostinfo.IPNVersion
		}
	}

	return ""
}

func TestClientVersionsFlowIntoSnapshot(t *testing.T) {
	f := newFake()
	src := &fakeVersions{}
	src.set(map[types.NodeID]string{1: "1.98.0"}, nil)

	// every=0: refresh on each poll, so the test drives it with Refresh.
	w := New(f, time.Hour, quiet()).WithClientVersions(src, 0)

	w.Refresh(t.Context())
	first, _ := w.Current()

	if !first.ClientVersions || versionOf(first, 1) != "1.98.0" || versionOf(first, 2) != "" {
		t.Fatalf("first snapshot: known=%v laptop=%q web=%q", first.ClientVersions, versionOf(first, 1), versionOf(first, 2))
	}

	// An upgrade is a change a browser must hear about.
	src.set(map[types.NodeID]string{1: "1.106.4"}, nil)
	w.Refresh(t.Context())
	second, _ := w.Current()

	if second.Revision == first.Revision || versionOf(second, 1) != "1.106.4" {
		t.Fatalf("after upgrade: revision %d→%d, laptop=%q", first.Revision, second.Revision, versionOf(second, 1))
	}

	if versionOf(first, 1) != "1.98.0" {
		t.Fatalf("the earlier snapshot was rewritten: %q", versionOf(first, 1))
	}

	// A failing source keeps the last good versions and does not fail the poll.
	src.set(nil, errors.New("debug server refused"))
	w.Refresh(t.Context())
	third, err := w.Current()

	if err != nil || !third.ClientVersions || versionOf(third, 1) != "1.106.4" || third.Revision != second.Revision {
		t.Fatalf("after source failure: err=%v known=%v laptop=%q revision %d→%d", err, third.ClientVersions, versionOf(third, 1), second.Revision, third.Revision)
	}
}

func TestClientVersionsUnknownWithoutSource(t *testing.T) {
	w := New(newFake(), time.Hour, quiet())
	w.Refresh(t.Context())
	snap, _ := w.Current()

	if snap.ClientVersions {
		t.Fatal("no source configured, but the snapshot claims versions")
	}
}

func TestClientVersionsTurnedOffDropsThem(t *testing.T) {
	src := &fakeVersions{}
	src.set(map[types.NodeID]string{1: "1.98.0"}, nil)

	w := New(newFake(), time.Hour, quiet()).WithClientVersions(src, time.Hour)
	w.Refresh(t.Context())

	// A long interval: only RefreshClientVersions makes the next poll re-read.
	src.set(nil, ErrClientVersionsOff)
	w.RefreshClientVersions()
	w.Refresh(t.Context())

	snap, _ := w.Current()
	if snap.ClientVersions || versionOf(snap, 1) != "" {
		t.Fatalf("after turning off: known=%v laptop=%q", snap.ClientVersions, versionOf(snap, 1))
	}
}
