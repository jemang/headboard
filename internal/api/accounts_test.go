package api

import (
	"errors"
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

// Two owners, and one shuts the other out: the one left is the only owner who
// can sign in. They can be neither demoted nor shut out until another owner
// can act again, or nobody could ever change an owner.
func TestTheLastOwnerWhoCanSignInIsKept(t *testing.T) {
	api, st, _ := sudoAPI(t)
	ctx := t.Context()
	a := localAdmin(t, st, "246813")
	b, err := st.UpsertLogin(ctx, store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "b", Email: "b@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetRole(ctx, b.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetAdmission(ctx, b.ID, store.AdmissionActive); err != nil {
		t.Fatal(err)
	}
	asA := auth.WithPrincipal(ctx, auth.Principal{User: a, SudoUntil: time.Now().Add(time.Minute)})
	role := func(id int64, r string) int {
		return api.DoCtx(asA, http.MethodPut, fmt.Sprintf("/api/accounts/%d/role", id), map[string]any{"role": r}).Code
	}
	admission := func(id int64, s string) int {
		return api.DoCtx(asA, http.MethodPut, fmt.Sprintf("/api/accounts/%d/admission", id), map[string]any{"admission": s}).Code
	}

	if c := admission(b.ID, "rejected"); c != http.StatusOK {
		t.Fatalf("an owner shuts another out: %d", c)
	}
	// b is still an owner by role, but cannot sign in: a must stay.
	if c := role(a.ID, "admin"); c != http.StatusConflict {
		t.Errorf("demoting the only owner who can sign in: %d, want 409", c)
	}
	if got, _ := st.UserByID(ctx, a.ID); got.Role != store.RoleOwner {
		t.Errorf("a is now %s", got.Role)
	}

	// With b back, a can step down, and then b is the one who must stay.
	if c := admission(b.ID, "active"); c != http.StatusOK {
		t.Fatalf("let b back in: %d", c)
	}
	if c := role(a.ID, "admin"); c != http.StatusOK {
		t.Errorf("demoting a with another owner active: %d, want 200", c)
	}
	if _, err := st.SetAdmissionKeepingOwner(ctx, b.ID, store.AdmissionRejected); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("shutting out the last owner in the store: %v, want ErrLastOwner", err)
	}
	if _, err := st.SetRoleKeepingOwner(ctx, b.ID, store.RoleMember); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("demoting the last owner in the store: %v, want ErrLastOwner", err)
	}
	if _, err := st.SetRoleKeepingOwner(ctx, 9999, store.RoleMember); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown account: %v, want ErrNotFound", err)
	}
}
