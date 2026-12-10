// Package usermerge merges two Headscale users that share a name: the one
// Headscale created at an identity-provider sign-in (it has a provider
// identifier) and one created by hand. Headscale allows that pair, but then
// "name@" in the policy is ambiguous and the policy no longer compiles.
//
// What Headscale v0.29.3 can and cannot do decides the shape of a merge:
//
//   - It cannot change a device's owner (MoveNode was removed). A device moves
//     only by signing in again as the other user, which leaves its old record
//     behind under the old user with the same machine key. A merge removes
//     those old records; a device that has not signed in again blocks it.
//   - Deleting a user is refused while it owns devices, and deletes its
//     pre-auth keys. Tagged devices have no owner and are not affected.
//
// So a merge removes the old records first, then moves Headboard's own data
// (SSH keys, SSH assignments, the linked account) and deletes the user in one
// step: the database transaction commits only when Headscale's delete worked.
package usermerge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/store"
)

// MergeUser names a Headscale user.
type MergeUser struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email,omitempty"`
	ProviderID string `json:"providerId,omitempty"`
}

// MergeDevice names a device record.
type MergeDevice struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}

// MergePlan is what merging Remove into Keep would do, or why it cannot be done
// now.
type MergePlan struct {
	Name   string    `json:"name"`
	Keep   MergeUser `json:"keep"`
	Remove MergeUser `json:"remove"`
	// Stale are Remove's device records whose machine already signed in
	// again as Keep (same machine key). The merge removes them; the device
	// itself keeps working under Keep.
	Stale []MergeDevice `json:"stale"`
	// Waiting are Remove's devices that have not signed in as Keep yet.
	// Headscale cannot move them, so each one blocks the merge.
	Waiting []MergeDevice `json:"waiting"`
	// ActiveKeys are Remove's pre-auth keys that can still enrol a device;
	// Headscale would delete them with the user, so they block the merge.
	ActiveKeys []string `json:"activeKeys"`
	// OldKeys counts Remove's used or expired keys, which Headscale deletes
	// with the user. They can no longer enrol anything.
	OldKeys int `json:"oldKeys"`
	// SameEmail is true when both users carry the same, non-empty e-mail:
	// the only case an automatic merge accepts.
	SameEmail bool `json:"sameEmail"`
	// EmailNote says when the e-mails differ or one is missing, which is why
	// the automatic merge left the pair alone. Empty when they match.
	EmailNote string `json:"emailNote,omitempty"`
	// PeerRefresh is what happens to the devices' peer lists after the
	// delete: "save" (Headboard saves the policy again), "file" (Headscale
	// keeps the policy in a file, so Headboard cannot; devices may have to
	// reconnect) or "none" (no policy, nothing to refresh). Empty until the
	// policy was read.
	PeerRefresh string `json:"peerRefresh,omitempty"`
	// PeerRefreshNote says the "file" case in a sentence for the person.
	PeerRefreshNote string `json:"peerRefreshNote,omitempty"`
	// Problem is why the merge cannot run now, in a sentence for the
	// person reading it. Empty means it can.
	Problem string `json:"problem,omitempty"`
}

func ref(u types.User) MergeUser {
	r := MergeUser{ID: u.ID, Name: u.Name, Email: u.Email}
	if u.ProviderIdentifier.Valid {
		r.ProviderID = u.ProviderIdentifier.String
	}

	return r
}

// keyActive is the rule the Keys page and revoke-active use: not expired, and
// not a single-use key that was already used.
func keyActive(k hs.PreAuthKey, now time.Time) bool {
	if k.Expiry != nil && !k.Expiry.After(now) {
		return false
	}

	return !k.Used || k.Reusable
}

