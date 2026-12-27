package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

// Marking a device important is an admin's call, shows on the device, is
// recorded once per real change, and can be taken back.
func TestMarkingADeviceImportant(t *testing.T) {
	st := openAccountStore(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := tailnet.New(readsOK{}, time.Hour, quiet)
	w.Refresh(t.Context())
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: quiet, Sessions: &fakeSessions{}, Tailnet: w, Headscale: readsOK{}})
	}
	admin := localAdmin(t, st, "246813")
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: admin, SudoUntil: time.Now().Add(time.Minute)})

	// Without sudo the mark cannot be set or cleared: clearing it silences an alert.
	noSudo := auth.WithPrincipal(t.Context(), auth.Principal{User: admin})
	if resp := api.DoCtx(noSudo, http.MethodPut, "/api/devices/1/important", map[string]any{"important": false}); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}

	important := func() bool {
		resp := api.DoCtx(ctx, http.MethodGet, "/api/devices/1")
		var d Device
		if err := json.Unmarshal(resp.Body.Bytes(), &d); err != nil || resp.Code != http.StatusOK {
			t.Fatalf("get device: %d %s", resp.Code, resp.Body)
		}

		return d.Important
	}
	set := func(on bool) int {
		return api.DoCtx(ctx, http.MethodPut, "/api/devices/1/important", map[string]any{"important": on}).Code
	}

	if important() {
		t.Fatal("a device starts unmarked")
	}
	// Twice: the second call changes nothing and must not add an audit row.
	for range 2 {
		if c := set(true); c != http.StatusOK {
			t.Fatalf("mark: %d", c)
		}
	}
	if !important() {
		t.Error("the mark does not show on the device")
	}
	if c := set(false); c != http.StatusOK || important() {
		t.Errorf("clear: %d, still important=%v", c, important())
	}

	rows, err := st.ListAudit(t.Context(), store.AuditFilter{Action: "device.important"})
	if err != nil || len(rows) != 2 {
		t.Errorf("audit rows = %d (%v), want 2: marked, then cleared", len(rows), err)
	}

	// A member cannot mark devices, and an unknown device is a 404.
	member := admin
	member.Role = store.RoleMember
	if c := api.DoCtx(auth.WithPrincipal(t.Context(), auth.Principal{User: member, SudoUntil: time.Now().Add(time.Minute)}), http.MethodPut, "/api/devices/1/important", map[string]any{"important": true}).Code; c != http.StatusForbidden {
		t.Errorf("member: %d, want 403", c)
	}
	if c := api.DoCtx(ctx, http.MethodPut, "/api/devices/99/important", map[string]any{"important": true}).Code; c != http.StatusNotFound {
		t.Errorf("unknown device: %d, want 404", c)
	}
}
