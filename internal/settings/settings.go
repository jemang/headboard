// Package settings holds the options an owner can change from the Settings
// page without a restart.
//
// Each setting resolves in one order: an environment variable, when set, wins
// and locks the setting (the page shows it read-only, so a deployment's
// configuration is never silently overridden); otherwise the value an owner
// saved; otherwise the default. Bootstrap and security settings (the Headscale
// URL and key, public URL, identity provider, trusted proxies, SMTP) are not
// here on purpose: a wrong value there can lock everyone out of the page that
// would fix it.
package settings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jemang/headboard/internal/store"
)

// Key names one setting. It is also the settings table key.
type Key string

const (
	AutoMergeUsers        Key = "auto_merge_users"
	ServerOfflineSeverity Key = "server_offline_severity"
	KeyReminderInterval   Key = "key_reminder_interval"
	KeyReminderAllKeys    Key = "key_reminder_all_keys"
	SessionLifetime       Key = "session_lifetime"
	Passkeys              Key = "passkeys"
	HeadscaleDebugURL     Key = "headscale_debug_url"
)

// Kind is how a value is written and validated.
type Kind string

const (
	KindBool     Kind = "bool"
	KindChoice   Kind = "choice"
	KindDuration Kind = "duration"
	KindURL      Kind = "url"
)

// Def describes one setting.
type Def struct {
	Key     Key
	Env     string
	Kind    Kind
	Default string
	// Choices are the allowed values of a KindChoice setting.
	Choices []string
	// Min and Max bound a KindDuration setting.
	Min, Max time.Duration
}

// Defs lists every setting, in the order the page shows them.
var Defs = []Def{
	{Key: SessionLifetime, Env: "HEADBOARD_SESSION_LIFETIME", Kind: KindDuration, Default: "12h", Min: 15 * time.Minute, Max: 30 * 24 * time.Hour},
	{Key: Passkeys, Env: "HEADBOARD_PASSKEYS", Kind: KindBool, Default: "on"},
	{Key: AutoMergeUsers, Env: "HEADBOARD_AUTO_MERGE_USERS", Kind: KindBool, Default: "on"},
	{Key: ServerOfflineSeverity, Env: "HEADBOARD_SERVER_OFFLINE_SEVERITY", Kind: KindChoice, Default: "important", Choices: []string{"important", "info"}},
	{Key: KeyReminderInterval, Env: "HEADBOARD_KEY_REMINDER_INTERVAL", Kind: KindDuration, Default: "1h", Min: time.Minute, Max: 24 * time.Hour},
	{Key: KeyReminderAllKeys, Env: "HEADBOARD_KEY_REMINDER_ALL_KEYS", Kind: KindBool, Default: "off"},
	{Key: HeadscaleDebugURL, Env: "HEADSCALE_DEBUG_URL", Kind: KindURL, Default: ""},
}

// ErrUnknown is returned for a key that is not a setting.
var ErrUnknown = errors.New("no such setting")

// ErrLocked is returned when an environment variable sets the value.
var ErrLocked = errors.New("set by an environment variable")

// StoreError is a failure to write the settings table, as opposed to a value
// that was refused.
type StoreError struct{ Err error }

func (e *StoreError) Error() string { return e.Err.Error() }
func (e *StoreError) Unwrap() error { return e.Err }

// Lookup returns the definition of key.
func Lookup(key Key) (Def, bool) {
	for _, d := range Defs {
		if d.Key == key {
			return d, true
		}
	}

	return Def{}, false
}

// Normalize validates raw for this setting and returns its canonical form:
// on/off for a switch, a short duration such as 12h or 1h30m, a URL without a
// trailing slash. The error says what is wanted, in words for the page.
func (d Def) Normalize(raw string) (string, error) {
	v := strings.TrimSpace(raw)

	switch d.Kind {
	case KindBool:
		switch strings.ToLower(v) {
		case "on", "true", "1", "yes":
			return "on", nil
		case "off", "false", "0", "no":
			return "off", nil
		}

		return "", fmt.Errorf("want on or off, got %q", raw)
	case KindChoice:
		for _, c := range d.Choices {
			if strings.EqualFold(v, c) {
				return c, nil
			}
		}

		return "", fmt.Errorf("want %s, got %q", strings.Join(d.Choices, " or "), raw)
	case KindDuration:
		dur, err := time.ParseDuration(v)
		if err != nil {
			return "", fmt.Errorf("%q is not a duration such as 30m, 12h or 1h30m", raw)
		}
		if dur < d.Min || dur > d.Max {
			return "", fmt.Errorf("want between %s and %s, got %s", FormatDuration(d.Min), FormatDuration(d.Max), FormatDuration(dur))
		}

		return FormatDuration(dur), nil
	case KindURL:
		if v == "" {
			return "", nil
		}
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", fmt.Errorf("want an http or https address such as http://headscale:9090, got %q", raw)
		}

		return strings.TrimRight(v, "/"), nil
	}

	return "", fmt.Errorf("setting %s has no kind", d.Key)
}

// FormatDuration writes a duration the short way people type it: 12h, 90m is
// 1h30m, 720h stays 720h.
func FormatDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}

	return s
}

// Source is where a resolved value came from.
type Source string

const (
	FromEnv     Source = "environment"
	FromSaved   Source = "saved"
	FromDefault Source = "default"
)