// Build works out merging removeID into keepID. keys may hold every user's
// keys; only Remove's are counted.
func Build(users []types.User, nodes []types.Node, keys []hs.PreAuthKey, keepID, removeID uint, now time.Time) MergePlan {
	var p MergePlan
	var keep, remove *types.User

	for i := range users {
		switch users[i].ID {
		case keepID:
			keep = &users[i]
		case removeID:
			remove = &users[i]
		}
	}

	if keepID == removeID {
		p.Problem = "Pick two different users."

		return p
	}

	if keep == nil || remove == nil {
		p.Problem = "One of the two users no longer exists; reload the page."

		return p
	}

	p.Name, p.Keep, p.Remove = keep.Name, ref(*keep), ref(*remove)
	p.SameEmail = keep.Email != "" && strings.EqualFold(keep.Email, remove.Email)
	p.EmailNote = EmailNote(p.Keep, p.Remove)
	p.Stale, p.Waiting, p.ActiveKeys = []MergeDevice{}, []MergeDevice{}, []string{}

	switch {
	case !strings.EqualFold(keep.Name, remove.Name):
		p.Problem = fmt.Sprintf("Only users with the same name are merged; %s and %s differ.", keep.Name, remove.Name)

		return p
	case p.Keep.ProviderID != "" && p.Remove.ProviderID != "":
		p.Problem = fmt.Sprintf("Both users named %s signed in through the identity provider, so Headboard cannot tell which one is spare. Remove the unused one by hand once it owns no devices.", keep.Name)

		return p
	case p.Keep.ProviderID == "" && p.Remove.ProviderID == "":
		p.Problem = fmt.Sprintf("Neither user named %s comes from the identity provider; rename one of them instead.", keep.Name)

		return p
	case p.Keep.ProviderID == "":
		p.Problem = fmt.Sprintf("The user that stays must be the one from the identity provider; merge %s into it instead.", keep.Name)

		return p
	}

	// The kept user's machines, by machine key: a removed user's device whose
	// machine is here already signed in again as the kept user.
	moved := map[string]bool{}
	for _, n := range nodes {
		if n.UserID != nil && *n.UserID == keepID && !n.MachineKey.IsZero() {
			moved[n.MachineKey.String()] = true
		}
	}

	for _, n := range nodes {
		if n.UserID == nil || *n.UserID != removeID {
			continue // tagged devices have no owner and are not affected
		}

		d := MergeDevice{ID: uint64(n.ID), Name: nodeName(n)}
		if !n.MachineKey.IsZero() && moved[n.MachineKey.String()] {
			p.Stale = append(p.Stale, d)
		} else {
			p.Waiting = append(p.Waiting, d)
		}
	}

	for _, k := range keys {
		if k.UserID != removeID {
			continue
		}
		if keyActive(k, now) {
			p.ActiveKeys = append(p.ActiveKeys, k.ID)
		} else {
			p.OldKeys++
		}
	}

	switch {
	case len(p.Waiting) > 0:
		p.Problem = fmt.Sprintf(
			"%s still owns %s (%s). Headscale cannot change a device's owner, so each one has to sign in again as the %s from the identity provider: "+
				"on each device run tailscale up --force-reauth and sign in with the identity provider. "+
				"(Reassign cannot do it while two users share the name: Headscale registers by name.) Then merge again.",
			remove.Name, plural(len(p.Waiting), "device"), names(p.Waiting), keep.Name)
	case len(p.ActiveKeys) > 0:
		p.Problem = fmt.Sprintf(
			"%s still has %s that can enrol a device, and Headscale would delete %s with the user. Revoke %s on the Keys page first.",
			remove.Name, plural(len(p.ActiveKeys), "pre-auth key"), them(len(p.ActiveKeys)), them(len(p.ActiveKeys)))
	}

	return p
}

func nodeName(n types.Node) string {
	if n.GivenName != "" {
		return n.GivenName
	}

	return n.Hostname
}

func names(ds []MergeDevice) string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Name)
	}

	return strings.Join(out, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}

	return fmt.Sprintf("%d %ss", n, word)
}

func them(n int) string {
	if n == 1 {
		return "it"
	}

	return "them"
}

// Duplicate is a name that more than one Headscale user has.
type Duplicate struct {
	Name  string      `json:"name"`
	Users []MergeUser `json:"users"`
}

// Duplicates lists every name (compared case-insensitively) that more than
// one user has, in name order.
func Duplicates(users []types.User) []Duplicate {
	groups := map[string][]MergeUser{}
	for _, u := range users {
		k := strings.ToLower(u.Name)
		groups[k] = append(groups[k], ref(u))
	}

	out := []Duplicate{}
	for _, g := range groups {
		if len(g) > 1 {
			slices.SortFunc(g, func(a, b MergeUser) int { return int(a.ID) - int(b.ID) })
			out = append(out, Duplicate{Name: g[0].Name, Users: g})
		}
	}
	slices.SortFunc(out, func(a, b Duplicate) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })

	return out
}

