// Package alerts turns what Headboard already records and polls into
// notifications: security events from the audit log, and maintenance problems
// from the tailnet snapshot, the connection status and a few cheap checks.
//
// It adds no poller of its own against Headscale's tailnet state: it reads the
// watcher's current snapshot. The only extra Headscale call is the pre-auth key
// list, once an hour.
package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
	"github.com/jemang/headboard/internal/usermerge"
)

// Thresholds. Constants rather than settings: they are the defaults the
// README documents, and nobody has asked to tune them.
const (
	FailedLoginThreshold = 5
	FailedLoginWindow    = 10 * time.Minute
	HeadscaleDownAfter   = 5 * time.Minute
	HeadscaleRemail      = 6 * time.Hour
	NodeExpiryWarning    = 7 * 24 * time.Hour
	// ServerOfflineAfter and ServerOfflineMailCooldown are the defaults of
	// HEADBOARD_SERVER_OFFLINE_AFTER and HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN.
	ServerOfflineAfter        = 30 * time.Minute
	ServerOfflineMailCooldown = 6 * time.Hour
	PreAuthKeyWarning         = 3 * 24 * time.Hour
	DatabaseSizeWarning       = 512 << 20
	SlowCheckEvery            = time.Hour
	knownSourcesKept          = 20
)

// Kinds, with their rules. Every kind has an hourly cap so nothing can flood.
const (
	KindFailedLogins     = "auth.failed_logins"
	KindSudoLocked       = "auth.sudo_locked"
	KindNewSource        = "auth.new_source"
	KindAccountPending   = "account.pending"
	KindAccountChanged   = "account.changed"
	KindAPIKeyChanged    = "apikey.changed"
	KindPreAuthChanged   = "preauthkey.changed"
	KindPolicySaved      = "policy.saved"
	KindPolicyBroken     = "policy.broken"
	KindPolicyTests      = "policy.tests_failing"
	KindDeviceChanged    = "device.changed"
	KindRoutesPending    = "routes.pending"
	KindHeadscaleDown    = "headscale.down"
	KindHeadscaleBack    = "headscale.recovered"
	KindVersionMismatch  = "headscale.version"
	KindNodeExpiring     = "node.expiring"
	KindServerOffline    = "node.offline"
	KindPreAuthExpiring  = "preauthkey.expiring"
	KindDatabaseSize     = "database.size"
	KindPasskeyChanged   = "auth.passkey_changed"
	KindPasskeyClone     = "auth.passkey_clone"
	KindUserDuplicate    = "user.duplicate"
	KindUserMerged       = "user.merged"
	untilResolved        = 0
	mergeQuickRepeats    = 10 * time.Minute
	repeatAlarmRemailing = time.Hour
)

func init() {
	for kind, r := range map[string]notify.Rule{
		KindFailedLogins:    {Window: time.Hour, Remail: repeatAlarmRemailing, HourlyCap: 10},
		KindSudoLocked:      {Window: time.Hour, Remail: repeatAlarmRemailing, HourlyCap: 10},
		KindNewSource:       {Window: untilResolved, HourlyCap: 10},
		KindAccountPending:  {Window: untilResolved, HourlyCap: 10},
		KindAccountChanged:  {Window: mergeQuickRepeats, HourlyCap: 20},
		KindAPIKeyChanged:   {Window: mergeQuickRepeats, HourlyCap: 20},
		KindPreAuthChanged:  {Window: mergeQuickRepeats, HourlyCap: 20},
		KindPolicySaved:     {Window: mergeQuickRepeats, HourlyCap: 10},
		KindPolicyBroken:    {Window: untilResolved, Remail: 24 * time.Hour, HourlyCap: 5},
		KindPolicyTests:     {Window: untilResolved, Remail: 24 * time.Hour, HourlyCap: 5},
		KindDeviceChanged:   {Window: mergeQuickRepeats, HourlyCap: 20},
		KindRoutesPending:   {Window: untilResolved, HourlyCap: 20},
		KindHeadscaleDown:   {Window: untilResolved, Remail: HeadscaleRemail, HourlyCap: 5},
		KindHeadscaleBack:   {Window: mergeQuickRepeats, HourlyCap: 5},
		KindVersionMismatch: {Window: untilResolved, HourlyCap: 5},
		KindNodeExpiring:    {Window: untilResolved, HourlyCap: 20},
		KindServerOffline:   {Window: untilResolved, HourlyCap: 20, MailCooldown: ServerOfflineMailCooldown},
		KindPreAuthExpiring: {Window: untilResolved, HourlyCap: 20},
		KindDatabaseSize:    {Window: untilResolved, HourlyCap: 2},
		KindPasskeyChanged:  {Window: mergeQuickRepeats, HourlyCap: 20},
		KindPasskeyClone:    {Window: time.Hour, Remail: repeatAlarmRemailing, HourlyCap: 10},
		KindUserDuplicate:   {Window: untilResolved, HourlyCap: 10},
		KindUserMerged:      {Window: mergeQuickRepeats, HourlyCap: 20},
	} {
		notify.SetRule(kind, r)
	}
}

