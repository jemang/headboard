package usermerge

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"
	"tailscale.com/types/key"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/store"
)

var now = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func user(id uint, name, email, provider string) types.User {
	u := types.User{Name: name, Email: email}
	u.ID = id
	if provider != "" {
		u.ProviderIdentifier = sql.NullString{String: provider, Valid: true}
	}

	return u
}

func node(id types.NodeID, name string, owner uint, mk key.MachinePublic, tags ...string) types.Node {
	n := types.Node{ID: id, GivenName: name, MachineKey: mk, Tags: tags}
	if len(tags) == 0 {
		o := owner
		n.UserID = &o
	}

	return n
}

// Fixture: alice (1) from the identity provider, alice (2) made by hand.
const keepID, removeID uint = 1, 2

func users(sameEmail bool) []types.User {
	second := "alice@example.com"
	if !sameEmail {
		second = "alice@other.example"
	}

	return []types.User{
		user(keepID, "alice", "alice@example.com", "https://idp.example.com/abc"),
		user(removeID, "alice", second, ""),
		user(3, "bob", "bob@example.com", ""),
	}
}

func TestBuildRefusesWhatIsNotASafePair(t *testing.T) {
	both := []types.User{user(1, "alice", "", "p1"), user(2, "alice", "", "p2")}
	neither := []types.User{user(1, "alice", "", ""), user(2, "Alice", "", "")}

	for _, c := range []struct {
		name         string
		users        []types.User
		keep, remove uint
		want         string
	}{
		{"same user", users(true), 1, 1, "two different users"},
		{"missing", users(true), 1, 9, "no longer exists"},
		{"different names", users(true), 1, 3, "same name"},
		{"both from the identity provider", both, 1, 2, "cannot tell which one is spare"},
		{"neither from the identity provider", neither, 1, 2, "rename one"},
		{"kept user made by hand", users(true), removeID, keepID, "must be the one from the identity provider"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Build(c.users, nil, nil, c.keep, c.remove, now)
			if !strings.Contains(p.Problem, c.want) {
				t.Errorf("problem %q, want it to mention %q", p.Problem, c.want)
			}
		})
	}
}

func TestBuildSortsDevicesAndKeys(t *testing.T) {
	moved, notYet := key.NewMachine().Public(), key.NewMachine().Public()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)

	nodes := []types.Node{
		node(10, "laptop-old", removeID, moved),
		node(11, "laptop", keepID, moved), // same machine, signed in again as the kept user
		node(12, "phone", removeID, notYet),
		node(13, "server", 0, key.NewMachine().Public(), "tag:server"), // tagged: no owner
	}

	p := Build(users(true), nodes, nil, keepID, removeID, now)
	if len(p.Stale) != 1 || p.Stale[0].ID != 10 {
		t.Errorf("stale %v, want the old laptop record", p.Stale)
	}
	if len(p.Waiting) != 1 || p.Waiting[0].Name != "phone" {
		t.Errorf("waiting %v, want the phone", p.Waiting)
	}
	if !strings.Contains(p.Problem, "phone") || !strings.Contains(p.Problem, "sign in again") {
		t.Errorf("problem %q, want it to name the phone and say how to move it", p.Problem)
	}

	// Once the phone moved too, only keys can block.
	nodes[2] = node(12, "phone", keepID, notYet)
	keys := []hs.PreAuthKey{
		{ID: "used", UserID: removeID, Used: true, Expiry: &future},
		{ID: "expired", UserID: removeID, Expiry: &past},
		{ID: "other-user", UserID: 3, Expiry: &future},
	}
	p = Build(users(true), nodes, keys, keepID, removeID, now)
	if p.Problem != "" || p.OldKeys != 2 || len(p.ActiveKeys) != 0 {
		t.Fatalf("plan %+v, want mergeable with 2 old keys", p)
	}
	if !p.SameEmail {
		t.Error("same e-mail not noticed")
	}

	keys = append(keys, hs.PreAuthKey{ID: "live", UserID: removeID, Expiry: &future})
	p = Build(users(true), nodes, keys, keepID, removeID, now)
	if !strings.Contains(p.Problem, "Revoke it on the Keys page") || len(p.ActiveKeys) != 1 {
		t.Errorf("plan %+v, want the live key to block", p)
	}
}