// Pair is the user to keep (from the identity provider) and the one to
// remove (made by hand), when a duplicate has exactly that shape.
func (d Duplicate) Pair() (keep, remove MergeUser, ok bool) {
	if len(d.Users) != 2 {
		return MergeUser{}, MergeUser{}, false
	}

	a, b := d.Users[0], d.Users[1]
	switch {
	case a.ProviderID != "" && b.ProviderID == "":
		return a, b, true
	case b.ProviderID != "" && a.ProviderID == "":
		return b, a, true
	}

	return MergeUser{}, MergeUser{}, false
}

// AutoCandidate reports whether a duplicate is clearly one person: one user
// from the identity provider, one made by hand, and the same non-empty
// e-mail on both. The name alone is not enough: alice@one.example and
// alice@two.example both become "alice".
func (d Duplicate) AutoCandidate() bool {
	keep, remove, ok := d.Pair()

	return ok && keep.Email != "" && strings.EqualFold(keep.Email, remove.Email)
}

// AutoSkipReason says why the automatic merge leaves this duplicate to an
// admin, in a phrase that names no e-mail address (it goes to the log); ""
// for an automatic candidate.
func (d Duplicate) AutoSkipReason() string {
	keep, remove, ok := d.Pair()
	switch {
	case len(d.Users) > 2:
		return fmt.Sprintf("%d users share the name", len(d.Users))
	case !ok && d.Users[0].ProviderID != "":
		return "both users came from the identity provider"
	case !ok:
		return "neither user came from the identity provider"
	case keep.Email == "" && remove.Email == "":
		return "neither user has an e-mail"
	case remove.Email == "":
		return "the hand-made user has no e-mail"
	case keep.Email == "":
		return "the identity-provider user has no e-mail"
	case !strings.EqualFold(keep.Email, remove.Email):
		return "the e-mails differ"
	}

	return ""
}

// EmailNote is the e-mail part of AutoSkipReason for a person: it names the
// addresses so an admin can tell whether the two users are one person. ""
// when the e-mails match or the duplicate is not a mergeable pair.
func (d Duplicate) EmailNote() string {
	keep, remove, ok := d.Pair()
	if !ok || d.AutoCandidate() {
		return ""
	}

	return EmailNote(keep, remove)
}

// EmailNote compares the e-mails of the kept and the removed user.
func EmailNote(keep, remove MergeUser) string {
	switch {
	case keep.Email != "" && strings.EqualFold(keep.Email, remove.Email):
		return ""
	case keep.Email == "" && remove.Email == "":
		return "Neither user has an e-mail, so Headboard cannot tell they are one person and did not merge them automatically. Check before merging."
	case remove.Email == "":
		return "The hand-made user has no e-mail, so Headboard cannot tell it is " + keep.Email + " and did not merge them automatically. Check before merging."
	case keep.Email == "":
		return "The user from the identity provider has no e-mail, so Headboard cannot tell it is " + remove.Email + " and did not merge them automatically. Check before merging."
	}

	return "The e-mails differ (hand-made " + remove.Email + ", identity provider " + keep.Email + "), so Headboard did not merge them automatically. Merge only if they are the same person."
}

// Headscale is what a merge reads and changes upstream.
type Headscale interface {
	ListUsers(ctx context.Context) ([]types.User, error)
	ListNodes(ctx context.Context) ([]types.Node, error)
	ListPreAuthKeys(ctx context.Context, userID uint) ([]hs.PreAuthKey, error)
	DeleteNode(ctx context.Context, id types.NodeID) error
	DeleteUser(ctx context.Context, id uint) error
	Policy(ctx context.Context) (hs.Policy, error)
	SetPolicy(ctx context.Context, hujson string) (hs.Policy, error)
}

// Store is where Headboard's own data for a user lives.
type Store interface {
	MergeHeadscaleUser(ctx context.Context, from, to uint64, commit func() error) (store.MergeMoved, error)
}

// MergeResult is what a merge did.
type MergeResult struct {
	Plan MergePlan `json:"plan"`
	// RemovedRecords are the old device records that were removed.
	RemovedRecords []MergeDevice `json:"removedRecords"`
	// Moved is Headboard's own data that moved to the kept user.
	Moved store.MergeMoved `json:"moved"`
	// Done is true once the spare user is deleted.
	Done bool `json:"done"`
	// PeersRefreshed is true when Headboard re-applied the policy after the
	// delete, so connected devices got fresh peer lists.
	PeersRefreshed bool `json:"peersRefreshed"`
	// Warning is set when peer lists were not refreshed: devices may need to
	// reconnect to see their peers again. Plain words; the raw Headscale
	// error is in RefreshErr.
	Warning string `json:"warning,omitempty"`
	// RefreshErr is the raw error of an unexpected failed refresh, for the
	// server log and the audit entry only.
	RefreshErr error `json:"-"`
}

