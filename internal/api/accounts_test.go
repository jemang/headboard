package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

func openAccountStore(t *testing.T) *store.Store {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "headboard.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(st.Close)

	return st
}

func TestSetAccountAdmissionRequiresUserManagement(t *testing.T) {
	st := openAccountStore(t)
	ctx := t.Context()

	owner, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "owner", Email: "owner@example.com"})
	if err != nil {
		t.Fatalf("owner login: %v", err)
	}
	target, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "member", Email: "member@example.com"})
	if err != nil {
		t.Fatalf("member login: %v", err)
	}
	deps := Deps{Store: st, Log: slog.Default()}

	// Approving accounts is a sudo action; this test is about the role check.
	owner.PinHash = "set"
	approved, err := setAccountAdmission(auth.WithPrincipal(ctx, auth.Principal{User: owner, SudoUntil: time.Now().Add(time.Minute)}), deps, target.ID, store.AdmissionActive)
	if err != nil {
		t.Fatalf("owner approval: %v", err)
	}
	if approved.Admission != store.AdmissionActive {
		t.Errorf("admission = %s, want active", approved.Admission)
	}

	networkAdmin := owner
	networkAdmin.Role = store.RoleNetworkAdmin
	if _, err := setAccountAdmission(auth.WithPrincipal(ctx, auth.Principal{User: networkAdmin}), deps, target.ID, store.AdmissionRejected); err == nil {
		t.Error("network admin changed account admission")
	}
}

// Saving the role an account already has is not a change: no audit row
// ("member → member"), and the account comes back as it was.
func TestSetAccountRoleToTheSameRoleWritesNothing(t *testing.T) {
	api, st, _ := sudoAPI(t)
	u := localAdmin(t, st, "246813")
	member, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "member", Email: "member@example.com"})
	if err != nil {
		t.Fatalf("member login: %v", err)
	}
	on := auth.WithPrincipal(t.Context(), auth.Principal{User: u, SudoUntil: time.Now().Add(time.Minute)})
	path := fmt.Sprintf("/api/accounts/%d/role", member.ID)
	roleAudits := func() int {
		entries, err := st.ListAudit(t.Context(), store.AuditFilter{Action: "account.role"})
		if err != nil {
			t.Fatalf("ListAudit: %v", err)
		}

		return len(entries)
	}

	if resp := api.DoCtx(on, http.MethodPut, path, map[string]any{"role": string(member.Role)}); resp.Code != http.StatusOK {
		t.Fatalf("same role: %d %s", resp.Code, resp.Body)
	}
	if n := roleAudits(); n != 0 {
		t.Errorf("same role wrote %d audit rows, want 0", n)
	}

	if resp := api.DoCtx(on, http.MethodPut, path, map[string]any{"role": "admin"}); resp.Code != http.StatusOK {
		t.Fatalf("real change: %d %s", resp.Code, resp.Body)
	}
	if n := roleAudits(); n != 1 {
		t.Errorf("real change wrote %d audit rows, want 1", n)
	}
}

// An admin manages people but not owners: rejecting an owner would lock out
// the one role above them, which the role and passkey endpoints already refuse.
// Nobody can reject their own account either, so an owner is always left.
func TestSetAccountAdmissionProtectsOwnersAndSelf(t *testing.T) {
	st := openAccountStore(t)
	ctx := t.Context()

	owner, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "owner", Email: "owner@example.com"})
	if err != nil {
		t.Fatalf("owner login: %v", err)
	}
	second, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "second", Email: "second@example.com"})
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	deps := Deps{Store: st, Log: slog.Default()}
	sudo := func(u store.User) auth.Principal {
		u.PinHash = "set"
		u.Admission = store.AdmissionActive

		return auth.Principal{User: u, SudoUntil: time.Now().Add(time.Minute)}
	}

	admin := second
	admin.Role = store.RoleAdmin
	if _, err := setAccountAdmission(auth.WithPrincipal(ctx, sudo(admin)), deps, owner.ID, store.AdmissionRejected); err == nil {
		t.Error("an admin rejected an owner")
	}
	if got, _ := st.UserByID(ctx, owner.ID); got.Admission != store.AdmissionActive {
		t.Errorf("owner admission = %s after an admin's attempt, want active", got.Admission)
	}

	if _, err := setAccountAdmission(auth.WithPrincipal(ctx, sudo(owner)), deps, owner.ID, store.AdmissionRejected); err == nil {
		t.Error("an owner rejected their own account")
	}
	if got, _ := st.UserByID(ctx, owner.ID); got.Admission != store.AdmissionActive {
		t.Errorf("owner admission = %s after rejecting themselves, want active", got.Admission)
	}

	// One owner may still shut another out.
	if _, err := st.SetRole(ctx, second.ID, store.RoleOwner); err != nil {
		t.Fatalf("promote second: %v", err)
	}
	if _, err := setAccountAdmission(auth.WithPrincipal(ctx, sudo(owner)), deps, second.ID, store.AdmissionRejected); err != nil {
		t.Errorf("an owner could not reject another owner: %v", err)
	}
}
