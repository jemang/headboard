package alerts

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/policy"
	"github.com/jemang/headboard/internal/tailnet"
	"github.com/jemang/headboard/internal/usermerge"
)

// Check runs one pass over the maintenance sources.
func (s *Sources) Check(ctx context.Context) {
	s.init()
	s.seedOpen(ctx)
	now := s.now()

	s.connection(ctx, now)
	s.version(ctx)

	if s.Tailnet != nil {
		if snap, err := s.Tailnet.Current(); err == nil && snap != nil {
			var mgr policyManager
			if snap.Manager != nil {
				mgr = snap.Manager
			}
			s.policy(ctx, snap.PolicyErr, snap.PolicySHA256, mgr)
			s.nodes(ctx, snap.Nodes, now)
			s.duplicates(ctx, snap.Users, snap.Revision)
		}
	}

	s.mu.Lock()
	slow := now.Sub(s.lastSlow) >= SlowCheckEvery
	if slow {
		s.lastSlow = now
	}
	s.mu.Unlock()

	if slow {
		s.preAuthKeys(ctx, now)
		s.databaseSize(ctx)
	}
}

// connection raises Headscale being unreachable once it has lasted
// HeadscaleDownAfter, repeats it every HeadscaleRemail, and notes the
// recovery. It reads the watcher's status; it does not poll Headscale.
func (s *Sources) connection(ctx context.Context, now time.Time) {
	if s.Tailnet == nil {
		return
	}
	st := s.Tailnet.ConnectionStatus()

	s.mu.Lock()
	if st.State != "connected" {
		if s.downSince.IsZero() {
			s.downSince = now
		}
		due := now.Sub(s.downSince) >= HeadscaleDownAfter &&
			(s.downNotified.IsZero() || now.Sub(s.downNotified) >= HeadscaleRemail)
		if due {
			s.downNotified = now
		}
		since := s.downSince
		s.mu.Unlock()

		if due {
			last := "since Headboard started"
			if st.LastSynced != nil {
				last = "since " + st.LastSynced.UTC().Format("2006-01-02 15:04 MST")
			}
			s.notify(ctx, downEvent(st.Reason, last, duration(now.Sub(since))))
		}

		return
	}

	was, since := s.downNotified, s.downSince
	s.downSince, s.downNotified = time.Time{}, time.Time{}
	s.mu.Unlock()

	if !was.IsZero() {
		s.resolve(ctx, KindHeadscaleDown)
		s.notify(ctx, notify.Event{
			Kind: KindHeadscaleBack, Severity: notify.Info,
			Title: "Headscale is reachable again",
			Body:  "It was unreachable for about " + duration(now.Sub(since)) + ".",
			Link:  "/devices",
		})
	}
}

// downEvent words the outage by its cause. A rejected key is not an outage
// that passes: it needs someone to replace the key, so it says so and links to
// the key list, which shows the key's lifetime. No error text is included.
func downEvent(reason, last, lasted string) notify.Event {
	e := notify.Event{Kind: KindHeadscaleDown, Severity: notify.Critical, Link: "/devices"}

	switch reason {
	case tailnet.ReasonUnauthorized:
		e.Title = "Headscale rejected Headboard's API key"
		e.Body = fmt.Sprintf("Headscale has answered 401/403 to every request %s (%s): the API key Headboard uses has expired or was revoked. "+
			"The console shows stale data and changes cannot be made until it is replaced: mint a new key, set it as HEADSCALE_API_KEY and restart Headboard. "+
			"Keys > Headscale API keys shows each key's time left.", last, lasted)
		e.Link = "/keys#apikeys"
	case tailnet.ReasonUnreachable, "":
		e.Title = "Headscale is unreachable"
		e.Body = fmt.Sprintf("Headboard has had no answer from Headscale %s (%s): it is down, or the network or proxy in between is. The console shows stale data and changes cannot be made.", last, lasted)
	default:
		e.Title = "Headscale is failing"
		e.Body = fmt.Sprintf("Headscale has answered with errors %s (%s). The console shows stale data and changes cannot be made; Headboard's log has the error.", last, lasted)
	}

	return e
}