func TestDuplicatesAndAutoCandidates(t *testing.T) {
	d := Duplicates(users(true))
	if len(d) != 1 || d[0].Name != "alice" || len(d[0].Users) != 2 {
		t.Fatalf("duplicates %+v", d)
	}
	keep, remove, ok := d[0].Pair()
	if !ok || keep.ID != keepID || remove.ID != removeID {
		t.Errorf("pair %v %v %v", keep, remove, ok)
	}
	if !d[0].AutoCandidate() {
		t.Error("same e-mail pair should be an automatic candidate")
	}

	// Same name, different e-mail: two people can share a local part.
	if Duplicates(users(false))[0].AutoCandidate() {
		t.Error("different e-mails must not merge automatically")
	}
	// No e-mail at all is not proof either.
	noMail := []types.User{user(1, "alice", "", "p"), user(2, "ALICE", "", "")}
	if Duplicates(noMail)[0].AutoCandidate() {
		t.Error("empty e-mails must not merge automatically")
	}
	if r := Duplicates(noMail)[0].AutoSkipReason(); r != "neither user has an e-mail" {
		t.Errorf("reason %q", r)
	}
	if r := Duplicates(users(false))[0].AutoSkipReason(); r != "the e-mails differ" {
		t.Errorf("reason %q", r)
	}
	if r := d[0].AutoSkipReason(); r != "" || d[0].EmailNote() != "" {
		t.Errorf("a candidate has reason %q, note %q", r, d[0].EmailNote())
	}
	handNoMail := []types.User{user(1, "alice", "alice@example.com", "p"), user(2, "alice", "", "")}
	if r := Duplicates(handNoMail)[0].AutoSkipReason(); r != "the hand-made user has no e-mail" {
		t.Errorf("reason %q", r)
	}
	if n := Duplicates(handNoMail)[0].EmailNote(); !strings.Contains(n, "hand-made user has no e-mail") {
		t.Errorf("note %q", n)
	}
	twoProvider := []types.User{user(1, "alice", "", "p"), user(2, "alice", "", "q")}
	if r := Duplicates(twoProvider)[0].AutoSkipReason(); r != "both users came from the identity provider" {
		t.Errorf("reason %q", r)
	}
	// Three of a name is not a pair.
	three := append(users(true), user(4, "Alice", "alice@example.com", ""))
	if _, _, ok := Duplicates(three)[0].Pair(); ok {
		t.Error("three users of one name must not pair")
	}
}

// fakeHS is a Headscale with fixed lists and switchable failures.
type fakeHS struct {
	users   []types.User
	nodes   []types.Node
	keys    []hs.PreAuthKey
	keysErr error
	nodeErr map[types.NodeID]error
	userErr error

	deletedNodes []types.NodeID
	deletedUsers []uint

	policy    string
	inFile    bool
	policyErr error
	setErr    error
	// calls records the order of writes: "node", "user", "policy".
	calls     []string
	setPolicy []string
}

func (f *fakeHS) Policy(context.Context) (hs.Policy, error) {
	if f.inFile {
		return hs.Policy{HuJSON: f.policy}, f.policyErr
	}

	return hs.Policy{HuJSON: f.policy, UpdatedAt: "2026-12-01T00:00:00Z"}, f.policyErr
}

func (f *fakeHS) SetPolicy(_ context.Context, p string) (hs.Policy, error) {
	if f.setErr != nil {
		return hs.Policy{}, f.setErr
	}
	f.calls = append(f.calls, "policy")
	f.setPolicy = append(f.setPolicy, p)

	return hs.Policy{HuJSON: p}, nil
}

