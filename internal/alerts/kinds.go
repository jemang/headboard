package alerts

import (
	"sync"

	"github.com/jemang/headboard/internal/keyreminder"
	"github.com/jemang/headboard/internal/notify"
)

// KindInfo describes one notification kind for the people who receive it:
// the Account page lists every kind with its own e-mail switch, and the
// severity switches' hints are built from the same list.
type KindInfo struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// Severity is the kind's usual severity. Without a per-kind choice, the
	// switch of this severity decides whether it is e-mailed.
	Severity string `json:"severity"`
}

// kinds is every kind an admin can receive, in the order the Account page
// shows them within a severity. mail.failing is left out: it is in-app only.
var kinds = []KindInfo{
	{KindHeadscaleDown, "Headscale unreachable", "Headboard's polls of Headscale have failed for 5 minutes, or Headscale rejects Headboard's API key.", notify.Critical},
	{keyreminder.Kind, "Headboard's API key expiring", "Headboard's Headscale API key expires: critical 3 and 1 days before and once expired, important 14 and 7 days before. A choice here covers all five reminders.", notify.Critical},
	{KindFailedLogins, "Repeated failed sign-ins", "Five failed sign-ins within 10 minutes from one address or for one account.", notify.Critical},
	{KindSudoLocked, "Sudo locked", "Sudo was locked after repeated wrong PINs.", notify.Critical},
	{KindPolicyBroken, "Access policy does not compile", "The live access policy has an error, so Headscale cannot apply changes.", notify.Critical},
	{KindPolicyTests, "Policy tests failing", "The policy's tests or sshTests fail against the live tailnet.", notify.Critical},
	{KindPasskeyClone, "Possible copied passkey", "A passkey sign-in was refused because its signature counter went backwards.", notify.Critical},

	{KindServerOffline, "Important device offline", "A device marked important has been offline longer than the threshold (30 minutes by default).", notify.Important},
	{KindRoutesPending, "Routes waiting for approval", "A device advertises subnet routes or an exit node that are not approved.", notify.Important},
	{KindNodeExpiring, "Device key expiring", "A device's node key expires within 7 days.", notify.Important},
	{KindVersionMismatch, "Headscale version differs", "Headscale runs a version other than the one Headboard was built for.", notify.Important},
	{KindAccountPending, "Account waiting for approval", "Someone signed in and waits for an owner or admin to approve them.", notify.Important},
	{KindNewSource, "Admin sign-in from a new address", "An owner or admin signed in from an address not seen for them before.", notify.Important},
	{KindAPIKeyChanged, "API key changed", "A Headscale API key was created, expired or deleted.", notify.Important},
	{KindPreAuthChanged, "Pre-auth key changed", "A pre-auth key was created or expired, or all active ones were revoked.", notify.Important},
	{KindPolicySaved, "Access policy saved", "Someone saved the access policy (who, never the content).", notify.Important},
	{KindAccountChanged, "Account changed", "A role changed, access was set, or a Headscale-user link changed.", notify.Important},
	{KindUserDuplicate, "Duplicate user name", "Two Headscale users share a name, so policy rules naming it are ambiguous; People shows how to merge them.", notify.Important},
	{KindUserMerged, "Users merged", "A hand-made Headscale user was merged into the same-name user from the identity provider, by an admin or automatically.", notify.Important},
	{KindPasskeyChanged, "Admin passkey changed", "An owner or admin added or removed a passkey, or an admin removed every passkey of an account.", notify.Important},

	{KindDeviceChanged, "Device removed or moved", "A device was deleted or reassigned to another user.", notify.Info},
	{KindHeadscaleBack, "Headscale reachable again", "Headscale answers again after it was unreachable.", notify.Info},
	{KindPreAuthExpiring, "Pre-auth key expiring", "A pre-auth key expires within 3 days, or expired in the last day.", notify.Info},
	{KindDatabaseSize, "Database is large", "Headboard's database and its write-ahead log are above 512 MB.", notify.Info},
}

var (
	kindsMu              sync.RWMutex
	serverOfflineDefault = notify.Important
)

// SetServerOfflineSeverity records the server-offline severity setting for the
// list of kinds, so the Account page files "Server offline" under the
// severity it is actually raised with.
func SetServerOfflineSeverity(severity string) {
	kindsMu.Lock()
	defer kindsMu.Unlock()

	serverOfflineDefault = notify.Important
	if severity == notify.Info {
		serverOfflineDefault = notify.Info
	}
}

// Kinds returns every kind an admin can receive, in display order.
func Kinds() []KindInfo {
	kindsMu.RLock()
	defer kindsMu.RUnlock()

	out := make([]KindInfo, len(kinds))
	copy(out, kinds)
	for i := range out {
		if out[i].Kind == KindServerOffline {
			out[i].Severity = serverOfflineDefault
		}
	}

	return out
}

// LookupKind reports a kind's description, and whether it is one.
func LookupKind(kind string) (KindInfo, bool) {
	for _, k := range Kinds() {
		if k.Kind == kind {
			return k, true
		}
	}

	return KindInfo{}, false
}