// version raises a version mismatch and resolves it once the versions agree
// again. The probe re-runs on an interval, so an upgrade clears the
// notification without a restart.
//
// The dedupe key is the kind alone, so the resolve also closes a notification
// left open by an earlier run of Headboard.
func (s *Sources) version(ctx context.Context) {
	if s.Versions == nil {
		return
	}

	p, known := s.Versions.Current()
	if !known {
		// No answer yet says nothing either way; an open notification stays.
		return
	}

	if p.Server == "" || p.Match {
		s.mu.Lock()
		s.versionRaised = ""
		s.mu.Unlock()
		s.resolve(ctx, KindVersionMismatch)

		return
	}

	s.mu.Lock()
	prev := s.versionRaised
	s.versionRaised = p.Server
	s.mu.Unlock()

	if prev == p.Server {
		return
	}

	if prev != "" {
		// A different mismatching version: close the old one so the open
		// notification names the server that is running now.
		s.resolve(ctx, KindVersionMismatch)
	}

	s.notify(ctx, notify.Event{
		Kind: KindVersionMismatch, Severity: notify.Important,
		Title:     fmt.Sprintf("Headscale %s does not match the %s Headboard was built for", p.Server, p.CompiledAgainst),
		Body:      "Effective rules shown in Headboard may not match what the server enforces. Upgrade one side.",
		Link:      "/acl",
		DedupeKey: KindVersionMismatch,
	})
}

// policyManager is the part of the policy engine the tests check uses.
type policyManager interface {
	RunTests(hujson string) (policy.TestRun, error)
}

func (s *Sources) policy(ctx context.Context, policyErr, sha string, mgr policyManager) {
	if policyErr != "" {
		s.raise(ctx, notify.Event{
			Kind: KindPolicyBroken, Severity: notify.Critical,
			Title:     "The access policy does not compile",
			Body:      "Headboard cannot evaluate rules: " + clip(policyErr, 240) + ". Fix it on the Access control page.",
			Link:      "/acl",
			DedupeKey: KindPolicyBroken,
		})
	} else {
		s.settle(ctx, KindPolicyBroken, nil)
	}

	if mgr == nil {
		return
	}

	s.mu.Lock()
	tested := s.testedSHA == sha
	s.testedSHA = sha
	s.mu.Unlock()
	if tested {
		return
	}

	run, err := mgr.RunTests("")
	if err != nil {
		s.Log.Warn("alerts: could not run the policy tests", "err", err)

		return
	}

	failing := 0
	for _, a := range run.Assertions {
		if !a.Passed {
			failing++
		}
	}

	key := KindPolicyTests + ":" + sha
	if run.Ran && !run.AllPassed {
		s.raise(ctx, notify.Event{
			Kind: KindPolicyTests, Severity: notify.Critical,
			Title:     fmt.Sprintf("%s of the policy's tests fail", plural(failing, "assertion")),
			Body:      fmt.Sprintf("%d of %d assertions in the tests and sshTests blocks fail against the live tailnet. Headscale refuses the next policy save until they pass.", failing, len(run.Assertions)),
			Link:      "/acl",
			DedupeKey: key,
		})
		s.settle(ctx, KindPolicyTests, map[string]bool{key: true})

		return
	}

	s.settle(ctx, KindPolicyTests, nil)
}

func nodeName(n types.Node) string {
	if n.GivenName != "" {
		return n.GivenName
	}

	return n.Hostname
}