// View is one setting as the page shows it.
type View struct {
	Def
	Value  string
	Source Source
	// Problem explains an environment or saved value that is ignored.
	Problem   string
	UpdatedAt *time.Time
}

// Store is the settings table.
type Store interface {
	Settings(ctx context.Context) (map[string]store.SavedSetting, error)
	PutSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error
}

type envValue struct {
	value   string
	problem string
}

// Service resolves settings and saves changes. It is safe for concurrent use.
type Service struct {
	store Store

	// env is fixed at startup: the environment does not change under a
	// running process.
	env map[Key]envValue

	mu        sync.RWMutex
	saved     map[string]store.SavedSetting
	listeners []func(Key)
}

// New reads the environment through lookupEnv (os.LookupEnv in production) and
// the saved values from st.
func New(ctx context.Context, st Store, lookupEnv func(string) (string, bool)) (*Service, error) {
	s := &Service{store: st, env: map[Key]envValue{}}

	for _, d := range Defs {
		// An empty variable counts as unset: compose files pass
		// ${VAR:-} for every optional setting.
		raw, ok := lookupEnv(d.Env)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}

		v, err := d.Normalize(raw)
		if err != nil {
			s.env[d.Key] = envValue{problem: fmt.Sprintf("%s is ignored: %s", d.Env, err)}
			continue
		}
		s.env[d.Key] = envValue{value: v}
	}

	saved, err := st.Settings(ctx)
	if err != nil {
		return nil, err
	}
	s.saved = saved

	return s, nil
}

// OnChange registers fn to run after a setting is saved or reset.
func (s *Service) OnChange(fn func(Key)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.listeners = append(s.listeners, fn)
}

// View resolves one setting.
func (s *Service) View(key Key) View {
	d, _ := Lookup(key)

	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.viewLocked(d)
}

func (s *Service) viewLocked(d Def) View {
	v := View{Def: d, Value: d.Default, Source: FromDefault}

	env, hasEnv := s.env[d.Key]
	if hasEnv && env.problem == "" {
		v.Value, v.Source = env.value, FromEnv

		return v
	}
	if hasEnv {
		v.Problem = env.problem
	}

	if saved, ok := s.saved[string(d.Key)]; ok {
		// A saved value that no longer passes (a rule tightened) is ignored
		// rather than applied.
		if norm, err := d.Normalize(saved.Value); err == nil {
			at := saved.UpdatedAt
			v.Value, v.Source, v.UpdatedAt = norm, FromSaved, &at
		} else if v.Problem == "" {
			v.Problem = fmt.Sprintf("the saved value is ignored: %s", err)
		}
	}

	return v
}

// List resolves every setting, in page order.
func (s *Service) List() []View {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]View, 0, len(Defs))
	for _, d := range Defs {
		out = append(out, s.viewLocked(d))
	}

	return out
}

// Set validates and saves a value. It refuses a setting the environment locks.
func (s *Service) Set(ctx context.Context, key Key, raw string) (View, error) {
	d, ok := Lookup(key)
	if !ok {
		return View{}, ErrUnknown
	}
	if s.locked(key) {
		return View{}, ErrLocked
	}

	v, err := d.Normalize(raw)
	if err != nil {
		return View{}, err
	}

	if err := s.store.PutSetting(ctx, string(key), v); err != nil {
		return View{}, &StoreError{Err: err}
	}

	s.mu.Lock()
	s.saved[string(key)] = store.SavedSetting{Value: v, UpdatedAt: time.Now().UTC()}
	s.mu.Unlock()

	s.changed(key)

	return s.View(key), nil
}

// Reset removes the saved value, so the default applies again.
func (s *Service) Reset(ctx context.Context, key Key) (View, error) {
	if _, ok := Lookup(key); !ok {
		return View{}, ErrUnknown
	}
	if s.locked(key) {
		return View{}, ErrLocked
	}

	if err := s.store.DeleteSetting(ctx, string(key)); err != nil {
		return View{}, &StoreError{Err: err}
	}

	s.mu.Lock()
	delete(s.saved, string(key))
	s.mu.Unlock()

	s.changed(key)

	return s.View(key), nil
}

func (s *Service) locked(key Key) bool {
	env, ok := s.env[key]

	return ok && env.problem == ""
}

func (s *Service) changed(key Key) {
	s.mu.RLock()
	fns := append([]func(Key){}, s.listeners...)
	s.mu.RUnlock()

	for _, fn := range fns {
		fn(key)
	}
}

// Bool is a switch setting's value.
func (s *Service) Bool(key Key) bool { return s.View(key).Value == "on" }

// Duration is a duration setting's value. The value was validated on the way
// in, so a parse failure falls back to the default.
func (s *Service) Duration(key Key) time.Duration {
	if d, err := time.ParseDuration(s.View(key).Value); err == nil {
		return d
	}

	d, _ := Lookup(key)
	dur, _ := time.ParseDuration(d.Default)

	return dur
}

// String is a choice or URL setting's value.
func (s *Service) String(key Key) string { return s.View(key).Value }

// Host is the host name of a URL, lower case, without the port; empty when it
// does not parse.
func Host(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}

	return strings.ToLower(u.Hostname())
}

// SameHost reports whether raw points at host (ports may differ: Headscale's
// debug server listens beside its API on another port).
func SameHost(raw, host string) bool {
	h := Host(raw)

	return h != "" && h == strings.ToLower(host)
}
