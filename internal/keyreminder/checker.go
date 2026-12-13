package keyreminder

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

// Kind is the notification kind of an API key expiry reminder.
const Kind = "apikey.expiry"

func init() {
	// One notification per key, expiry and threshold, open until the next
	// threshold replaces it; the ledger already makes each one fire once.
	notify.SetRule(Kind, notify.Rule{HourlyCap: 20})
}

// Lister reads the Headscale API keys: the same data the Keys page shows.
type Lister interface {
	ListAPIKeys(ctx context.Context) ([]hs.APIKey, error)
}

// Store is the part of Headboard's store the checker uses: the ledger of
// reminders already raised, kept so a restart neither repeats nor skips one.
type Store interface {
	ReminderSent(ctx context.Context, prefix string, expiration time.Time, threshold string) (bool, error)
	MarkReminderSent(ctx context.Context, prefix string, expiration time.Time, threshold string) error
	RememberKeyExpiration(ctx context.Context, prefix string, expiration time.Time) error
	KnownKeyExpiration(ctx context.Context, prefix string) (time.Time, bool, error)
}

// Notifier raises notifications.
type Notifier interface {
	Notify(ctx context.Context, e notify.Event) (store.NotifyOutcome, error)
	Resolve(ctx context.Context, dedupeKey string) error
}

// Checker decides which reminders are due and raises them as notifications;
// the notification system sends the e-mail.
type Checker struct {
	Keys   Lister
	Store  Store
	Notify Notifier
	Log    *slog.Logger
	Now    func() time.Time

	// OwnPrefix is the prefix of the key Headboard itself uses. Never the key.
	OwnPrefix string
	// AllKeys also watches every other API key; off by default. Asked each
	// pass (the key reminder setting); nil means off.
	AllKeys func() bool

	reschedOnce sync.Once
	resched     chan struct{}
}

type watched struct {
	prefix     string
	expiration time.Time
	own        bool
}

// Check runs one pass. A failure is logged and left for the next pass: nothing
// is marked raised unless the notification was recorded.
func (c *Checker) Check(ctx context.Context) {
	now := c.now()

	keys, err := c.watched(ctx)
	if err != nil {
		c.Log.Warn("key reminder: could not read API keys; will retry", "err", err)
		return
	}

	for _, k := range keys {
		threshold := Due(k.expiration, now, func(t string) bool {
			sent, err := c.Store.ReminderSent(ctx, k.prefix, k.expiration, t)
			// an unreadable ledger counts as sent: a missed mail is retried next
			// pass, a duplicate cannot be taken back
			return err != nil || sent
		})
		if threshold == "" {
			continue
		}

		if err := c.raise(ctx, k, threshold, now); err != nil {
			c.Log.Warn("key reminder: notification not recorded; will retry", "prefix", k.prefix, "threshold", threshold, "err", err)
			continue
		}
	}
}

// Reschedule restarts the wait from now with the current interval, so a
// shorter interval does not first wait out the old one.
func (c *Checker) Reschedule() {
	select {
	case c.reschedule() <- struct{}{}:
	default:
	}
}

func (c *Checker) reschedule() chan struct{} {
	c.reschedOnce.Do(func() { c.resched = make(chan struct{}, 1) })

	return c.resched
}

// Run checks at once and then every interval until ctx ends. interval is asked
// after each pass, so a changed setting takes effect from the next wait. A
// panic in one pass is logged and does not stop the loop or the process.
func (c *Checker) Run(ctx context.Context, interval func() time.Duration) {
	pass := func() {
		defer func() {
			if r := recover(); r != nil {
				c.Log.Error("key reminder: check panicked", "panic", fmt.Sprint(r))
			}
		}()
		c.Check(ctx)
	}

	pass()

	t := time.NewTimer(interval())
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pass()
			t.Reset(interval())
		case <-c.reschedule():
			t.Stop()
			t.Reset(interval())
		}
	}
}