func (s *Sources) nodes(ctx context.Context, nodes []types.Node, now time.Time) {
	still := map[string]bool{}

	// Which devices to watch. If the list cannot be read, the offline check
	// is skipped whole this pass: nothing is raised, and nothing open is
	// settled as "back online" on the strength of an empty list.
	important, watching := map[uint64]bool{}, true
	if s.Important != nil {
		list, err := s.Important(ctx)
		if err != nil {
			s.Log.Warn("could not read the important devices; skipping the offline check", "err", err)
			watching = false
		} else {
			important = list
		}
	}

	for _, n := range nodes {
		id := strconv.FormatUint(uint64(n.ID), 10)
		link := "/devices?device=" + id

		if n.Expiry != nil && !n.Expiry.IsZero() && n.Expiry.After(now) && n.Expiry.Sub(now) <= NodeExpiryWarning {
			key := KindNodeExpiring + ":" + id + ":" + n.Expiry.UTC().Format(time.RFC3339)
			still[key] = true
			s.raise(ctx, notify.Event{
				Kind: KindNodeExpiring, Severity: notify.Important,
				// An absolute time: a notification is read long after it is raised,
				// and "expires in 94 minutes" would be wrong by then.
				Title: fmt.Sprintf("Device %s expires %s", nodeName(n), when(*n.Expiry)),
				Body:  "Its node key expires " + n.Expiry.UTC().Format("2006-01-02 15:04 MST") + "; it drops off the tailnet unless it signs in again or its expiry is turned off.",
				Link:  link, DedupeKey: key,
			})
		}

		if pending := pendingRoutes(n); len(pending) > 0 {
			key := KindRoutesPending + ":" + id + ":" + strings.Join(pending, ",")
			still[key] = true
			what := "for subnet routes " + strings.Join(pending, ", ")
			if slices.Contains(pending, "0.0.0.0/0") || slices.Contains(pending, "::/0") {
				what = "to be an exit node"
			}
			s.raise(ctx, notify.Event{
				Kind: KindRoutesPending, Severity: notify.Important,
				Title: "Device " + nodeName(n) + " is waiting for route approval",
				Body:  "It asks " + what + ". Nothing is routed until an admin approves it.",
				Link:  link, DedupeKey: key,
			})
		}

		online := n.IsOnline != nil && *n.IsOnline
		if watching && important[uint64(n.ID)] && !online && n.LastSeen != nil && now.Sub(*n.LastSeen) >= s.serverOfflineAfter() {
			key := KindServerOffline + ":" + id
			still[key] = true
			s.raise(ctx, notify.Event{
				Kind: KindServerOffline, Severity: s.serverOfflineSeverity(),
				Title: "Device " + nodeName(n) + " is offline",
				Body:  "Last seen " + n.LastSeen.UTC().Format("2006-01-02 15:04 MST") + ". It is marked important on its device page, so you are told when it stays offline.",
				Link:  link, DedupeKey: key,
			})
		}
	}

	prefixes := []string{KindNodeExpiring + ":", KindRoutesPending + ":"}
	if watching {
		prefixes = append(prefixes, KindServerOffline+":")
	}
	for _, prefix := range prefixes {
		s.settle(ctx, prefix, still)
	}
}

func (s *Sources) serverOfflineAfter() time.Duration {
	if s.ServerOfflineAfter > 0 {
		return s.ServerOfflineAfter
	}

	return ServerOfflineAfter
}

// serverOfflineSeverity is the configured severity. An open notification
// takes it on at the first check after a restart: the event merges into it.
func (s *Sources) serverOfflineSeverity() string {
	if s.ServerOfflineSeverity != nil && s.ServerOfflineSeverity() == notify.Info {
		return notify.Info
	}

	return notify.Important
}

// pendingRoutes are routes a device advertises that are not approved.
func pendingRoutes(n types.Node) []string {
	if n.Hostinfo == nil {
		return nil
	}

	var out []string
	for _, r := range n.Hostinfo.RoutableIPs {
		if !slices.Contains(n.ApprovedRoutes, r) {
			out = append(out, r.String())
		}
	}
	slices.Sort(out)

	return out
}