// SetServerOfflineMailCooldown sets how long after a server-offline e-mail
// the next offline episode of the same device stays in-app only. A laptop
// tagged as a server sleeps and wakes all day; each episode is still listed
// under Notifications, but the inbox gets one e-mail per cooldown. Zero
// e-mails every episode.
func SetServerOfflineMailCooldown(d time.Duration) {
	r := notify.RuleFor(KindServerOffline)
	r.MailCooldown = max(d, 0)
	notify.SetRule(KindServerOffline, r)
}

// Notifier raises and resolves notifications.
type Notifier interface {
	Notify(ctx context.Context, e notify.Event) (store.NotifyOutcome, error)
	Resolve(ctx context.Context, dedupeKey string) error
}

// Store is what the sources read and remember.
type Store interface {
	UserByID(ctx context.Context, id int64) (store.User, error)
	NotifyState(ctx context.Context, key string) (string, bool, error)
	SetNotifyState(ctx context.Context, key, value string, now time.Time) error
}

// Tailnet is the watcher's current view.
type Tailnet interface {
	Current() (*tailnet.Snapshot, error)
	ConnectionStatus() tailnet.ConnectionStatus
}

// VersionSource is the latest Headscale version probe. known is false until
// Headscale has answered at least once.
type VersionSource interface {
	Current() (p hs.Probe, known bool)
}

// PreAuthLister lists pre-auth keys (ID and metadata; the key is never used).
type PreAuthLister interface {
	ListPreAuthKeys(ctx context.Context, userID uint) ([]hs.PreAuthKey, error)
}

// Sources watches everything above and raises notifications.
type Sources struct {
	Notify  Notifier
	Store   Store
	Log     *slog.Logger
	Now     func() time.Time
	Tailnet Tailnet
	PreAuth PreAuthLister
	// Versions is the version probe, re-run on an interval; nil skips the
	// check.
	Versions VersionSource
	// DatabaseSize reports the database's size on disk; nil skips the check.
	DatabaseSize func() (int64, error)
	// OpenKeys lists the dedupe keys of notifications still open. It is read
	// once, on the first pass, so that a condition that went away while the
	// process was down (or under an older rule) is settled, not left open for
	// good. Nil keeps the old behaviour: only what this process raised.
	OpenKeys func(ctx context.Context) ([]string, error)
	// Important lists the devices an admin marked important; only those are
	// reported when they stay offline. Nil means none are.
	Important func(ctx context.Context) (map[uint64]bool, error)
	// ServerOfflineAfter is how long an important device must be offline
	// before it is reported; zero is the ServerOfflineAfter default.
	ServerOfflineAfter time.Duration
	// ServerOfflineSeverity is asked each pass (the server-offline severity
	// setting): notify.Important (also when nil or empty) or notify.Info,
	// which does not e-mail unless an admin asked for info.
	ServerOfflineSeverity func() string
	// AutoMerge, when set, is offered each duplicate user name that is
	// clearly one person (usermerge.Duplicate.AutoCandidate) together with
	// the snapshot revision, and reports whether it merged the pair. Nil
	// only notifies.
	AutoMerge func(ctx context.Context, d usermerge.Duplicate, revision uint64) bool
	// AutoMergeEnabled is asked each pass (the auto-merge setting); false
	// turns AutoMerge off as if it were nil. Nil means on.
	AutoMergeEnabled func() bool

	once  sync.Once
	queue chan store.AuditEntry

	mu       sync.Mutex
	failures map[string][]time.Time
	// skipLogged is the reason last logged per duplicate name, so a skipped
	// automatic merge is logged once, not on every pass.
	skipLogged map[string]string
	raised     map[string]bool
	// seeded is set once raised holds what was open before this process started.
	seeded       bool
	downSince    time.Time
	downNotified time.Time
	testedSHA    string
	lastSlow     time.Time
	// versionRaised is the server version the open mismatch notification
	// names; empty when none is open.
	versionRaised string
}