func (f *fakeHS) ListUsers(context.Context) ([]types.User, error) { return f.users, nil }
func (f *fakeHS) ListNodes(context.Context) ([]types.Node, error) { return f.nodes, nil }
func (f *fakeHS) ListPreAuthKeys(context.Context, uint) ([]hs.PreAuthKey, error) {
	return f.keys, f.keysErr
}

func (f *fakeHS) DeleteNode(_ context.Context, id types.NodeID) error {
	if err := f.nodeErr[id]; err != nil {
		return err
	}
	f.deletedNodes = append(f.deletedNodes, id)
	f.calls = append(f.calls, "node")

	return nil
}

func (f *fakeHS) DeleteUser(_ context.Context, id uint) error {
	if f.userErr != nil {
		return f.userErr
	}
	f.deletedUsers = append(f.deletedUsers, id)
	f.calls = append(f.calls, "user")

	return nil
}

// rig is a real store with an account linked to the spare user, an SSH key
// and an SSH assignment for it.
type rig struct {
	st      *store.Store
	account store.User
}

func newRig(t *testing.T) rig {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	ctx := t.Context()
	acct, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "alice", Email: "alice@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	id := int64(removeID)
	if acct, err = st.LinkHeadscaleUser(ctx, acct.ID, &id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddSSHKey(ctx, store.SSHKey{HeadscaleUserID: uint64(removeID), PublicKey: "ssh-ed25519 AAAA test", Fingerprint: "SHA256:test", Label: "laptop"}, acct.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSSHRow(ctx, "app-1", "deploy", []uint64{uint64(removeID)}); err != nil {
		t.Fatal(err)
	}

	return rig{st: st, account: acct}
}

func (r rig) linkOf(t *testing.T) *int64 {
	t.Helper()

	u, err := r.st.UserByID(t.Context(), r.account.ID)
	if err != nil {
		t.Fatal(err)
	}

	return u.HeadscaleUserID
}

func (r rig) sshOwners(t *testing.T) (keys, rows []uint64) {
	t.Helper()

	ks, _ := r.st.ListSSHKeys(t.Context(), nil)
	for _, k := range ks {
		keys = append(keys, k.HeadscaleUserID)
	}
	as, _ := r.st.ListSSHAssignments(t.Context())
	for _, a := range as {
		rows = append(rows, a.HeadscaleUserID)
	}

	return keys, rows
}

func mergeable() *fakeHS {
	mk := key.NewMachine().Public()

	return &fakeHS{
		users: users(true),
		nodes: []types.Node{node(10, "laptop-old", removeID, mk), node(11, "laptop", keepID, mk)},
	}
}

func TestMergeRemovesOldRecordsMovesDataAndDeletesLast(t *testing.T) {
	r := newRig(t)
	h := mergeable()

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	if err != nil {
		t.Fatal(err)
	}

	if !res.Done || len(h.deletedNodes) != 1 || h.deletedNodes[0] != 10 || len(h.deletedUsers) != 1 || h.deletedUsers[0] != removeID {
		t.Fatalf("result %+v, deleted nodes %v users %v", res, h.deletedNodes, h.deletedUsers)
	}
	if res.Moved.SSHKeys != 1 || res.Moved.SSHRows != 1 || res.Moved.AccountID == nil || res.Moved.AccountUnlinked {
		t.Errorf("moved %+v", res.Moved)
	}
	if link := r.linkOf(t); link == nil || *link != int64(keepID) {
		t.Errorf("account link %v, want the kept user", link)
	}
	if keys, rows := r.sshOwners(t); len(keys) != 1 || keys[0] != uint64(keepID) || len(rows) != 1 || rows[0] != uint64(keepID) {
		t.Errorf("ssh keys %v rows %v, want both on the kept user", keys, rows)
	}
}

// #70: Headscale v0.29.3 does not rebuild its peer maps when a user is
// deleted, so devices kept the old meaning of "name@" until they reconnected.
// After the delete, the merge writes the policy back unchanged, which makes
// Headscale reload it and rebuild them.
func TestMergeReappliesThePolicyAfterTheDelete(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policy = `{"acls":[{"action":"accept","src":["alice@"],"dst":["*:*"]}]}`

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.calls, ","); got != "node,user,policy" {
		t.Errorf("order %s, want the policy written last", got)
	}
	if len(h.setPolicy) != 1 || h.setPolicy[0] != h.policy || !res.PeersRefreshed || res.Warning != "" {
		t.Errorf("set %v, result %+v", h.setPolicy, res)
	}
}

func TestMergeWarnsWhenThePolicyCannotBeReapplied(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policy = `{"acls":[]}`
	h.setErr = errors.New("update is disabled for modes other than 'database'")

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	if err != nil {
		t.Fatalf("a failed refresh must not fail a finished merge: %v", err)
	}
	if !res.Done || res.PeersRefreshed || !strings.Contains(res.Warning, "tailscale down") {
		t.Errorf("result %+v", res)
	}
	// #78: plain words for the person, the raw error only in the audit.
	if strings.Contains(res.Warning, "update is disabled") || strings.Contains(res.Warning, "re-applying") {
		t.Errorf("warning shows the raw error: %q", res.Warning)
	}
	a := AuditEntry(res, nil)
	if !strings.Contains(string(a.After), `"warning"`) || !strings.Contains(string(a.After), "update is disabled") {
		t.Errorf("audit after %s, want the warning and the raw error kept", a.After)
	}
}

func TestMergeWithoutAPolicyHasNothingToRefresh(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policyErr = errors.New(`headscale GET /api/v1/policy: 500: {"message":"loading ACL from database: acl policy not found"}`)

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	if err != nil || res.Warning != "" || len(h.setPolicy) != 0 {
		t.Errorf("err %v result %+v set %v", err, res, h.setPolicy)
	}
}

func TestMergeUnlinksWhenTheKeptUserHasItsOwnAccount(t *testing.T) {
	r := newRig(t)
	other, _ := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "alice2", Email: "alice2@example.com"})
	id := int64(keepID)
	if _, err := r.st.LinkHeadscaleUser(t.Context(), other.ID, &id); err != nil {
		t.Fatal(err)
	}

	res, err := Merge(t.Context(), mergeable(), r.st, keepID, removeID, now, false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Moved.AccountUnlinked || r.linkOf(t) != nil {
		t.Errorf("moved %+v link %v, want the spare user's account unlinked", res.Moved, r.linkOf(t))
	}
}

