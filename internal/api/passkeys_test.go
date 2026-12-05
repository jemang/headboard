package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

// fakePasskeys stands in for the WebAuthn ceremony, which internal/auth tests
// end to end with a software authenticator. Here only the API around it is
// under test: who may start it, what is stored and audited, what is shown.
type fakePasskeys struct {
	on    bool
	st    *store.Store
	begun int
	kept  []int64
	next  int
}

func (f *fakePasskeys) PasskeysEnabled() bool { return f.on }

func (f *fakePasskeys) BeginPasskeyRegistration(context.Context, store.User) (json.RawMessage, error) {
	f.begun++

	return json.RawMessage(`{"publicKey":{"challenge":"dGVzdA"}}`), nil
}

func (f *fakePasskeys) FinishPasskeyRegistration(ctx context.Context, u store.User, name, ua string, _ []byte) (store.Passkey, error) {
	f.next++
	if name == "" {
		name = auth.DefaultPasskeyName(ua)
	}

	return f.st.AddPasskey(ctx, store.Passkey{
		UserID: u.ID, CredentialID: []byte("cred-" + strconv.Itoa(f.next) + "-" + u.Email),
		PublicKey: []byte("secret-looking-cose-key"), BackupEligible: true, BackupState: true, Name: name,
	})
}

func (f *fakePasskeys) KeepSignedIn(_ context.Context, id int64) error {
	f.kept = append(f.kept, id)

	return nil
}

func passkeyAPI(t *testing.T, on bool) (humatest.TestAPI, *store.Store, *fakePasskeys) {
	t.Helper()

	st := openAccountStore(t)
	pk := &fakePasskeys{on: on, st: st}
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Passkeys: pk})
	}

	return api, st, pk
}

func as(t *testing.T, u store.User, sudo, reauth bool) context.Context {
	t.Helper()
	p := auth.Principal{User: u, IP: "203.0.113.7"}
	if sudo {
		p.SudoUntil = time.Now().Add(time.Minute)
	}
	if reauth {
		p.ReauthAt = time.Now()
	}

	return auth.WithPrincipal(t.Context(), p)
}

func activeMember(t *testing.T, st *store.Store, sub string) store.User {
	t.Helper()
	u, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: sub, Email: sub + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	u, err = st.SetAdmission(t.Context(), u.ID, store.AdmissionActive)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestPasskeyEndpointsAreHiddenWhenOff(t *testing.T) {
	api, st, _ := passkeyAPI(t, false)
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	for _, path := range []string{"/api/me/passkeys"} {
		if w := api.DoCtx(ctx, http.MethodGet, path); w.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, w.Code)
		}
	}
	if w := api.DoCtx(ctx, http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{}); w.Code != http.StatusNotFound {
		t.Errorf("begin: %d, want 404", w.Code)
	}
	if got := api.Get("/api/auth/status").Body.String(); !strings.Contains(got, `"passkeysEnabled":false`) {
		t.Errorf("status %s", got)
	}

	on, _, _ := passkeyAPI(t, true)
	if got := on.Get("/api/auth/status").Body.String(); !strings.Contains(got, `"passkeysEnabled":true`) {
		t.Errorf("status when on: %s", got)
	}
}