// Peer refresh modes, see MergePlan.PeerRefresh.
const (
	RefreshSave = "save"
	RefreshFile = "file"
	RefreshNone = "none"
)

// FileModeNote is what the dialog shows up front when Headscale keeps the
// policy in a file.
const FileModeNote = "Headscale keeps the policy in a file, so Headboard cannot refresh the devices' peer lists after the merge. " +
	"Afterwards, run tailscale down and then tailscale up on the affected devices, or restart their tailscaled."

// ErrNoRefreshNotAccepted refuses a merge in file mode that the caller did
// not confirm after seeing FileModeNote.
var ErrNoRefreshNotAccepted = errors.New("not confirmed")

// PeerRefreshFor decides, from a fresh read of the policy, whether the merge
// can refresh peer lists afterwards. An error other than "no policy stored"
// means it cannot tell.
func PeerRefreshFor(p hs.Policy, err error) (string, error) {
	switch {
	case err != nil && strings.Contains(err.Error(), "policy not found"):
		// No policy at all: every device sees every other one.
		return RefreshNone, nil
	case err != nil:
		return "", err
	case strings.TrimSpace(p.HuJSON) == "":
		return RefreshNone, nil
	case p.InFile():
		return RefreshFile, nil
	}

	return RefreshSave, nil
}

// SetPeerRefresh fills the plan's peer-refresh fields.
func (p *MergePlan) SetPeerRefresh(mode string) {
	p.PeerRefresh = mode
	p.PeerRefreshNote = ""
	if mode == RefreshFile {
		p.PeerRefreshNote = FileModeNote
	}
}

// ReconnectHint is what a person does when devices do not see their peers
// after a merge.
const ReconnectHint = "If a device cannot reach its peers, run tailscale down and then tailscale up on it, or restart its tailscaled."

// refreshPeers re-applies the current policy unchanged. Headscale v0.29.3
// recomputes the policy when a user is deleted but does not rebuild its peer
// maps, so a rule naming the merged user (name@) keeps its old meaning for
// connected devices: they miss peers until they reconnect. Writing the policy
// makes Headscale reload it and rebuild the peer maps (ReloadPolicy).
func refreshPeers(ctx context.Context, h Headscale) error {
	p, err := h.Policy(ctx)
	if err != nil {
		return fmt.Errorf("reading the policy: %w", err)
	}
	if _, err := h.SetPolicy(ctx, p.HuJSON); err != nil {
		return fmt.Errorf("saving the policy: %w", err)
	}

	return nil
}

// RefusedError is a merge that did not start: nothing was changed.
type RefusedError struct{ Problem string }

func (e *RefusedError) Error() string { return e.Problem }

// PartialError is a merge that changed something and then stopped. Message
// says exactly what was done; the users are still both there.
type PartialError struct {
	MergeResult MergeResult
	Message     string
	Err         error
}

func (e *PartialError) Error() string { return e.Message }
func (e *PartialError) Unwrap() error { return e.Err }

