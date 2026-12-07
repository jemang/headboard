// Package notify is Headboard's admin notification system: one entry point,
// Notify, that every source calls; a store of notifications with each admin's
// own read state; and e-mail for each notification, sent in the background
// according to each admin's preferences.
//
// A notification never carries a key, secret or policy text: titles and bodies
// are short sentences written by Headboard, naming things by label or prefix.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jemang/headboard/internal/store"
)

// Severities, from most to least urgent.
const (
	Critical  = store.SeverityCritical
	Important = store.SeverityImportant
	Info      = store.SeverityInfo
)

// Retention: read info notifications go after InfoRetention, everything after
// Retention.
const (
	InfoRetention = 90 * 24 * time.Hour
	Retention     = 365 * 24 * time.Hour
)

// Backoff is the wait before each retry of a failed e-mail; after the last
// one the e-mail is given up.
var Backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

// MailFailingAfter consecutive failed sends raise the in-app "e-mail is
// failing" notification.
const MailFailingAfter = 3

// KindMailFailing is the notification about notification e-mail itself. It is
// in-app only, so a broken relay cannot cause mail about mail.
const KindMailFailing = "mail.failing"

// Event is one thing worth telling the admins about.
type Event struct {
	// Kind names the rule (see Rules): "apikey.expiry", "auth.locked"...
	Kind     string
	Severity string
	// Title is one short line; Body at most a few sentences. Neither may
	// carry a key, secret or policy text.
	Title, Body string
	// Link is a path inside Headboard ("/keys#apikeys"); empty for none.
	Link string
	// DedupeKey merges repeats: while a notification with this key is open,
	// another event with it is counted on that one. Empty means Kind.
	DedupeKey string
	// ActorUserID is the admin who caused it, if one did.
	ActorUserID *int64
	// Count is how many events a new notification starts with; zero means
	// one. See store.NotificationInput.Count.
	Count int
}

// Rule is how one kind repeats.
type Rule struct {
	// Window merges a repeat only within this long of the last one; zero
	// merges for as long as the notification is unresolved.
	Window time.Duration
	// Remail sends the e-mail again for a repeat this long after the last
	// e-mail; zero never re-sends.
	Remail time.Duration
	// HourlyCap bounds new notifications of the kind per hour.
	HourlyCap int
	// InAppOnly never e-mails.
	InAppOnly bool
	// MailCooldown e-mails a new notification only when none with the same
	// dedupe key was e-mailed within this long; zero always e-mails.
	MailCooldown time.Duration
}

// DefaultRule applies to a kind with no rule of its own.
var DefaultRule = Rule{Window: 24 * time.Hour, HourlyCap: 20}

var (
	rulesMu sync.RWMutex
	rules   = map[string]Rule{
		KindMailFailing: {InAppOnly: true, HourlyCap: 5},
	}
)

// SetRule registers the rule for a kind. Sources call it from init.
func SetRule(kind string, r Rule) {
	rulesMu.Lock()
	defer rulesMu.Unlock()

	rules[kind] = r
}

// RuleFor returns the rule for a kind.
func RuleFor(kind string) Rule {
	rulesMu.RLock()
	defer rulesMu.RUnlock()

	if r, ok := rules[kind]; ok {
		return r
	}

	return DefaultRule
}

// Store is the part of Headboard's store the service uses.
type Store interface {
	RecordNotification(ctx context.Context, in store.NotificationInput, now time.Time) (store.NotifyOutcome, error)
	ResolveNotifications(ctx context.Context, dedupeKey string, now time.Time) (int64, error)
	DueEmails(ctx context.Context, now time.Time, limit int) ([]store.PendingEmail, error)
	MarkEmailSent(ctx context.Context, notificationID, userID int64, now time.Time) error
	MarkEmailSkipped(ctx context.Context, notificationID, userID int64, reason string) error
	MarkEmailFailed(ctx context.Context, notificationID, userID int64, errText string, next *time.Time) error
	PurgeNotifications(ctx context.Context, now time.Time, infoAge, keepAge time.Duration) (int64, error)
	ListUsers(ctx context.Context) ([]store.User, error)
}