func TestAddingAPasskeyNeedsAStepUp(t *testing.T) {
	api, st, pk := passkeyAPI(t, true)
	owner := localAdmin(t, st, "246813")

	// a PIN role: sudo
	w := api.DoCtx(as(t, owner, false, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{})
	if w.Code != http.StatusForbidden || code(t, w.Body.Bytes()) != "sudo_required" {
		t.Errorf("PIN role without sudo: %d %s", w.Code, w.Body)
	}
	if w := api.DoCtx(as(t, owner, true, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{}); w.Code != http.StatusOK {
		t.Errorf("PIN role with sudo: %d %s", w.Code, w.Body)
	}

	// an identity-provider member: a fresh sign-in at the provider
	member := activeMember(t, st, "bob")
	w = api.DoCtx(as(t, member, false, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{})
	if w.Code != http.StatusForbidden || code(t, w.Body.Bytes()) != "reauth_required" {
		t.Errorf("OIDC member without re-auth: %d %s", w.Code, w.Body)
	}
	if w := api.DoCtx(as(t, member, false, true), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{}); w.Code != http.StatusOK {
		t.Errorf("OIDC member after re-auth: %d %s", w.Code, w.Body)
	}

	// a local member (a demoted local owner): the password
	other := activeMember(t, st, "carol")
	if _, err := st.SetRole(t.Context(), other.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}
	local, err := st.SetRole(t.Context(), owner.ID, store.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	w = api.DoCtx(as(t, local, false, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{})
	if w.Code != http.StatusForbidden || code(t, w.Body.Bytes()) != "password_required" {
		t.Errorf("local member without password: %d %s", w.Code, w.Body)
	}
	w = api.DoCtx(as(t, local, false, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{"password": "wrong"})
	if w.Code != http.StatusUnauthorized || code(t, w.Body.Bytes()) != "password_wrong" {
		t.Errorf("local member with a wrong password: %d %s", w.Code, w.Body)
	}
	if after, _ := st.UserByID(t.Context(), local.ID); after.PinFailures != 1 {
		t.Errorf("wrong password not counted: %d", after.PinFailures)
	}
	if w := api.DoCtx(as(t, local, false, false), http.MethodPost, "/api/me/passkeys/register/begin", map[string]any{"password": "correct horse battery"}); w.Code != http.StatusOK {
		t.Errorf("local member with the password: %d %s", w.Code, w.Body)
	}

	if pk.begun != 3 {
		t.Errorf("ceremonies begun = %d, want 3 (only after a step-up)", pk.begun)
	}
}

func TestPasskeyAddListRenameAndAudit(t *testing.T) {
	api, st, _ := passkeyAPI(t, true)
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	w := api.DoCtx(ctx, http.MethodPost, "/api/me/passkeys/register/finish", map[string]any{"credential": map[string]any{"id": "x"}})
	if w.Code != http.StatusOK {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	var added PasskeyView
	_ = json.Unmarshal(w.Body.Bytes(), &added)
	if added.Name != "Passkey" || !added.Synced || added.ID == 0 {
		t.Errorf("added %+v", added)
	}

	list := api.DoCtx(ctx, http.MethodGet, "/api/me/passkeys").Body.String()
	if !strings.Contains(list, `"name":"Passkey"`) {
		t.Errorf("list %s", list)
	}
	for _, leak := range []string{"secret-looking-cose-key", "cred-1", "publicKey", "credential"} {
		if strings.Contains(list, leak) {
			t.Errorf("list leaks %q: %s", leak, list)
		}
	}

	id := strconv.FormatInt(added.ID, 10)
	if w := api.DoCtx(ctx, http.MethodPatch, "/api/me/passkeys/"+id, map[string]any{"name": "Work laptop"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Work laptop") {
		t.Errorf("rename: %d %s", w.Code, w.Body)
	}
	if w := api.DoCtx(ctx, http.MethodPatch, "/api/me/passkeys/"+id, map[string]any{"name": strings.Repeat("x", 65)}); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("65-character name: %d", w.Code)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"passkey."}})
	got := map[string]bool{}
	for _, e := range entries {
		got[e.Action] = true
		if strings.Contains(string(e.After)+string(e.Before), "cose") {
			t.Errorf("audit holds key material: %+v", e)
		}
	}
	if !got["passkey.add"] || !got["passkey.rename"] {
		t.Errorf("audited %v", got)
	}
}

func TestAnotherAccountsPasskeyIsNotFound(t *testing.T) {
	api, st, pk := passkeyAPI(t, true)
	owner := localAdmin(t, st, "246813")
	bob := activeMember(t, st, "bob")

	theirs, _ := pk.FinishPasskeyRegistration(t.Context(), bob, "", "", nil)
	id := strconv.FormatInt(theirs.ID, 10)
	ctx := as(t, owner, true, false)

	if w := api.DoCtx(ctx, http.MethodPatch, "/api/me/passkeys/"+id, map[string]any{"name": "mine"}); w.Code != http.StatusNotFound {
		t.Errorf("rename another's: %d", w.Code)
	}
	if w := api.DoCtx(ctx, http.MethodDelete, "/api/me/passkeys/"+id); w.Code != http.StatusNotFound {
		t.Errorf("delete another's: %d", w.Code)
	}
	if keys, _ := st.ListPasskeys(t.Context(), bob.ID); len(keys) != 1 || keys[0].Name != "Passkey" {
		t.Errorf("bob's passkey changed: %+v", keys)
	}
}

func TestRemovingAPasskeyEndsOtherSessionsButKeepsThisOne(t *testing.T) {
	api, st, pk := passkeyAPI(t, true)
	localAdmin(t, st, "246813") // the first account is the owner
	member := activeMember(t, st, "bob")
	mine, _ := pk.FinishPasskeyRegistration(t.Context(), member, "Phone", "", nil)
	id := strconv.FormatInt(mine.ID, 10)

	if w := api.DoCtx(as(t, member, false, false), http.MethodDelete, "/api/me/passkeys/"+id); w.Code != http.StatusForbidden {
		t.Errorf("delete without step-up: %d", w.Code)
	}

	if w := api.DoCtx(as(t, member, false, true), http.MethodDelete, "/api/me/passkeys/"+id); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	after, _ := st.UserByID(t.Context(), member.ID)
	if after.CredVersion != member.CredVersion+1 {
		t.Errorf("cred version %d, want %d", after.CredVersion, member.CredVersion+1)
	}
	if len(pk.kept) != 1 || pk.kept[0] != member.ID {
		t.Errorf("this session was not kept: %v", pk.kept)
	}
	if keys, _ := st.ListPasskeys(t.Context(), member.ID); len(keys) != 0 {
		t.Errorf("still %d passkeys", len(keys))
	}
	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"passkey.remove"}})
	if len(entries) != 1 || !strings.Contains(string(entries[0].Before), "Phone") {
		t.Errorf("removal audit %+v", entries)
	}
}

func TestAdminRemovesEveryPasskeyOfAnAccount(t *testing.T) {
	api, st, pk := passkeyAPI(t, true)
	owner := localAdmin(t, st, "246813")
	bob := activeMember(t, st, "bob")
	_, _ = pk.FinishPasskeyRegistration(t.Context(), bob, "", "", nil)
	_, _ = pk.FinishPasskeyRegistration(t.Context(), bob, "", "", nil)
	path := "/api/accounts/" + strconv.FormatInt(bob.ID, 10) + "/passkeys"

	if w := api.DoCtx(as(t, owner, false, false), http.MethodDelete, path); w.Code != http.StatusForbidden || code(t, w.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s", w.Code, w.Body)
	}
	if w := api.DoCtx(as(t, bob, false, true), http.MethodDelete, path); w.Code != http.StatusForbidden {
		t.Errorf("a member: %d", w.Code)
	}

	w := api.DoCtx(as(t, owner, true, false), http.MethodDelete, path)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"removed":2`) {
		t.Fatalf("remove all: %d %s", w.Code, w.Body)
	}
	if after, _ := st.UserByID(t.Context(), bob.ID); after.CredVersion != bob.CredVersion+1 {
		t.Error("the account was not signed out")
	}
	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"passkey.remove_all"}})
	if len(entries) != 1 || entries[0].TargetLabel != "bob@example.com" {
		t.Errorf("audit %+v", entries)
	}

	// an admin cannot touch an owner's passkeys
	admin := activeMember(t, st, "dana")
	admin, _ = st.SetRole(t.Context(), admin.ID, store.RoleAdmin)
	ph, _ := auth.HashPassword("135792")
	_ = st.SetPin(t.Context(), admin.ID, ph)
	admin, _ = st.UserByID(t.Context(), admin.ID)
	if w := api.DoCtx(as(t, admin, true, false), http.MethodDelete, "/api/accounts/"+strconv.FormatInt(owner.ID, 10)+"/passkeys"); w.Code != http.StatusForbidden {
		t.Errorf("admin on an owner: %d %s", w.Code, w.Body)
	}
	if w := api.DoCtx(as(t, owner, true, false), http.MethodDelete, "/api/accounts/9999/passkeys"); w.Code != http.StatusNotFound {
		t.Errorf("unknown account: %d", w.Code)
	}
}

func TestPendingAccountCannotManagePasskeys(t *testing.T) {
	api, st, _ := passkeyAPI(t, true)
	localAdmin(t, st, "246813")
	pending, _ := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "eve", Email: "eve@example.com"})

	if w := api.DoCtx(as(t, pending, false, true), http.MethodGet, "/api/me/passkeys"); w.Code != http.StatusForbidden {
		t.Errorf("pending list: %d", w.Code)
	}
}