func (s *Sources) init() {
	s.once.Do(func() {
		s.queue = make(chan store.AuditEntry, 256)
		s.failures = map[string][]time.Time{}
		s.raised = map[string]bool{}
		if s.Log == nil {
			s.Log = slog.Default()
		}
	})
}

func (s *Sources) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}

	return time.Now().UTC()
}

// Observe takes an audit entry from the store's hook. It never blocks the
// writer: when the queue is full the entry is dropped and logged.
func (s *Sources) Observe(e store.AuditEntry) {
	s.init()

	select {
	case s.queue <- e:
	default:
		s.Log.Warn("alerts: audit queue full; an event was not checked for notifications", "action", e.Action)
	}
}

// Run handles audit entries as they arrive and checks the maintenance
// sources every interval, until ctx ends.
func (s *Sources) Run(ctx context.Context, interval time.Duration) {
	s.init()

	safe := func(what string, fn func()) {
		defer func() {
			if r := recover(); r != nil {
				s.Log.Error("alerts: "+what+" panicked", "panic", fmt.Sprint(r))
			}
		}()
		fn()
	}

	t := time.NewTicker(interval)
	defer t.Stop()

	safe("check", func() { s.Check(ctx) })

	for {
		select {
		case <-ctx.Done():
			return
		case e := <-s.queue:
			safe("audit "+e.Action, func() { s.HandleAudit(ctx, e) })
		case <-t.C:
			safe("check", func() { s.Check(ctx) })
		}
	}
}

func (s *Sources) notify(ctx context.Context, e notify.Event) {
	if _, err := s.Notify.Notify(ctx, e); err != nil {
		s.Log.Warn("alerts: notification not recorded", "kind", e.Kind, "err", err)
	}
}

func (s *Sources) resolve(ctx context.Context, key string) {
	if err := s.Notify.Resolve(ctx, key); err != nil {
		s.Log.Warn("alerts: notification not resolved", "key", key, "err", err)
	}
}

// raise notifies once per condition: again only after it was settled. A
// restart forgets what was raised, so a condition still true is counted once
// more on the notification that is still open.
func (s *Sources) raise(ctx context.Context, e notify.Event) {
	s.mu.Lock()
	seen := s.raised[e.DedupeKey]
	s.raised[e.DedupeKey] = true
	s.mu.Unlock()

	if !seen {
		s.notify(ctx, e)
	}
}

// seedOpen loads what was open before this process started into raised, once.
// A failed read is tried again on the next pass.
func (s *Sources) seedOpen(ctx context.Context) {
	s.mu.Lock()
	done := s.seeded || s.OpenKeys == nil
	s.mu.Unlock()
	if done {
		return
	}

	keys, err := s.OpenKeys(ctx)
	if err != nil {
		s.Log.Warn("alerts: could not read the open notifications; older ones stay open this pass", "err", err)

		return
	}

	s.mu.Lock()
	for _, k := range keys {
		s.raised[k] = true
	}
	s.seeded = true
	s.mu.Unlock()
}

// settle resolves every raised condition under prefix that is not in still.
func (s *Sources) settle(ctx context.Context, prefix string, still map[string]bool) {
	s.mu.Lock()
	var gone []string
	for key := range s.raised {
		if strings.HasPrefix(key, prefix) && !still[key] {
			gone = append(gone, key)
			delete(s.raised, key)
		}
	}
	s.mu.Unlock()

	for _, key := range gone {
		s.resolve(ctx, key)
	}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}

	return string(r[:n-1]) + "…"
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}

	return fmt.Sprintf("%d %ss", n, word)
}

// duration renders a span in the largest whole unit.
// when writes a moment the way notifications show it: Dec 16 10:00 UTC.
func when(t time.Time) string { return t.UTC().Format("Jan 2 15:04 UTC") }

func duration(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return plural(int(d/(24*time.Hour)), "day")
	case d >= 2*time.Hour:
		return plural(int(d/time.Hour), "hour")
	default:
		return plural(max(int(d/time.Minute), 1), "minute")
	}
}
