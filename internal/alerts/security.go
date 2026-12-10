package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

// HandleAudit turns one audit entry into a notification, when it is one.
// Reads are never audited, so they never notify.
func (s *Sources) HandleAudit(ctx context.Context, e store.AuditEntry) {
	s.init()

	actor := e.ActorLabel
	if actor == "" {
		actor = "someone"
	}
	target := e.TargetLabel
	if target == "" {
		target = e.TargetID
	}

	switch e.Action {
	case "auth.login_failed":
		s.failedLogin(ctx, e)
		if reasonOf(e.After) == "possible cloned key" {
			s.notify(ctx, notify.Event{
				Kind: KindPasskeyClone, Severity: notify.Critical,
				Title:       "Possible cloned passkey for " + actor,
				Body:        "A passkey sign-in was refused because its signature counter went backwards, which happens when a key has been copied. Remove this account's passkeys on the People page and end its sessions.",
				Link:        "/activity",
				DedupeKey:   KindPasskeyClone + ":" + strings.ToLower(actor),
				ActorUserID: e.ActorUserID,
			})
		}

	case "passkey.add", "passkey.remove":
		s.passkeyChanged(ctx, e, actor)

	case "passkey.remove_all":
		s.notify(ctx, notify.Event{
			Kind: KindPasskeyChanged, Severity: notify.Important,
			Title:       fmt.Sprintf("%s removed every passkey of %s", actor, target),
			Body:        "They were signed out everywhere. Their password or identity provider still works.",
			Link:        "/people",
			DedupeKey:   KindPasskeyChanged + ":" + e.Action + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})

	case "sudo.locked":
		s.notify(ctx, notify.Event{
			Kind: KindSudoLocked, Severity: notify.Critical,
			Title:       "Sudo locked for " + actor + " after repeated wrong PINs",
			Body:        "Dangerous actions are blocked for this account for a while. If it was not them, someone has their session: end it and reset their password.",
			Link:        "/activity",
			DedupeKey:   KindSudoLocked + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})

	case "auth.login":
		s.login(ctx, e)

	case "apikey.create", "apikey.expire", "apikey.delete":
		s.notify(ctx, notify.Event{
			Kind: KindAPIKeyChanged, Severity: notify.Important,
			Title:       fmt.Sprintf("%s %s Headscale API key %s", actor, verb(e.Action), target),
			Body:        "API keys grant full administrator access to Headscale.",
			Link:        "/keys#apikeys",
			DedupeKey:   KindAPIKeyChanged + ":" + e.Action + ":" + target,
			ActorUserID: e.ActorUserID,
		})

	case "preauthkey.create", "preauthkey.expire", "preauthkey.revoke_active":
		title := fmt.Sprintf("%s %s pre-auth key %s", actor, verb(e.Action), target)
		if e.Action == "preauthkey.revoke_active" {
			title = actor + " revoked every active pre-auth key"
		}
		s.notify(ctx, notify.Event{
			Kind: KindPreAuthChanged, Severity: notify.Important,
			Title: title, Link: "/keys#preauth",
			DedupeKey:   KindPreAuthChanged + ":" + e.Action + ":" + target,
			ActorUserID: e.ActorUserID,
		})

	case "policy.save":
		// who, never what: the document stays in the policy history
		s.notify(ctx, notify.Event{
			Kind: KindPolicySaved, Severity: notify.Important,
			Title:       actor + " saved the access policy",
			Body:        "The change is in force on every device. The Access control page has the revision history.",
			Link:        "/acl",
			DedupeKey:   KindPolicySaved + ":" + actor,
			ActorUserID: e.ActorUserID,
		})

	case "account.role":
		before, after := roleOf(e.Before), roleOf(e.After)
		if before == after {
			return // saved without a change
		}
		title := fmt.Sprintf("%s changed the role of %s from %s to %s", actor, target, before, after)
		if isAdmin(after) && !isAdmin(before) {
			title = fmt.Sprintf("New %s: %s, made one by %s", after, target, actor)
		}
		s.notify(ctx, notify.Event{
			Kind: KindAccountChanged, Severity: notify.Important,
			Title: title, Link: "/people",
			DedupeKey:   KindAccountChanged + ":" + e.Action + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})

	case "account.admission":
		var before, after string
		_ = json.Unmarshal(e.Before, &before)
		_ = json.Unmarshal(e.After, &after)
		// it is no longer waiting
		s.resolve(ctx, KindAccountPending+":"+e.TargetID)
		if before == after {
			return
		}
		s.notify(ctx, notify.Event{
			Kind: KindAccountChanged, Severity: notify.Important,
			Title:       fmt.Sprintf("%s set the access of %s to %s", actor, target, after),
			Link:        "/people",
			DedupeKey:   KindAccountChanged + ":" + e.Action + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})

	case "account.link":
		if linkOf(e.Before) == linkOf(e.After) {
			return
		}
		s.notify(ctx, notify.Event{
			Kind: KindAccountChanged, Severity: notify.Important,
			Title:       fmt.Sprintf("%s changed which Headscale user %s is linked to", actor, target),
			Body:        "The link decides which devices the account owns.",
			Link:        "/people",
			DedupeKey:   KindAccountChanged + ":" + e.Action + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})

	case "user.merge":
		s.userMerged(ctx, e, actor)

	case "device.delete", "device.reassign":
		s.notify(ctx, notify.Event{
			Kind: KindDeviceChanged, Severity: notify.Info,
			Title:       fmt.Sprintf("%s %s device %s", actor, verb(e.Action), target),
			Link:        "/activity",
			DedupeKey:   KindDeviceChanged + ":" + e.Action + ":" + e.TargetID,
			ActorUserID: e.ActorUserID,
		})
	}
}