// Service records notifications and sends their e-mail.
type Service struct {
	Store Store
	// Mailer sends the e-mail; nil means in-app only.
	Mailer Mailer
	Log    *slog.Logger
	Now    func() time.Time
	// PublicURL is Headboard's address, for links in the e-mail.
	PublicURL string

	once    sync.Once
	kick    chan struct{}
	subsMu  sync.Mutex
	subs    map[int]chan struct{}
	nextSub int

	mailMu   sync.Mutex
	failures int
}

func (s *Service) init() {
	s.once.Do(func() {
		s.kick = make(chan struct{}, 1)
		s.subs = map[int]chan struct{}{}
		if s.Log == nil {
			s.Log = slog.Default()
		}
	})
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}

	return time.Now().UTC()
}

// MailEnabled reports whether notification e-mail is configured.
func (s *Service) MailEnabled() bool { return s != nil && s.Mailer != nil }

// Notify records an event: a new notification for every active owner and
// admin, or one more occurrence of an open one. E-mail goes out in the
// background; Notify never waits for it.
func (s *Service) Notify(ctx context.Context, e Event) (store.NotifyOutcome, error) {
	if s == nil {
		return store.NotifyOutcome{}, nil
	}
	s.init()

	switch e.Severity {
	case Critical, Important, Info:
	default:
		return store.NotifyOutcome{}, fmt.Errorf("notification %s: unknown severity %q", e.Kind, e.Severity)
	}
	if e.Kind == "" || strings.TrimSpace(e.Title) == "" {
		return store.NotifyOutcome{}, errors.New("notification needs a kind and a title")
	}
	if e.Link != "" && !strings.HasPrefix(e.Link, "/") {
		return store.NotifyOutcome{}, fmt.Errorf("notification %s: link %q is not a path inside Headboard", e.Kind, e.Link)
	}
	if e.DedupeKey == "" {
		e.DedupeKey = e.Kind
	}

	rule := RuleFor(e.Kind)
	out, err := s.Store.RecordNotification(ctx, store.NotificationInput{
		Kind: e.Kind, Severity: e.Severity,
		Title: clip(oneLine(e.Title), 160), Body: clip(clean(e.Body), 600),
		Link: e.Link, DedupeKey: e.DedupeKey, ActorUserID: e.ActorUserID, Count: e.Count,
		Email:  !rule.InAppOnly && s.Mailer != nil,
		Window: rule.Window, Remail: rule.Remail, HourlyCap: rule.HourlyCap,
		MailCooldown: rule.MailCooldown,
	}, s.now())
	if err != nil {
		return out, err
	}

	s.broadcast()
	if out.Mailed {
		s.wake()
	}

	return out, nil
}

// Resolve closes the open notification with this key, so the next event
// opens a new one. Resolving nothing is not an error.
func (s *Service) Resolve(ctx context.Context, dedupeKey string) error {
	if s == nil {
		return nil
	}
	s.init()

	n, err := s.Store.ResolveNotifications(ctx, dedupeKey, s.now())
	if n > 0 {
		s.broadcast()
	}

	return err
}

// Subscribe returns a channel that receives a signal whenever notifications
// change, and a function to stop listening. Signals are dropped rather than
// queued: one pending signal is enough to refetch.
func (s *Service) Subscribe() (<-chan struct{}, func()) {
	s.init()

	ch := make(chan struct{}, 1)

	s.subsMu.Lock()
	id := s.nextSub
	s.nextSub++
	s.subs[id] = ch
	s.subsMu.Unlock()

	return ch, func() {
		s.subsMu.Lock()
		defer s.subsMu.Unlock()

		if c, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(c)
		}
	}
}

// Changed tells subscribers that notifications changed outside Notify, such
// as an admin marking theirs read.
func (s *Service) Changed() {
	if s == nil {
		return
	}
	s.init()
	s.broadcast()
}

func (s *Service) broadcast() {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()

	for _, ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run delivers e-mail as it is queued and at least every interval, and
// purges old notifications once a day, until ctx ends. A panic in one pass is
// logged and does not stop the loop.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	s.init()

	var lastPurge time.Time

	pass := func() {
		defer func() {
			if r := recover(); r != nil {
				s.Log.Error("notifications: pass panicked", "panic", fmt.Sprint(r))
			}
		}()

		s.Deliver(ctx)

		if now := s.now(); now.Sub(lastPurge) >= 24*time.Hour {
			lastPurge = now
			if n, err := s.Store.PurgeNotifications(ctx, now, InfoRetention, Retention); err != nil {
				s.Log.Warn("notifications: purge failed", "err", err)
			} else if n > 0 {
				s.Log.Info("notifications: purged old notifications", "count", n)
			}
		}
	}

	pass()

	t := time.NewTicker(interval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
		pass()
	}
}