func (s *Sources) preAuthKeys(ctx context.Context, now time.Time) {
	if s.PreAuth == nil {
		return
	}

	keys, err := s.PreAuth.ListPreAuthKeys(ctx, 0)
	if err != nil {
		s.Log.Warn("alerts: could not list pre-auth keys", "err", err)

		return
	}

	still := map[string]bool{}
	for _, k := range keys {
		if k.Expiry == nil || (k.Used && !k.Reusable) {
			continue
		}
		owner := ""
		if k.User != "" {
			owner = " for " + k.User
		}

		switch left := k.Expiry.Sub(now); {
		case left > 0 && left <= PreAuthKeyWarning:
			key := KindPreAuthExpiring + ":" + k.ID
			still[key] = true
			s.raise(ctx, notify.Event{
				Kind: KindPreAuthExpiring, Severity: notify.Info,
				Title: fmt.Sprintf("Pre-auth key %s%s expires %s", k.ID, owner, when(*k.Expiry)),
				Link:  "/keys#preauth", DedupeKey: key,
			})
		case left <= 0 && left > -24*time.Hour:
			key := KindPreAuthExpiring + ":" + k.ID + ":expired"
			still[key] = true
			s.raise(ctx, notify.Event{
				Kind: KindPreAuthExpiring, Severity: notify.Info,
				Title: fmt.Sprintf("Pre-auth key %s%s has expired", k.ID, owner),
				Link:  "/keys#preauth", DedupeKey: key,
			})
		}
	}

	s.settle(ctx, KindPreAuthExpiring+":", still)
}

func (s *Sources) databaseSize(ctx context.Context) {
	if s.DatabaseSize == nil {
		return
	}

	size, err := s.DatabaseSize()
	if err != nil {
		s.Log.Warn("alerts: could not read the database size", "err", err)

		return
	}

	if size < DatabaseSizeWarning {
		s.settle(ctx, KindDatabaseSize, nil)

		return
	}

	s.raise(ctx, notify.Event{
		Kind: KindDatabaseSize, Severity: notify.Info,
		Title:     fmt.Sprintf("Headboard's database is %d MB", size>>20),
		Body:      fmt.Sprintf("Above the %d MB warning. Old notifications and sessions are purged on their own; the audit log is kept in full.", DatabaseSizeWarning>>20),
		Link:      "/activity",
		DedupeKey: KindDatabaseSize,
	})
}

// duplicates raises one notification per user name that more than one
// Headscale user has, and settles it once the name is unique again. A pair
// that is clearly one person is offered to AutoMerge first; once merged it
// is not raised.
func (s *Sources) duplicates(ctx context.Context, users []types.User, revision uint64) {
	still := map[string]bool{}

	auto := s.AutoMerge != nil && (s.AutoMergeEnabled == nil || s.AutoMergeEnabled())

	for _, d := range usermerge.Duplicates(users) {
		if auto && d.AutoCandidate() && s.AutoMerge(ctx, d, revision) {
			continue
		}

		if auto {
			s.logAutoSkip(d)
		}

		key := KindUserDuplicate + ":" + strings.ToLower(d.Name)
		still[key] = true

		body := fmt.Sprintf("%d Headscale users are named %s, so \"%s@\" in the policy is ambiguous and the policy may not compile.", len(d.Users), d.Name, d.Name)
		if keep, _, ok := d.Pair(); ok {
			body += fmt.Sprintf(" On the People page, merge the hand-made one into %s from the identity provider.", keep.Name)
			if note := d.EmailNote(); note != "" {
				body += " " + note
			}
		} else {
			body += " Rename or remove the one that is not in use."
		}

		s.raise(ctx, notify.Event{
			Kind: KindUserDuplicate, Severity: notify.Important,
			Title: "Duplicate user name: " + d.Name,
			Body:  body, Link: "/people#users", DedupeKey: key,
		})
	}

	s.settle(ctx, KindUserDuplicate+":", still)
}

// logAutoSkip logs once per name and reason why the automatic merge left a
// duplicate alone. The line names the user but no e-mail address.
func (s *Sources) logAutoSkip(d usermerge.Duplicate) {
	reason := d.AutoSkipReason()
	if reason == "" || s.Log == nil {
		return
	}

	name := strings.ToLower(d.Name)

	s.mu.Lock()
	if s.skipLogged == nil {
		s.skipLogged = map[string]string{}
	}
	seen := s.skipLogged[name] == reason
	s.skipLogged[name] = reason
	s.mu.Unlock()

	if !seen {
		s.Log.Info("automatic user merge skipped", "name", d.Name, "reason", reason)
	}
}