func TestMergeRefusalChangesNothing(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.nodes = append(h.nodes, node(12, "phone", removeID, key.NewMachine().Public()))

	_, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	var refused *RefusedError
	if !errors.As(err, &refused) || !strings.Contains(refused.Problem, "phone") {
		t.Fatalf("err %v, want a refusal naming the phone", err)
	}
	if len(h.deletedNodes)+len(h.deletedUsers) != 0 {
		t.Errorf("refusal deleted nodes %v users %v", h.deletedNodes, h.deletedUsers)
	}
	if link := r.linkOf(t); link == nil || *link != int64(removeID) {
		t.Error("refusal moved the account link")
	}
}

func TestMergeRefusesWithoutTheKeyList(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.keysErr = errors.New("upstream down")

	if _, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false); err == nil || len(h.deletedNodes) != 0 {
		t.Fatalf("err %v deleted %v, want a refusal before any change", err, h.deletedNodes)
	}
}

func TestMergeStoppedAtAnOldRecordSaysWhatWasRemoved(t *testing.T) {
	r := newRig(t)
	mk1, mk2 := key.NewMachine().Public(), key.NewMachine().Public()
	h := &fakeHS{
		users: users(true),
		nodes: []types.Node{
			node(10, "laptop-old", removeID, mk1), node(11, "laptop", keepID, mk1),
			node(20, "phone-old", removeID, mk2), node(21, "phone", keepID, mk2),
		},
		nodeErr: map[types.NodeID]error{20: errors.New("boom")},
	}

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	var partial *PartialError
	if !errors.As(err, &partial) {
		t.Fatalf("err %v, want a partial error", err)
	}
	if !strings.Contains(partial.Message, "laptop-old") || !strings.Contains(partial.Message, "phone-old") || res.Done {
		t.Errorf("message %q done %v", partial.Message, res.Done)
	}
	if len(h.deletedUsers) != 0 {
		t.Error("user deleted after a failed record removal")
	}
	if link := r.linkOf(t); link == nil || *link != int64(removeID) {
		t.Error("account moved although the merge stopped")
	}
}

