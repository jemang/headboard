package settings

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

type memStore struct{ m map[string]store.SavedSetting }

func (m *memStore) Settings(context.Context) (map[string]store.SavedSetting, error) {
	out := map[string]store.SavedSetting{}
	for k, v := range m.m {
		out[k] = v
	}
	return out, nil
}

func (m *memStore) PutSetting(_ context.Context, k, v string) error {
	m.m[k] = store.SavedSetting{Value: v, UpdatedAt: time.Now()}
	return nil
}

func (m *memStore) DeleteSetting(_ context.Context, k string) error {
	delete(m.m, k)
	return nil
}

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func TestDefaultsSavedAndEnvResolveInOrder(t *testing.T) {
	st := &memStore{m: map[string]store.SavedSetting{"session_lifetime": {Value: "8h"}}}
	s, err := New(t.Context(), st, env(map[string]string{"HEADBOARD_AUTO_MERGE_USERS": "false"}))
	if err != nil {
		t.Fatal(err)
	}

	if v := s.View(KeyReminderInterval); v.Value != "1h" || v.Source != FromDefault {
		t.Errorf("default: %+v", v)
	}
	if v := s.View(SessionLifetime); v.Value != "8h" || v.Source != FromSaved || s.Duration(SessionLifetime) != 8*time.Hour {
		t.Errorf("saved: %+v", v)
	}
	if v := s.View(AutoMergeUsers); v.Value != "off" || v.Source != FromEnv || s.Bool(AutoMergeUsers) {
		t.Errorf("env: %+v", v)
	}
}

func TestEnvLocksTheSetting(t *testing.T) {
	s, _ := New(t.Context(), &memStore{m: map[string]store.SavedSetting{}}, env(map[string]string{"HEADBOARD_PASSKEYS": "on"}))

	if _, err := s.Set(t.Context(), Passkeys, "off"); !errors.Is(err, ErrLocked) {
		t.Fatalf("set: %v", err)
	}
	if _, err := s.Reset(t.Context(), Passkeys); !errors.Is(err, ErrLocked) {
		t.Fatalf("reset: %v", err)
	}
}

func TestEmptyOrInvalidEnvDoesNotLock(t *testing.T) {
	s, _ := New(t.Context(), &memStore{m: map[string]store.SavedSetting{}}, env(map[string]string{
		"HEADSCALE_DEBUG_URL":             "",
		"HEADBOARD_KEY_REMINDER_INTERVAL": "10s",
	}))

	if v := s.View(HeadscaleDebugURL); v.Source != FromDefault || v.Problem != "" {
		t.Errorf("empty env: %+v", v)
	}

	v := s.View(KeyReminderInterval)
	if v.Source != FromDefault || v.Problem == "" {
		t.Errorf("invalid env should be ignored with a problem: %+v", v)
	}
	if _, err := s.Set(t.Context(), KeyReminderInterval, "30m"); err != nil {
		t.Errorf("an ignored env value must not lock: %v", err)
	}
}

func TestSetValidatesNormalizesAndNotifies(t *testing.T) {
	st := &memStore{m: map[string]store.SavedSetting{}}
	s, _ := New(t.Context(), st, env(nil))

	var heard []Key
	s.OnChange(func(k Key) { heard = append(heard, k) })

	cases := []struct {
		key  Key
		raw  string
		want string
		bad  bool
	}{
		{SessionLifetime, " 90m ", "1h30m", false},
		{SessionLifetime, "5m", "", true},
		{SessionLifetime, "800h", "", true},
		{Passkeys, "No", "off", false},
		{ServerOfflineSeverity, "INFO", "info", false},
		{ServerOfflineSeverity, "loud", "", true},
		{HeadscaleDebugURL, "http://headscale:9090/", "http://headscale:9090", false},
		{HeadscaleDebugURL, "headscale:9090", "", true},
		{HeadscaleDebugURL, "", "", false},
	}
	for _, c := range cases {
		v, err := s.Set(t.Context(), c.key, c.raw)
		if c.bad {
			if err == nil {
				t.Errorf("%s=%q: want an error", c.key, c.raw)
			}
			continue
		}
		if err != nil || v.Value != c.want || st.m[string(c.key)].Value != c.want {
			t.Errorf("%s=%q: got %q (saved %q), err %v", c.key, c.raw, v.Value, st.m[string(c.key)].Value, err)
		}
	}

	if len(heard) != 5 {
		t.Errorf("listeners heard %d changes, want 5", len(heard))
	}

	if _, err := s.Set(t.Context(), "nope", "x"); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown key: %v", err)
	}
}

func TestResetReturnsToDefault(t *testing.T) {
	st := &memStore{m: map[string]store.SavedSetting{"key_reminder_all_keys": {Value: "on"}}}
	s, _ := New(t.Context(), st, env(nil))

	v, err := s.Reset(t.Context(), KeyReminderAllKeys)
	if err != nil || v.Value != "off" || v.Source != FromDefault {
		t.Fatalf("reset: %+v %v", v, err)
	}
}

func TestSavedValueThatNoLongerPassesIsIgnored(t *testing.T) {
	st := &memStore{m: map[string]store.SavedSetting{"session_lifetime": {Value: "1m"}}}
	s, _ := New(t.Context(), st, env(nil))

	if v := s.View(SessionLifetime); v.Value != "12h" || v.Problem == "" {
		t.Fatalf("got %+v", v)
	}
}
