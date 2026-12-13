package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/settings"
	"github.com/jemang/headboard/internal/store"
)

func settingsAPI(t *testing.T, env map[string]string) (humatest.TestAPI, *store.Store, store.User) {
	t.Helper()

	st := openAccountStore(t)
	svc, err := settings.New(t.Context(), st, func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}

	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Settings: svc, PasskeysUnavailable: "public URL is an IP address", HeadscaleURL: "http://headscale:8080"})
	}

	return api, st, localAdmin(t, st, "246813")
}

func TestSettingsAreOwnerOnly(t *testing.T) {
	api, _, owner := settingsAPI(t, nil)

	admin := owner
	admin.Role = store.RoleAdmin
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: admin, SudoUntil: time.Now().Add(time.Minute)})

	if resp := api.DoCtx(ctx, http.MethodGet, "/api/settings"); resp.Code != http.StatusForbidden {
		t.Errorf("admin list: %d, want 403", resp.Code)
	}
	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/session_lifetime", map[string]string{"value": "8h"}); resp.Code != http.StatusForbidden {
		t.Errorf("admin save: %d, want 403", resp.Code)
	}
}

func TestSettingsSaveNeedsThePinAndIsAudited(t *testing.T) {
	api, st, owner := settingsAPI(t, nil)

	noSudo := auth.WithPrincipal(t.Context(), auth.Principal{User: owner})
	if resp := api.DoCtx(noSudo, http.MethodPut, "/api/settings/session_lifetime", map[string]string{"value": "8h"}); resp.Code != http.StatusForbidden {
		t.Fatalf("save without sudo: %d %s, want 403", resp.Code, resp.Body)
	}

	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: owner, SudoUntil: time.Now().Add(time.Minute)})

	resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/session_lifetime", map[string]string{"value": "90m"})
	var got SettingView
	_ = json.Unmarshal(resp.Body.Bytes(), &got)
	if resp.Code != http.StatusOK || got.Value != "1h30m" || got.Source != "saved" {
		t.Fatalf("save: %d %s", resp.Code, resp.Body)
	}

	resp = api.DoCtx(ctx, http.MethodPut, "/api/settings/session_lifetime", map[string]string{"value": "5m"})
	if resp.Code != http.StatusUnprocessableEntity || !strings.Contains(resp.Body.String(), "between 15m and 720h") {
		t.Errorf("out of range: %d %s, want 422 naming the range", resp.Code, resp.Body)
	}

	resp = api.DoCtx(ctx, http.MethodDelete, "/api/settings/session_lifetime")
	_ = json.Unmarshal(resp.Body.Bytes(), &got)
	if resp.Code != http.StatusOK || got.Value != "12h" || got.Source != "default" {
		t.Errorf("reset: %d %s", resp.Code, resp.Body)
	}

	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/nope", map[string]string{"value": "x"}); resp.Code != http.StatusNotFound {
		t.Errorf("unknown key: %d, want 404", resp.Code)
	}

	entries, err := st.ListAudit(t.Context(), store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range entries {
		if e.TargetType == "setting" {
			actions = append(actions, e.Action+":"+e.TargetLabel)
		}
	}
	if strings.Join(actions, ",") != "setting.reset:session_lifetime,setting.update:session_lifetime" {
		t.Errorf("audit = %v", actions)
	}
}

func TestEnvironmentLockedSettingRefusesChanges(t *testing.T) {
	api, _, owner := settingsAPI(t, map[string]string{"HEADBOARD_PASSKEYS": "off"})
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: owner, SudoUntil: time.Now().Add(time.Minute)})

	resp := api.DoCtx(ctx, http.MethodGet, "/api/settings")
	var list struct{ Settings []SettingView }
	_ = json.Unmarshal(resp.Body.Bytes(), &list)

	var pk SettingView
	for _, s := range list.Settings {
		if s.Key == "passkeys" {
			pk = s
		}
	}
	if len(list.Settings) != len(settings.Defs) || pk.Source != "environment" || pk.Env != "HEADBOARD_PASSKEYS" || pk.Unavailable == "" {
		t.Fatalf("list: %d settings, passkeys %+v", len(list.Settings), pk)
	}

	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/passkeys", map[string]string{"value": "on"}); resp.Code != http.StatusConflict {
		t.Errorf("save locked: %d, want 409", resp.Code)
	}
}

// The debug key goes with every request to the debug URL, so a saved URL may
// only point at the Headscale host.
func TestDebugURLMustBeOnTheHeadscaleHost(t *testing.T) {
	api, _, owner := settingsAPI(t, nil)
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: owner, SudoUntil: time.Now().Add(time.Minute)})

	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/headscale_debug_url", map[string]string{"value": "https://evil.example:9090"}); resp.Code != http.StatusUnprocessableEntity || !strings.Contains(resp.Body.String(), "headscale") {
		t.Errorf("foreign host: %d %s, want 422 naming the Headscale host", resp.Code, resp.Body)
	}
	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/headscale_debug_url", map[string]string{"value": "http://headscale:9090"}); resp.Code != http.StatusOK {
		t.Errorf("same host, other port: %d %s", resp.Code, resp.Body)
	}
	if resp := api.DoCtx(ctx, http.MethodPut, "/api/settings/headscale_debug_url", map[string]string{"value": ""}); resp.Code != http.StatusOK {
		t.Errorf("turning it off: %d %s", resp.Code, resp.Body)
	}
}