// A failed delete rolls Headboard's side back: SSH keys and the link stay on
// the spare user, which still exists.
func TestMergeRollsBackWhenHeadscaleRefusesTheDelete(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.userErr = errors.New("user still has nodes")

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	var partial *PartialError
	if !errors.As(err, &partial) || !strings.Contains(partial.Message, "laptop-old") || res.Done {
		t.Fatalf("err %v result %+v, want a partial error naming the removed record", err, res)
	}
	if link := r.linkOf(t); link == nil || *link != int64(removeID) {
		t.Errorf("link %v, want it rolled back to the spare user", link)
	}
	if keys, rows := r.sshOwners(t); keys[0] != uint64(removeID) || rows[0] != uint64(removeID) {
		t.Errorf("ssh keys %v rows %v, want them rolled back", keys, rows)
	}

	// Without old records to remove, the same failure is a plain error.
	r2 := newRig(t)
	h2 := &fakeHS{users: users(true), userErr: errors.New("nope")}
	if _, err := Merge(t.Context(), h2, r2.st, keepID, removeID, now, false); err == nil || errors.As(err, &partial) {
		t.Errorf("err %v, want a plain error", err)
	}
}

// #77: with the policy in a file, Headboard cannot save it, so it says so
// before deleting anything and needs the merge confirmed after that.
func TestMergeInFileModeIsRefusedUntilConfirmedAndChangesNothing(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policy, h.inFile = `{"acls":[]}`, true

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false)
	var refused *RefusedError
	if !errors.As(err, &refused) || !strings.Contains(refused.Problem, "keeps the policy in a file") {
		t.Fatalf("err %v", err)
	}
	if len(h.calls) != 0 || res.Plan.PeerRefresh != RefreshFile || res.Plan.PeerRefreshNote != FileModeNote {
		t.Errorf("calls %v plan %+v; nothing may change before the confirmation", h.calls, res.Plan)
	}
}

func TestMergeInFileModeConfirmedWarnsAndDoesNotTryToSave(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policy, h.inFile = `{"acls":[]}`, true

	res, err := Merge(t.Context(), h, r.st, keepID, removeID, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.calls, ","); got != "node,user" {
		t.Errorf("calls %s, want no policy write in file mode", got)
	}
	if !res.Done || res.PeersRefreshed || !strings.Contains(res.Warning, "keeps the policy in a file") || res.RefreshErr != nil {
		t.Errorf("result %+v", res)
	}
}

func TestMergeRefusesWhenThePolicyCannotBeRead(t *testing.T) {
	r := newRig(t)
	h := mergeable()
	h.policyErr = errors.New("headscale GET /api/v1/policy: 502")

	if _, err := Merge(t.Context(), h, r.st, keepID, removeID, now, false); err == nil || len(h.calls) != 0 {
		t.Errorf("err %v calls %v", err, h.calls)
	}
}

func TestPeerRefreshFor(t *testing.T) {
	for _, tt := range []struct {
		p    hs.Policy
		err  error
		want string
	}{
		{hs.Policy{HuJSON: "{}", UpdatedAt: "2026-12-01T00:00:00Z"}, nil, RefreshSave},
		{hs.Policy{HuJSON: "{}"}, nil, RefreshFile},
		{hs.Policy{}, nil, RefreshNone},
		{hs.Policy{}, errors.New("loading ACL from database: acl policy not found"), RefreshNone},
	} {
		if got, err := PeerRefreshFor(tt.p, tt.err); got != tt.want || err != nil {
			t.Errorf("%+v %v: got %q %v, want %q", tt.p, tt.err, got, err, tt.want)
		}
	}
}
