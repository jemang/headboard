package auth

import (
	"context"
	"time"

	"github.com/jemang/headboard/internal/store"
)

// Capability is a thing a person can do. Handlers name a capability rather than
// a role, so adding a role later does not mean auditing every handler.
type Capability string

const (
	// CapViewSelf covers a member's own devices and the rules affecting
	// them. Everyone who can log in has it.
	CapViewSelf Capability = "view:self"

	// CapViewAll covers every device and user in the tailnet.
	CapViewAll Capability = "view:all"

	// CapManageDevices covers rename, tags, routes, expiry and deletion of
	// any device, plus approving pending registrations.
	CapManageDevices Capability = "manage:devices"

	// CapManagePolicy covers reading and writing the ACL document.
	CapManagePolicy Capability = "manage:policy"

	// CapManageUsers covers Headscale users, Headboard roles and account
	// links.
	CapManageUsers Capability = "manage:users"

	// CapManageKeys covers pre-auth keys and API keys, which mint
	// credentials.
	CapManageKeys Capability = "manage:keys"

	// CapViewAudit covers the audit log.
	CapViewAudit Capability = "view:audit"

	// CapManageOwners covers promoting and demoting owners.
	CapManageOwners Capability = "manage:owners"

	// CapManageSSH covers SSH keys, who may log in where, and the agents
	// that write authorized_keys. It is a login credential, so it stays with
	// the roles that can already manage users.
	CapManageSSH Capability = "manage:ssh"

	// CapManageSettings covers the Settings page: options that change how
	// Headboard behaves for everyone (session lifetime, passkeys, alerts).
	// Owner only, like promoting owners.
	CapManageSettings Capability = "manage:settings"
)

// capabilities is the whole authorisation model, in one readable table.
//
// network-admin deliberately has policy and device control but no user
// management: it is the role for someone who runs the network without being
// able to grant themselves more access. auditor is read-only on purpose,
// including the audit log.
var capabilities = map[store.Role]map[Capability]bool{
	store.RoleOwner: {
		CapViewSelf: true, CapViewAll: true, CapManageDevices: true,
		CapManagePolicy: true, CapManageUsers: true, CapManageKeys: true,
		CapViewAudit: true, CapManageOwners: true, CapManageSSH: true,
		CapManageSettings: true,
	},
	store.RoleAdmin: {
		CapViewSelf: true, CapViewAll: true, CapManageDevices: true,
		CapManagePolicy: true, CapManageUsers: true, CapManageKeys: true,
		CapViewAudit: true, CapManageSSH: true,
	},
	store.RoleNetworkAdmin: {
		CapViewSelf: true, CapViewAll: true, CapManageDevices: true,
		CapManagePolicy: true, CapViewAudit: true,
	},
	store.RoleAuditor: {
		CapViewSelf: true, CapViewAll: true, CapViewAudit: true,
	},
	store.RoleMember: {
		CapViewSelf: true,
	},
}

// Can reports whether a role has a capability.
func Can(role store.Role, cap Capability) bool {
	return capabilities[role][cap]
}

// Capabilities lists everything a role may do, for the UI to hide what it
// cannot use. Hiding is a courtesy; the server checks regardless.
func Capabilities(role store.Role) []Capability {
	granted := capabilities[role]

	out := make([]Capability, 0, len(granted))

	for _, c := range allCapabilities {
		if granted[c] {
			out = append(out, c)
		}
	}

	return out
}

// allCapabilities fixes the order Capabilities returns, so the API response is
// stable between requests.
var allCapabilities = []Capability{
	CapViewSelf, CapViewAll, CapManageDevices, CapManagePolicy,
	CapManageUsers, CapManageKeys, CapViewAudit, CapManageOwners,
	CapManageSSH, CapManageSettings,
}

// Principal is the authenticated caller.
type Principal struct {
	User store.User
	// IP is the client address, recorded with every change the caller makes.
	IP string
	// UserAgent is the caller's browser and system as the request reported
	// them, recorded beside the address.
	UserAgent string
	// SudoUntil is when this session's sudo ends; zero when it is not on.
	SudoUntil time.Time
	// ReauthAt is when the caller last re-authenticated at the identity
	// provider on purpose; zero when they have not.
	ReauthAt time.Time
}

// NeedsPin reports whether a role must hold a sudo PIN: any role that can
// change the network, its people or its keys.
func NeedsPin(role store.Role) bool {
	for _, c := range []Capability{CapManageDevices, CapManagePolicy, CapManageUsers, CapManageKeys, CapManageSSH, CapManageOwners} {
		if Can(role, c) {
			return true
		}
	}

	return false
}

// Can reports whether the caller has a capability.
func (p Principal) Can(cap Capability) bool { return Can(p.User.Role, cap) }

// OwnsHeadscaleUser reports whether the caller is the Headscale user that owns
// a device. Used by member-scoped endpoints to answer "is this mine".
func (p Principal) OwnsHeadscaleUser(id *uint) bool {
	if id == nil || p.User.HeadscaleUserID == nil {
		return false
	}

	return int64(*id) == *p.User.HeadscaleUserID
}

type principalKey struct{}

// WithPrincipal attaches the caller to a context.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom reads the caller back out.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)

	return p, ok
}