// Merge reads Headscale afresh, plans merging removeID into keepID and, when
// nothing blocks it, carries it out. A refusal changes nothing. A failure
// after old records were removed is a PartialError naming them: those devices
// already work under the kept user, and merging again finishes the job.
//
// When Headscale keeps the policy in a file, peer lists cannot be refreshed
// afterwards; the merge then runs only with acceptNoRefresh, which a caller
// sets after showing FileModeNote.
func Merge(ctx context.Context, h Headscale, st Store, keepID, removeID uint, now time.Time, acceptNoRefresh bool) (MergeResult, error) {
	users, err := h.ListUsers(ctx)
	if err != nil {
		return MergeResult{}, fmt.Errorf("listing users: %w", err)
	}

	nodes, err := h.ListNodes(ctx)
	if err != nil {
		return MergeResult{}, fmt.Errorf("listing devices: %w", err)
	}

	// Without the key list the merge could delete a key that still enrols
	// devices, so a failed list refuses rather than guessing.
	keys, err := h.ListPreAuthKeys(ctx, 0)
	if err != nil {
		return MergeResult{}, fmt.Errorf("listing pre-auth keys: %w", err)
	}

	res := MergeResult{Plan: Build(users, nodes, keys, keepID, removeID, now), RemovedRecords: []MergeDevice{}}
	if res.Plan.Problem != "" {
		return res, &RefusedError{Problem: res.Plan.Problem}
	}

	// Whether the peer lists can be refreshed is known before anything is
	// deleted, so a file-mode policy is said up front, not found out after.
	mode, err := PeerRefreshFor(h.Policy(ctx))
	if err != nil {
		return res, fmt.Errorf("reading the policy: %w", err)
	}
	res.Plan.SetPeerRefresh(mode)
	if mode == RefreshFile && !acceptNoRefresh {
		return res, &RefusedError{Problem: FileModeNote + " Confirm the merge again to go ahead."}
	}

	for _, d := range res.Plan.Stale {
		if err := h.DeleteNode(ctx, types.NodeID(d.ID)); err != nil {
			return res, &PartialError{
				MergeResult: res, Err: err,
				Message: removedSoFar(res) + fmt.Sprintf("Could not remove the old record of %s, so %s was not deleted. Merge again to finish.", d.Name, res.Plan.Remove.Name),
			}
		}
		res.RemovedRecords = append(res.RemovedRecords, d)
	}

	moved, err := st.MergeHeadscaleUser(ctx, uint64(removeID), uint64(keepID), func() error {
		return h.DeleteUser(ctx, removeID)
	})
	res.Moved = moved

	switch {
	case errors.Is(err, store.ErrMergeCommit):
		// Headscale deleted the user; Headboard's tables still name it.
		res.Done = true
		res.refreshPeers(ctx, h)

		return res, &PartialError{
			MergeResult: res, Err: err,
			Message: fmt.Sprintf("%s was deleted in Headscale, but Headboard could not move its SSH keys and linked account to %s. Link the account and add the keys again by hand.", res.Plan.Remove.Name, res.Plan.Keep.Name),
		}
	case err != nil && len(res.RemovedRecords) > 0:
		return res, &PartialError{
			MergeResult: res, Err: err,
			Message: removedSoFar(res) + fmt.Sprintf("Deleting %s failed, so nothing else changed. Merge again to finish.", res.Plan.Remove.Name),
		}
	case err != nil:
		return res, fmt.Errorf("deleting %s: %w", res.Plan.Remove.Name, err)
	}

	res.Done = true
	res.refreshPeers(ctx, h)

	return res, nil
}

// refreshPeers runs the refresh after the user is gone and records how it went.
func (r *MergeResult) refreshPeers(ctx context.Context, h Headscale) {
	switch r.Plan.PeerRefresh {
	case RefreshNone:
		return
	case RefreshFile:
		r.Warning = "Peer lists were not refreshed, because Headscale keeps the policy in a file. " + ReconnectHint
		return
	}

	if err := refreshPeers(ctx, h); err != nil {
		r.RefreshErr = err
		r.Warning = "Headscale did not accept the policy when Headboard saved it again, so peer lists were not refreshed. " + ReconnectHint
		return
	}
	r.PeersRefreshed = true
}

func removedSoFar(r MergeResult) string {
	if len(r.RemovedRecords) == 0 {
		return ""
	}

	return fmt.Sprintf("Removed the old device records of %s; those devices already use %s. ", names(r.RemovedRecords), r.Plan.Keep.Name)
}

// AuditEntry is the user.merge row for a merge that changed something; the
// caller fills in the actor ("system" for an automatic merge). After carries
// the result, and for a merge that stopped partway, what it did.
func AuditEntry(res MergeResult, err error) store.AuditEntry {
	after := map[string]any{
		"done":           res.Done,
		"removedRecords": res.RemovedRecords,
		"moved":          res.Moved,
		"oldKeys":        res.Plan.OldKeys,
		"peersRefreshed": res.PeersRefreshed,
	}
	if res.Warning != "" {
		after["warning"] = res.Warning
	}
	if res.RefreshErr != nil {
		after["refreshError"] = res.RefreshErr.Error()
	}
	if err != nil {
		after["message"] = err.Error()
	}

	b, _ := json.Marshal(map[string]any{"keep": res.Plan.Keep, "remove": res.Plan.Remove})
	a, _ := json.Marshal(after)

	return store.AuditEntry{
		Action:      "user.merge",
		TargetType:  "user",
		TargetID:    strconv.FormatUint(uint64(res.Plan.Keep.ID), 10),
		TargetLabel: res.Plan.Keep.Name,
		Before:      b,
		After:       a,
	}
}

// Changed reports whether a merge attempt changed anything, so it must be
// audited: it removed an old record or got as far as the delete.
func Changed(res MergeResult) bool { return res.Done || len(res.RemovedRecords) > 0 }