// Deliver sends every due e-mail once and reports how many went out. Each
// recipient's preferences and address are read now, not when the
// notification was created, so a change applies at once.
func (s *Service) Deliver(ctx context.Context) int {
	s.init()

	s.mailMu.Lock()
	defer s.mailMu.Unlock()

	due, err := s.Store.DueEmails(ctx, s.now(), 100)
	if err != nil {
		s.Log.Warn("notifications: could not read the e-mail queue", "err", err)

		return 0
	}

	sent := 0
	for _, p := range due {
		if reason := skipReason(p.User, p.Severity, p.KindEmail, s.Mailer != nil); reason != "" {
			if err := s.Store.MarkEmailSkipped(ctx, p.NotificationID, p.User.ID, reason); err != nil {
				s.Log.Warn("notifications: could not record a skipped e-mail", "err", err)
			}
			continue
		}

		subject, body := s.compose(p)
		err := s.Mailer.Send(ctx, []string{Address(p.User)}, subject, body)
		now := s.now()

		if err != nil {
			s.failed(ctx, p, err, now)
			continue
		}

		sent++
		if err := s.Store.MarkEmailSent(ctx, p.NotificationID, p.User.ID, now); err != nil {
			s.Log.Error("notifications: e-mail sent but not recorded", "notification", p.NotificationID, "err", err)
		}
		if s.failures > 0 {
			s.failures = 0
			if err := s.Resolve(ctx, KindMailFailing); err != nil {
				s.Log.Warn("notifications: could not resolve the e-mail failure", "err", err)
			}
		}
	}

	if len(due) > 0 {
		s.broadcast()
	}

	return sent
}

// failed records a failed send for a retry, or gives up after the last.
// Caller holds mailMu.
func (s *Service) failed(ctx context.Context, p store.PendingEmail, sendErr error, now time.Time) {
	errText := clip(oneLine(sendErr.Error()), 300)

	var next *time.Time
	if p.Attempts < len(Backoff) {
		t := now.Add(Backoff[p.Attempts])
		next = &t
	}

	s.Log.Warn("notifications: e-mail not sent", "notification", p.NotificationID, "attempt", p.Attempts+1,
		"retry", next != nil, "err", errText)

	if err := s.Store.MarkEmailFailed(ctx, p.NotificationID, p.User.ID, errText, next); err != nil {
		s.Log.Warn("notifications: could not record a failed e-mail", "err", err)
	}

	s.failures++
	if s.failures == MailFailingAfter {
		// In-app only (see KindMailFailing): no e-mail about e-mail.
		if _, err := s.Notify(ctx, Event{
			Kind: KindMailFailing, Severity: Important,
			Title: "Notification e-mails are failing",
			Body: fmt.Sprintf("The last %d attempts to send a notification e-mail failed: %s. Headboard retries with backoff; check the SMTP settings.",
				MailFailingAfter, errText),
			Link: "/notifications",
		}); err != nil {
			s.Log.Warn("notifications: could not record the e-mail failure", "err", err)
		}
	}
}

// skipReason says why a recipient gets no e-mail for this notification, or
// "" when they do.
func skipReason(u store.User, severity string, kindEmail *bool, mailer bool) string {
	switch {
	case !mailer:
		return "e-mail is not configured"
	case u.Admission != store.AdmissionActive || (u.Role != store.RoleOwner && u.Role != store.RoleAdmin):
		return "no longer an active admin"
	case !WantsKind(u, severity, kindEmail):
		return "turned off in this admin's preferences"
	case !Deliverable(Address(u)):
		return "no address that can receive mail"
	}

	return ""
}

// Wants reports whether an account asked for e-mail at this severity.
func Wants(u store.User, severity string) bool {
	switch severity {
	case Critical:
		return u.EmailCritical
	case Important:
		return u.EmailImportant
	case Info:
		return u.EmailInfo
	}

	return false
}