// passkeyChanged raises a passkey added to or removed from an owner or admin
// account: a passkey is a way in without the password. Members' own changes
// stay in the audit log only.
func (s *Sources) passkeyChanged(ctx context.Context, e store.AuditEntry, actor string) {
	if e.ActorUserID == nil {
		return
	}
	u, err := s.Store.UserByID(ctx, *e.ActorUserID)
	if err != nil || !isAdmin(string(u.Role)) {
		return
	}

	what := "added a passkey"
	if e.Action == "passkey.remove" {
		what = "removed a passkey"
	}
	s.notify(ctx, notify.Event{
		Kind: KindPasskeyChanged, Severity: notify.Important,
		Title:       actor + " " + what,
		Body:        "A passkey signs in without the password. If it was not them, remove their passkeys on the People page and end their sessions.",
		Link:        "/activity",
		DedupeKey:   KindPasskeyChanged + ":" + e.Action + ":" + strconv.FormatInt(u.ID, 10),
		ActorUserID: e.ActorUserID,
	})
}

// reasonOf is the reason a failed sign-in recorded.
func reasonOf(raw json.RawMessage) string {
	var d struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &d)

	return d.Reason
}

func verb(action string) string {
	switch action[strings.LastIndex(action, ".")+1:] {
	case "create":
		return "created"
	case "expire":
		return "expired"
	case "delete":
		return "deleted"
	case "reassign":
		return "reassigned"
	}

	return "changed"
}

func roleOf(raw json.RawMessage) string {
	var u struct {
		Role string `json:"role"`
	}
	if json.Unmarshal(raw, &u) != nil || u.Role == "" {
		return "unknown"
	}

	return u.Role
}