// watched lists the keys to look at, with their expirations. Headboard's own
// key falls back to its last known expiration when Headscale cannot be read,
// which is exactly what happens once that key has expired.
func (c *Checker) watched(ctx context.Context) ([]watched, error) {
	keys, listErr := c.Keys.ListAPIKeys(ctx)

	var out []watched
	ownSeen := false

	if listErr == nil {
		for _, k := range keys {
			own := c.OwnPrefix != "" && hs.APIKeyPrefix(k.Prefix) == c.OwnPrefix
			if k.Expiration == nil || (!own && (c.AllKeys == nil || !c.AllKeys())) {
				continue
			}

			exp := k.Expiration.UTC()
			if own {
				ownSeen = true
				if err := c.Store.RememberKeyExpiration(ctx, c.OwnPrefix, exp); err != nil {
					c.Log.Warn("key reminder: could not remember expiration", "err", err)
				}
			}
			out = append(out, watched{prefix: hs.APIKeyPrefix(k.Prefix), expiration: exp, own: own})
		}
	}

	if !ownSeen && c.OwnPrefix != "" {
		exp, ok, err := c.Store.KnownKeyExpiration(ctx, c.OwnPrefix)
		if err != nil {
			return out, err
		}
		if ok {
			out = append(out, watched{prefix: c.OwnPrefix, expiration: exp, own: true})
		}
	}

	if listErr != nil && len(out) == 0 {
		return nil, listErr
	}

	return out, nil
}

// DedupeKey identifies one reminder: a key, its expiry and a threshold.
func DedupeKey(prefix string, expiration time.Time, threshold string) string {
	return Kind + ":" + prefix + ":" + expiration.UTC().Format(time.RFC3339) + ":" + threshold
}

// Severity of a reminder: two weeks and one week ahead are important, the
// last three days and expiry are critical.
func Severity(threshold string) string {
	switch threshold {
	case Threshold14d, Threshold7d:
		return notify.Important
	}

	return notify.Critical
}

func (c *Checker) raise(ctx context.Context, k watched, threshold string, now time.Time) error {
	title, body := c.compose(k, threshold, now)

	if _, err := c.Notify.Notify(ctx, notify.Event{
		Kind: Kind, Severity: Severity(threshold), Title: title, Body: body,
		Link: "/keys#apikeys", DedupeKey: DedupeKey(k.prefix, k.expiration, threshold),
	}); err != nil {
		return err
	}

	// the earlier reminders for this key and expiry are superseded
	for _, t := range Thresholds {
		if t == threshold {
			break
		}
		if err := c.Notify.Resolve(ctx, DedupeKey(k.prefix, k.expiration, t)); err != nil {
			c.Log.Warn("key reminder: could not close an earlier reminder", "prefix", k.prefix, "err", err)
		}
	}

	if err := c.Store.MarkReminderSent(ctx, k.prefix, k.expiration, threshold); err != nil {
		// the notification is recorded; a failed ledger write may raise it
		// once more, which merges into the same open notification
		c.Log.Error("key reminder: raised but not recorded", "prefix", k.prefix, "threshold", threshold, "err", err)
	}

	c.Log.Info("key reminder raised", "prefix", k.prefix, "threshold", threshold)

	return nil
}

// compose writes the notification. It carries the key's prefix, never the key.
func (c *Checker) compose(k watched, threshold string, now time.Time) (string, string) {
	which := "API key " + k.prefix
	if k.own {
		which = "Headboard's own API key (" + k.prefix + ")"
	}

	days := DaysLeft(k.expiration, now)
	var when string
	switch {
	case threshold == ThresholdExpired && -days >= 1:
		when = "expired " + dayCount(-days) + " ago"
	case threshold == ThresholdExpired:
		when = "has expired"
	case days >= 1:
		when = "expires in " + dayCount(days)
	default:
		when = "expires in less than a day"
	}

	lines := []string{
		"Expires " + k.expiration.UTC().Format("2006-01-02 15:04 MST") + ". Key prefix " + k.prefix + "; the key itself is never shown.",
	}
	if k.own {
		lines = append(lines,
			"Headboard uses this key to reach Headscale; when it expires Headboard stops syncing and shows \"Headscale reconnecting\".",
			"To replace it: mint a new API key, set it as HEADSCALE_API_KEY in Headboard's environment and restart Headboard, then revoke the old key.",
		)
	}

	return which + " " + when, strings.Join(lines, "\n")
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}

	return time.Now()
}

// dayCount is "1 day" or "N days".
func dayCount(n int) string {
	if n == 1 {
		return "1 day"
	}

	return strconv.Itoa(n) + " days"
}