// WantsKind is the e-mail decision for one notification: the account's own
// choice for the kind when it made one, else its severity switch.
func WantsKind(u store.User, severity string, kindEmail *bool) bool {
	if kindEmail != nil {
		return *kindEmail
	}

	return Wants(u, severity)
}

// Address is where an account's notification e-mail goes: its notification
// address if set, else its sign-in address.
func Address(u store.User) string {
	if a := strings.TrimSpace(u.NotifyEmail); a != "" {
		return a
	}

	return strings.TrimSpace(u.Email)
}

// SeverityLabel is the word for a severity in mail and logs.
func SeverityLabel(severity string) string {
	switch severity {
	case Critical:
		return "Critical"
	case Important:
		return "Important"
	}

	return "Info"
}

func (s *Service) compose(p store.PendingEmail) (string, string) {
	subject := "[Headboard] " + SeverityLabel(p.Severity) + ": " + p.Title

	when := p.LastSeen.UTC().Format("2006-01-02 15:04 MST")
	if p.Occurrences > 1 {
		when += fmt.Sprintf(" (%d times since %s)", p.Occurrences, p.FirstSeen.UTC().Format("2006-01-02 15:04 MST"))
	}

	lines := []string{
		p.Title,
		"",
		"Severity: " + SeverityLabel(p.Severity),
		"When:     " + when,
	}
	if p.Body != "" {
		lines = append(lines, "", p.Body)
	}
	lines = append(lines,
		"",
		"Notifications: "+s.PublicURL+"/notifications",
		"",
		"This is an automatic message from Headboard. It never contains a key or secret.",
		"Choose which notifications you get by e-mail on your Account page: "+s.PublicURL+"/account",
	)

	return subject, strings.Join(lines, "\n")
}

// Recipients is how many admins get notification e-mail now: active owners
// and admins with a deliverable address and critical or important e-mail on.
func (s *Service) Recipients(ctx context.Context) (int, error) {
	to, err := s.mailRecipients(ctx)

	return len(to), err
}

// ErrNoRecipients means no admin gets notification e-mail.
var ErrNoRecipients = errors.New("no recipients: every admin has turned notification e-mail off or has no deliverable address")

func (s *Service) mailRecipients(ctx context.Context) ([]string, error) {
	users, err := s.Store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing admins: %w", err)
	}

	seen := map[string]bool{}
	var out []string
	for _, u := range users {
		if skipReason(u, Critical, nil, true) != "" && skipReason(u, Important, nil, true) != "" {
			continue
		}
		a := Address(u)
		if seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		out = append(out, a)
	}

	return out, nil
}

// SendTest mails a test message to every admin who gets notification e-mail,
// one message each. It creates no notification and carries no data.
func (s *Service) SendTest(ctx context.Context) (int, error) {
	if s.Mailer == nil {
		return 0, errors.New("e-mail is not configured")
	}

	to, err := s.mailRecipients(ctx)
	if err != nil {
		return 0, err
	}
	if len(to) == 0 {
		return 0, ErrNoRecipients
	}

	body := strings.Join([]string{
		"This is a test message from Headboard. It is not a notification.",
		"",
		"Notification e-mail is configured and this address receives it, for the",
		"severities you chose on your Account page.",
		"",
		"Notifications: " + s.PublicURL + "/notifications",
	}, "\n")

	for _, a := range to {
		if err := s.Mailer.Send(ctx, []string{a}, "[Headboard] Test: notification e-mail", body); err != nil {
			return 0, err
		}
	}

	return len(to), nil
}

// Deliverable reports whether s is a bare e-mail address that can receive
// mail: one address, no display name, a dotted domain outside the names that
// never route (.local is mDNS; admin@headboard.local is the default local
// owner's sign-in name).
func Deliverable(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>,;") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return false
	}
	at := strings.LastIndex(s, "@")
	domain := strings.ToLower(strings.TrimSuffix(s[at+1:], "."))
	if at < 1 || !strings.Contains(domain, ".") {
		return false
	}
	for _, bad := range []string{".local", ".localhost", ".invalid", ".internal"} {
		if strings.HasSuffix(domain, bad) {
			return false
		}
	}

	return true
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// clean keeps line breaks in a body but drops other control characters.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")

	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || !unicode.IsControl(r) {
			return r
		}

		return ' '
	}, s))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}

	return string(r[:n-1]) + "…"
}