// linkOf is the Headscale user an account snapshot is linked to.
func linkOf(raw json.RawMessage) string {
	var u struct {
		HeadscaleUserID any `json:"headscaleUserId"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return "?"
	}

	return fmt.Sprint(u.HeadscaleUserID)
}

func isAdmin(role string) bool {
	return role == string(store.RoleOwner) || role == string(store.RoleAdmin)
}

// failedLogin counts failures per address and per account over a sliding
// window. From the threshold on, every failure lands on one notification per
// address or account, merged and counted.
func (s *Sources) failedLogin(ctx context.Context, e store.AuditEntry) {
	now := s.now()

	type key struct{ id, what string }
	var keys []key
	if e.IP != "" {
		keys = append(keys, key{"ip:" + e.IP, "from " + e.IP})
	}
	if e.ActorLabel != "" {
		keys = append(keys, key{"account:" + strings.ToLower(e.ActorLabel), "for " + e.ActorLabel})
	}

	for _, k := range keys {
		s.mu.Lock()
		if len(s.failures) > 10000 {
			s.failures = map[string][]time.Time{}
		}
		recent := s.failures[k.id][:0:0]
		for _, t := range s.failures[k.id] {
			if now.Sub(t) < FailedLoginWindow {
				recent = append(recent, t)
			}
		}
		recent = append(recent, now)
		s.failures[k.id] = recent
		n := len(recent)
		s.mu.Unlock()

		if n < FailedLoginThreshold {
			continue
		}

		tried := "no valid e-mail"
		if e.ActorLabel != "" {
			tried = e.ActorLabel
		}
		s.notify(ctx, notify.Event{
			Kind: KindFailedLogins, Severity: notify.Critical,
			Title: "Repeated failed sign-ins " + k.what,
			Body: fmt.Sprintf("%d failed sign-ins in the last %d minutes; last tried: %s from %s. Headboard slows the address down; the Activity page has each attempt.",
				n, int(FailedLoginWindow/time.Minute), tried, orUnknown(e.IP)),
			Link:      "/activity",
			DedupeKey: KindFailedLogins + ":" + k.id,
			// a new notification starts at the attempts already counted;
			// later attempts merge onto it one by one
			Count: n,
		})
	}
}

func orUnknown(s string) string {
	if s == "" {
		return "an unknown address"
	}

	return s
}

// login handles a successful sign-in: an account now waiting for approval,
// or an admin signing in from an address not seen for them before. The admin
// who signed in is the actor, so their copy arrives read and is not mailed;
// the other admins get it as usual.
func (s *Sources) login(ctx context.Context, e store.AuditEntry) {
	if e.ActorUserID == nil {
		return
	}

	u, err := s.Store.UserByID(ctx, *e.ActorUserID)
	if err != nil {
		s.Log.Warn("alerts: sign-in for an unknown account", "err", err)

		return
	}
	id := strconv.FormatInt(u.ID, 10)

	if u.Admission == store.AdmissionPending {
		s.notify(ctx, notify.Event{
			Kind: KindAccountPending, Severity: notify.Important,
			Title:       u.Email + " is waiting for approval",
			Body:        "They signed in and cannot use Headboard until an admin lets them in.",
			Link:        "/people",
			DedupeKey:   KindAccountPending + ":" + id,
			ActorUserID: e.ActorUserID,
		})

		return
	}

	if u.Admission != store.AdmissionActive || !isAdmin(string(u.Role)) || e.IP == "" {
		return
	}

	stateKey := "login-sources:" + id
	var known []string
	if raw, ok, err := s.Store.NotifyState(ctx, stateKey); err != nil {
		s.Log.Warn("alerts: could not read known sign-in sources", "err", err)

		return
	} else if ok {
		_ = json.Unmarshal([]byte(raw), &known)
	}

	if slices.Contains(known, e.IP) {
		return
	}

	first := len(known) == 0
	known = append(known, e.IP)
	if len(known) > knownSourcesKept {
		known = known[len(known)-knownSourcesKept:]
	}
	raw, _ := json.Marshal(known)
	if err := s.Store.SetNotifyState(ctx, stateKey, string(raw), s.now()); err != nil {
		s.Log.Warn("alerts: could not remember a sign-in source", "err", err)
	}

	if first {
		// the first sign-in seen teaches the address; nothing to compare yet
		return
	}

	s.notify(ctx, notify.Event{
		Kind: KindNewSource, Severity: notify.Important,
		Title:       u.Email + " signed in from a new address",
		Body:        "From " + e.IP + ", not seen for this admin before. If it was not them, end their sessions and reset their password.",
		Link:        "/activity",
		DedupeKey:   KindNewSource + ":" + id + ":" + e.IP,
		ActorUserID: e.ActorUserID,
	})
}

// userMerged notifies a merge, by an admin or automatic (actor "system"),
// and says when one stopped partway.
func (s *Sources) userMerged(ctx context.Context, e store.AuditEntry, actor string) {
	var before struct {
		Remove struct{ Name string } `json:"remove"`
	}
	var after struct {
		Done    bool   `json:"done"`
		Message string `json:"message"`
		Warning string `json:"warning"`
	}
	_ = json.Unmarshal(e.Before, &before)
	_ = json.Unmarshal(e.After, &after)

	who := actor
	if actor == "system" {
		who = "Headboard"
	}

	title := fmt.Sprintf("%s merged the hand-made user %s into %s from the identity provider", who, before.Remove.Name, e.TargetLabel)
	body := "Its devices, SSH keys and linked account now belong to " + e.TargetLabel + "."
	if actor == "system" {
		body = "Both had the same name and e-mail. " + body
	}
	if !after.Done {
		title = fmt.Sprintf("Merging %s into %s stopped partway", before.Remove.Name, e.TargetLabel)
		body = after.Message
	}
	if after.Warning != "" {
		body += " " + after.Warning
	}

	s.notify(ctx, notify.Event{
		Kind: KindUserMerged, Severity: notify.Important,
		Title: title, Body: body, Link: "/people#users",
		DedupeKey:   KindUserMerged + ":" + e.TargetID + ":" + strings.ToLower(before.Remove.Name),
		ActorUserID: e.ActorUserID,
	})
}
