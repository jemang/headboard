package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/juanfont/headscale/hscontrol/types"
	"gorm.io/gorm"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

const testIssuer = "https://headboard.example.com/oidc"

func memberAPI(t *testing.T, c fixedClient, signIn string) (humatest.TestAPI, *store.Store) {
	t.Helper()

	st := openAccountStore(t)
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{
			Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Headscale: c,
			PublicURL:       "https://headboard.example.com",
			OIDCProvider:    OIDCProviderInfo{Enabled: true, Issuer: testIssuer, ClientID: "headscale", RedirectURI: "https://hs.example.com/oidc/callback"},
			HeadscaleSignIn: func(context.Context) string { return signIn },
		})
	}

	return api, st
}

type memberReply struct {
	Account   store.User `json:"account"`
	SetupURL  string     `json:"setupUrl"`
	ExpiresAt time.Time  `json:"expiresAt"`
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()

	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decoding %s: %v", body, err)
	}

	return v
}

func setupToken(t *testing.T, url string) string {
	t.Helper()

	token, ok := strings.CutPrefix(url, "https://headboard.example.com/setup#")
	if !ok || token == "" {
		t.Fatalf("setup link = %q, want https://headboard.example.com/setup#<token>", url)
	}

	return token
}

func hsUser(id uint, name string) types.User {
	return types.User{Model: gorm.Model{ID: id}, Name: name}
}

func auditActions(t *testing.T, st *store.Store) []string {
	t.Helper()

	entries, err := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	if err != nil {
		t.Fatal(err)
	}

	var out []string
	for _, e := range entries {
		out = append(out, e.Action)
	}

	return out
}

func TestAddMember(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	ctx := as(t, localAdmin(t, st, "246813"), true, false)

	resp := api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{
		"email": "alice@example.com", "displayName": "Alice Tan", "username": "alice",
	})
	if resp.Code != http.StatusOK {
		t.Fatalf("add member: %d %s", resp.Code, resp.Body)
	}

	got := decode[memberReply](t, resp.Body.Bytes())
	if got.Account.Role != store.RoleMember || got.Account.Admission != store.AdmissionActive || got.Account.Username != "alice" {
		t.Errorf("account = %+v, want an active member named alice", got.Account)
	}
	if left := time.Until(got.ExpiresAt); left < 71*time.Hour || left > 73*time.Hour {
		t.Errorf("link expires in %s, want about 72h", left)
	}

	owner, err := st.SetupTokenUser(t.Context(), auth.SetupTokenHash(setupToken(t, got.SetupURL)), time.Now())
	if err != nil || owner.ID != got.Account.ID {
		t.Errorf("the link resolves to account %d, %v, want %d", owner.ID, err, got.Account.ID)
	}

	if actions := auditActions(t, st); len(actions) != 1 || actions[0] != "account.create" {
		t.Errorf("audit = %v, want one account.create", actions)
	}
	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	if strings.Contains(string(entries[0].After), setupToken(t, got.SetupURL)) {
		t.Error("the audit entry holds the setup token")
	}
}

func TestAddMemberNeedsSudoAndManageUsers(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	admin := localAdmin(t, st, "246813")
	body := map[string]any{"email": "alice@example.com", "displayName": "Alice", "username": "alice"}

	if resp := api.DoCtx(as(t, admin, false, false), http.MethodPost, "/api/accounts", body); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}

	plain := activeMember(t, st, "bob")
	if resp := api.DoCtx(as(t, plain, true, false), http.MethodPost, "/api/accounts", body); resp.Code != http.StatusForbidden {
		t.Errorf("as a member: %d, want 403", resp.Code)
	}

	if n, _ := st.CountUsers(t.Context()); n != 2 {
		t.Errorf("accounts = %d, want 2: a refused request must create nothing", n)
	}
}

func TestAddMemberRefusesANameHeadscaleAlreadyUses(t *testing.T) {
	api, st := memberAPI(t, fixedClient{users: []types.User{hsUser(5, "alice")}}, "active")
	ctx := as(t, localAdmin(t, st, "246813"), true, false)

	resp := api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{"email": "alice@example.com", "displayName": "Alice", "username": "Alice"})
	if resp.Code != http.StatusConflict {
		t.Fatalf("a name headscale already has: %d %s, want 409", resp.Code, resp.Body)
	}

	// Linked to that very user, the name is theirs to keep.
	resp = api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{"email": "alice@example.com", "displayName": "Alice", "username": "alice", "headscaleUserId": 5})
	if resp.Code != http.StatusOK {
		t.Fatalf("linked to the existing user: %d %s", resp.Code, resp.Body)
	}
	if got := decode[memberReply](t, resp.Body.Bytes()); got.Account.HeadscaleUserID == nil || *got.Account.HeadscaleUserID != 5 {
		t.Errorf("link = %v, want headscale user 5", got.Account.HeadscaleUserID)
	}
}

func TestAddMemberRefusesBadInput(t *testing.T) {
	api, st := memberAPI(t, fixedClient{users: []types.User{hsUser(5, "carol")}}, "active")
	ctx := as(t, localAdmin(t, st, "246813"), true, false)

	post := func(body map[string]any) int {
		return api.DoCtx(ctx, http.MethodPost, "/api/accounts", body).Code
	}

	cases := []struct {
		label string
		body  map[string]any
		want  int
	}{
		{"not an address", map[string]any{"email": "alice", "displayName": "A", "username": "alice"}, http.StatusUnprocessableEntity},
		{"a name with the address", map[string]any{"email": "Alice <alice@example.com>", "displayName": "A", "username": "alice"}, http.StatusUnprocessableEntity},
		{"invalid username", map[string]any{"email": "alice@example.com", "displayName": "A", "username": "1alice"}, http.StatusUnprocessableEntity},
		{"unknown headscale user", map[string]any{"email": "alice@example.com", "displayName": "A", "username": "alice", "headscaleUserId": 99}, http.StatusUnprocessableEntity},
	}
	for _, c := range cases {
		if got := post(c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.label, got, c.want)
		}
	}

	if got := post(map[string]any{"email": "alice@example.com", "displayName": "A", "username": "alice"}); got != http.StatusOK {
		t.Fatalf("a good member: %d", got)
	}
	if got := post(map[string]any{"email": "ALICE@example.com", "displayName": "A", "username": "alice2"}); got != http.StatusConflict {
		t.Errorf("duplicate e-mail: %d, want 409", got)
	}
	if got := post(map[string]any{"email": "bob@example.com", "displayName": "B", "username": "alice"}); got != http.StatusConflict {
		t.Errorf("duplicate username: %d, want 409", got)
	}
}

func TestAddMemberFailsClosedWhenHeadscaleIsDown(t *testing.T) {
	api, st := memberAPI(t, fixedClient{err: errors.New("connection refused")}, "unknown")
	ctx := as(t, localAdmin(t, st, "246813"), true, false)

	resp := api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{"email": "alice@example.com", "displayName": "A", "username": "alice"})
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("headscale down: %d %s, want 503", resp.Code, resp.Body)
	}
	if n, _ := st.CountUsers(t.Context()); n != 1 {
		t.Errorf("accounts = %d, want 1: nothing may be created unchecked", n)
	}
}

func TestNewSetupLinkReplacesTheOld(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	ctx := as(t, localAdmin(t, st, "246813"), true, false)

	added := decode[memberReply](t, api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{"email": "alice@example.com", "displayName": "A", "username": "alice"}).Body.Bytes())
	first := setupToken(t, added.SetupURL)

	resp := api.DoCtx(ctx, http.MethodPost, "/api/accounts/"+itoa64(added.Account.ID)+"/setup-link")
	if resp.Code != http.StatusOK {
		t.Fatalf("new link: %d %s", resp.Code, resp.Body)
	}
	second := setupToken(t, decode[memberReply](t, resp.Body.Bytes()).SetupURL)

	if _, err := st.SetupTokenUser(t.Context(), auth.SetupTokenHash(first), time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the first link still works: %v", err)
	}
	if _, err := st.SetupTokenUser(t.Context(), auth.SetupTokenHash(second), time.Now()); err != nil {
		t.Errorf("the new link does not work: %v", err)
	}
	if actions := auditActions(t, st); len(actions) != 2 || actions[0] != "account.setup_link" {
		t.Errorf("audit (newest first) = %v, want account.setup_link then account.create", actions)
	}
}

func TestSetupLinkRules(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")

	idp := activeMember(t, st, "carol")
	admin := activeMember(t, st, "dave")
	admin, _ = st.SetRole(t.Context(), admin.ID, store.RoleAdmin)
	ph, _ := auth.HashPassword("135790")
	_ = st.SetPin(t.Context(), admin.ID, ph)
	admin, _ = st.UserByID(t.Context(), admin.ID)

	link := func(caller store.User, target int64) int {
		return api.DoCtx(as(t, caller, true, false), http.MethodPost, "/api/accounts/"+itoa64(target)+"/setup-link").Code
	}

	if got := link(owner, idp.ID); got != http.StatusConflict {
		t.Errorf("identity-provider account: %d, want 409", got)
	}
	if got := link(admin, owner.ID); got != http.StatusForbidden {
		t.Errorf("admin on an owner: %d, want 403", got)
	}
	if got := link(owner, owner.ID); got != http.StatusConflict {
		t.Errorf("on yourself: %d, want 409", got)
	}
	if got := link(owner, 999); got != http.StatusNotFound {
		t.Errorf("unknown account: %d, want 404", got)
	}
}

func TestSetAccountUsername(t *testing.T) {
	mine := types.User{Model: gorm.Model{ID: 9}, Name: "ops", ProviderIdentifier: sql.NullString{String: testIssuer + "/1", Valid: true}}
	api, st := memberAPI(t, fixedClient{users: []types.User{hsUser(5, "alice"), mine}}, "active")
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	put := func(id int64, name string) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodPut, "/api/accounts/"+itoa64(id)+"/username", map[string]any{"username": name})
	}

	if resp := put(owner.ID, "alice"); resp.Code != http.StatusConflict {
		t.Errorf("a name another headscale user has: %d, want 409", resp.Code)
	}
	if resp := put(owner.ID, "no spaces"); resp.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid name: %d, want 422", resp.Code)
	}

	// The user Headscale made for this very account is not a collision.
	resp := put(owner.ID, "ops")
	if resp.Code != http.StatusOK {
		t.Fatalf("own name: %d %s", resp.Code, resp.Body)
	}
	if got := decode[store.User](t, resp.Body.Bytes()); got.Username != "ops" {
		t.Errorf("username = %q, want ops", got.Username)
	}
	if actions := auditActions(t, st); len(actions) != 1 || actions[0] != "account.username" {
		t.Errorf("audit = %v, want one account.username", actions)
	}
}

func TestOIDCProviderStatus(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "callback-missing")
	owner := localAdmin(t, st, "246813")

	resp := api.DoCtx(as(t, owner, false, false), http.MethodGet, "/api/oidc-provider")
	if resp.Code != http.StatusOK {
		t.Fatalf("status: %d %s", resp.Code, resp.Body)
	}

	got := decode[map[string]any](t, resp.Body.Bytes())
	if got["enabled"] != true || got["issuer"] != testIssuer || got["clientId"] != "headscale" ||
		got["redirectUri"] != "https://hs.example.com/oidc/callback" || got["headscale"] != "callback-missing" {
		t.Errorf("status = %v", got)
	}
	if strings.Contains(strings.ToLower(resp.Body.String()), "secret") {
		t.Errorf("the status mentions a secret: %s", resp.Body)
	}

	if resp := api.DoCtx(as(t, activeMember(t, st, "bob"), false, false), http.MethodGet, "/api/oidc-provider"); resp.Code != http.StatusForbidden {
		t.Errorf("as a member: %d, want 403", resp.Code)
	}
}

func TestOIDCProviderStatusWhenOff(t *testing.T) {
	st := openAccountStore(t)
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, OIDCProvider: OIDCProviderInfo{Problem: "HEADSCALE_PUBLIC_URL is not set"}})
	}

	resp := api.DoCtx(as(t, localAdmin(t, st, "246813"), false, false), http.MethodGet, "/api/oidc-provider")
	got := decode[map[string]any](t, resp.Body.Bytes())
	if got["enabled"] != false || got["problem"] != "HEADSCALE_PUBLIC_URL is not set" || got["headscale"] != "unknown" {
		t.Errorf("status = %v, want off with the problem and unknown", got)
	}
	if _, ok := got["issuer"]; ok {
		t.Errorf("an off provider reports an issuer: %v", got)
	}
}

func TestDeleteAccount(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	target, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", DisplayName: "Alice", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	del := func(ctx context.Context, id int64) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodDelete, "/api/accounts/"+itoa64(id))
	}

	if resp := del(as(t, owner, false, false), target.ID); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}
	if resp := del(ctx, owner.ID); resp.Code != http.StatusConflict {
		t.Errorf("your own account: %d, want 409", resp.Code)
	}
	if resp := del(ctx, 9999); resp.Code != http.StatusNotFound {
		t.Errorf("no such account: %d, want 404", resp.Code)
	}

	if resp := del(ctx, target.ID); resp.Code != http.StatusNoContent {
		t.Fatalf("delete a member: %d %s", resp.Code, resp.Body)
	}
	if _, err := st.UserByID(t.Context(), target.ID); err == nil {
		t.Error("the account is still there")
	}
	if actions := auditActions(t, st); len(actions) != 1 || actions[0] != "account.delete" {
		t.Errorf("audit = %v, want one account.delete", actions)
	}
}

func TestOnlyAnOwnerDeletesAnOwner(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")

	admin := activeMember(t, st, "bob")
	admin, err := st.SetRole(t.Context(), admin.ID, store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	// With a PIN, or the request is refused for the missing PIN and the owner
	// rule is never reached.
	pin, _ := auth.HashPassword("135790")
	if err := st.SetPin(t.Context(), admin.ID, pin); err != nil {
		t.Fatal(err)
	}
	if admin, err = st.UserByID(t.Context(), admin.ID); err != nil {
		t.Fatal(err)
	}

	if resp := api.DoCtx(as(t, admin, true, false), http.MethodDelete, "/api/accounts/"+itoa64(owner.ID)); resp.Code != http.StatusForbidden || !strings.Contains(resp.Body.String(), "only an owner") {
		t.Errorf("an admin deleting an owner: %d %s, want 403 from the owner rule", resp.Code, resp.Body)
	}

	plain := activeMember(t, st, "carol")
	if resp := api.DoCtx(as(t, plain, true, false), http.MethodDelete, "/api/accounts/"+itoa64(admin.ID)); resp.Code != http.StatusForbidden {
		t.Errorf("a member deleting an account: %d, want 403", resp.Code)
	}

	if n, _ := st.CountUsers(t.Context()); n != 3 {
		t.Errorf("accounts = %d, want 3: a refused request must delete nothing", n)
	}
}

func TestSetAccountProfile(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	target, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", DisplayName: "alice@example.com", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	put := func(ctx context.Context, id int64, email, name string) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodPut, "/api/accounts/"+itoa64(id)+"/profile", map[string]any{"email": email, "displayName": name})
	}

	if resp := put(as(t, owner, false, false), target.ID, "alice.tan@example.com", "Alice Tan"); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}
	if resp := put(ctx, target.ID, "not an address", "Alice"); resp.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad e-mail: %d, want 422", resp.Code)
	}
	if resp := put(ctx, target.ID, "OPS@example.com", "Alice"); resp.Code != http.StatusConflict {
		t.Errorf("another account's e-mail: %d, want 409", resp.Code)
	}
	if resp := put(ctx, 9999, "x@example.com", "X"); resp.Code != http.StatusNotFound {
		t.Errorf("no such account: %d, want 404", resp.Code)
	}

	resp := put(ctx, target.ID, "alice.tan@example.com", " Alice Tan ")
	if resp.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", resp.Code, resp.Body)
	}
	if got := decode[store.User](t, resp.Body.Bytes()); got.Email != "alice.tan@example.com" || got.DisplayName != "Alice Tan" || got.Username != "alice" {
		t.Errorf("email=%q name=%q username=%q", got.Email, got.DisplayName, got.Username)
	}

	// No name falls back to the e-mail, as it does when a member is added.
	if got := decode[store.User](t, put(ctx, target.ID, "alice.tan@example.com", "").Body.Bytes()); got.DisplayName != "alice.tan@example.com" {
		t.Errorf("empty name = %q, want the e-mail", got.DisplayName)
	}

	if actions := auditActions(t, st); len(actions) != 2 || actions[0] != "account.profile" {
		t.Errorf("audit = %v, want two account.profile", actions)
	}
}

// An account from an identity provider is given its e-mail and name by the
// provider at every sign-in, so an edit here would not last.
func TestSetAccountProfileRefusesProviderAccounts(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")

	u, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "carol@example.com", DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}

	resp := api.DoCtx(as(t, owner, true, false), http.MethodPut, "/api/accounts/"+itoa64(u.ID)+"/profile", map[string]any{"email": "other@example.com", "displayName": "Other"})
	if resp.Code != http.StatusConflict {
		t.Errorf("provider account: %d, want 409", resp.Code)
	}
}

func TestConvertAccount(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	carol, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "Carol@example.com", DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetRole(t.Context(), carol.ID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}

	convert := func(ctx context.Context, id int64) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodPost, "/api/accounts/"+itoa64(id)+"/convert")
	}

	if resp := convert(as(t, owner, false, false), carol.ID); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}
	if resp := convert(ctx, 9999); resp.Code != http.StatusNotFound {
		t.Errorf("no such account: %d, want 404", resp.Code)
	}
	if resp := convert(ctx, owner.ID); resp.Code != http.StatusConflict {
		t.Errorf("an account that already has a password: %d, want 409", resp.Code)
	}

	resp := convert(ctx, carol.ID)
	if resp.Code != http.StatusOK {
		t.Fatalf("convert: %d %s", resp.Code, resp.Body)
	}

	got := decode[memberReply](t, resp.Body.Bytes())
	if got.Account.ID != carol.ID || !got.Account.PasswordAccount || got.Account.Role != store.RoleAdmin {
		t.Errorf("reply: id=%d local=%v role=%s, want the same account as a password account with its role", got.Account.ID, got.Account.PasswordAccount, got.Account.Role)
	}

	// The link in the reply is the way in: it belongs to this account.
	linked, err := st.SetupTokenUser(t.Context(), auth.SetupTokenHash(setupToken(t, got.SetupURL)), time.Now())
	if err != nil || linked.ID != carol.ID {
		t.Errorf("the setup link: account %d, err %v; want account %d", linked.ID, err, carol.ID)
	}

	if after, _ := st.UserByLocalEmail(t.Context(), "carol@example.com"); after.ID != carol.ID {
		t.Errorf("password sign-in finds account %d, want %d", after.ID, carol.ID)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	found := false
	for _, e := range entries {
		if e.Action == "account.convert" {
			found = true
			if strings.Contains(string(e.After), setupToken(t, got.SetupURL)) {
				t.Error("the audit entry holds the setup token")
			}
		}
	}
	if !found {
		t.Error("the conversion is not in the audit log")
	}
}

func TestConvertAccountRules(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")
	localAdmin(t, st, "246813")

	admin := activeMember(t, st, "bob")
	admin, err := st.SetRole(t.Context(), admin.ID, store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	// With a PIN, or every request is refused for the missing PIN and the
	// rules below are never reached.
	pin, _ := auth.HashPassword("135790")
	if err := st.SetPin(t.Context(), admin.ID, pin); err != nil {
		t.Fatal(err)
	}
	if admin, err = st.UserByID(t.Context(), admin.ID); err != nil {
		t.Fatal(err)
	}

	boss, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "boss", Email: "boss@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetRole(t.Context(), boss.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}

	convert := func(id int64) *httptest.ResponseRecorder {
		return api.DoCtx(as(t, admin, true, false), http.MethodPost, "/api/accounts/"+itoa64(id)+"/convert")
	}

	if resp := convert(boss.ID); resp.Code != http.StatusForbidden || !strings.Contains(resp.Body.String(), "only an owner") {
		t.Errorf("an admin converting an owner: %d %s, want 403 from the owner rule", resp.Code, resp.Body)
	}

	// The address a password account already signs in with cannot be taken.
	twin, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "twin", Email: "OPS@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if resp := convert(twin.ID); resp.Code != http.StatusConflict {
		t.Errorf("an e-mail a password account has: %d, want 409", resp.Code)
	}

	// Without an address to sign in with there is nothing to convert to.
	blank, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "blank", Email: "no address here"})
	if err != nil {
		t.Fatal(err)
	}
	if resp := convert(blank.ID); resp.Code != http.StatusUnprocessableEntity {
		t.Errorf("an account with no usable e-mail: %d, want 422", resp.Code)
	}

	for _, id := range []int64{boss.ID, twin.ID, blank.ID} {
		if after, _ := st.UserByID(t.Context(), id); after.Local() {
			t.Errorf("account %d was converted although the request was refused", id)
		}
	}
}

// The sign-in page offers "Forgot password?" only when a link can be mailed.
func TestAuthStatusSaysWhetherAResetLinkCanBeMailed(t *testing.T) {
	off, _ := memberAPI(t, fixedClient{}, "active")
	if got := off.Get("/api/auth/status").Body.String(); !strings.Contains(got, `"passwordResetEnabled":false`) {
		t.Errorf("without a mail server: %s", got)
	}

	st := openAccountStore(t)
	_, on := humatest.New(t)
	for _, fn := range registrations {
		fn(on, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, PasswordReset: true})
	}
	if got := on.Get("/api/auth/status").Body.String(); !strings.Contains(got, `"passwordResetEnabled":true`) {
		t.Errorf("with a mail server: %s", got)
	}
}

type setupMail struct {
	to            []string
	subject, body string
}

// fakeSetupMailer keeps what it is asked to send.
type fakeSetupMailer struct {
	sent []setupMail
	err  error
}

func (m *fakeSetupMailer) Send(_ context.Context, to []string, subject, body string) error {
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, setupMail{to: to, subject: subject, body: body})

	return nil
}

// mailAPI is memberAPI with a mail sender.
func mailAPI(t *testing.T) (humatest.TestAPI, *store.Store, *fakeSetupMailer) {
	t.Helper()

	st := openAccountStore(t)
	m := &fakeSetupMailer{}
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{
			Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Headscale: fixedClient{},
			PublicURL: "https://headboard.example.com", SetupMailer: m,
		})
	}

	return api, st, m
}

func addAlice(t *testing.T, api humatest.TestAPI, ctx context.Context) memberReply {
	t.Helper()

	resp := api.DoCtx(ctx, http.MethodPost, "/api/accounts", map[string]any{"email": "alice@example.com", "displayName": "Alice", "username": "alice"})
	if resp.Code != http.StatusOK {
		t.Fatalf("add member: %d %s", resp.Code, resp.Body)
	}

	return decode[memberReply](t, resp.Body.Bytes())
}

func TestSetupLinkSaysWhetherItCanBeMailed(t *testing.T) {
	off, st := memberAPI(t, fixedClient{}, "active")
	raw := off.DoCtx(as(t, localAdmin(t, st, "246813"), true, false), http.MethodPost, "/api/accounts",
		map[string]any{"email": "alice@example.com", "username": "alice"}).Body.String()
	if !strings.Contains(raw, `"canEmail":false`) {
		t.Errorf("without a mail server: %s", raw)
	}

	on, st2, _ := mailAPI(t)
	raw = on.DoCtx(as(t, localAdmin(t, st2, "246813"), true, false), http.MethodPost, "/api/accounts",
		map[string]any{"email": "alice@example.com", "username": "alice"}).Body.String()
	if !strings.Contains(raw, `"canEmail":true`) {
		t.Errorf("with a mail server: %s", raw)
	}
}

func TestMailSetupLink(t *testing.T) {
	api, st, m := mailAPI(t)
	owner := localAdmin(t, st, "246813")
	ctx := as(t, owner, true, false)

	added := addAlice(t, api, ctx)
	token := setupToken(t, added.SetupURL)

	mail := func(ctx context.Context, id int64, token string) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodPost, "/api/accounts/"+itoa64(id)+"/setup-link/email", map[string]any{"token": token})
	}

	if resp := mail(as(t, owner, false, false), added.Account.ID, token); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}
	if resp := mail(ctx, 9999, token); resp.Code != http.StatusNotFound {
		t.Errorf("no such account: %d, want 404", resp.Code)
	}
	if resp := mail(ctx, added.Account.ID, "not-the-link"); resp.Code != http.StatusConflict {
		t.Errorf("a token that is not the account's link: %d, want 409", resp.Code)
	}
	// Someone else's link is not this account's link.
	if resp := mail(ctx, owner.ID, token); resp.Code != http.StatusConflict {
		t.Errorf("another account's link: %d, want 409", resp.Code)
	}
	if len(m.sent) != 0 {
		t.Fatalf("refused requests sent mail: %+v", m.sent)
	}

	if resp := mail(ctx, added.Account.ID, token); resp.Code != http.StatusNoContent {
		t.Fatalf("mail the link: %d %s", resp.Code, resp.Body)
	}

	if len(m.sent) != 1 || len(m.sent[0].to) != 1 || m.sent[0].to[0] != "alice@example.com" {
		t.Fatalf("mail: %+v, want one to alice@example.com", m.sent)
	}
	if !strings.Contains(m.sent[0].body, added.SetupURL) {
		t.Errorf("the mail does not hold the link:\n%s", m.sent[0].body)
	}
	if !strings.Contains(m.sent[0].body, "works once") {
		t.Errorf("the mail does not say the link works once:\n%s", m.sent[0].body)
	}

	// The link still works after it was mailed: mailing spends nothing.
	if u, err := st.SetupTokenUser(t.Context(), auth.SetupTokenHash(token), time.Now()); err != nil || u.ID != added.Account.ID {
		t.Errorf("the link after mailing: %v %v", u.ID, err)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	found := false
	for _, e := range entries {
		if e.Action == "account.setup_link_mailed" {
			found = true
			if strings.Contains(string(e.After), token) || strings.Contains(string(e.Before), token) {
				t.Error("the audit entry holds the setup token")
			}
		}
	}
	if !found {
		t.Error("mailing the link is not in the audit log")
	}

	// A replaced link is not mailed.
	fresh := api.DoCtx(ctx, http.MethodPost, "/api/accounts/"+itoa64(added.Account.ID)+"/setup-link")
	if fresh.Code != http.StatusOK {
		t.Fatalf("new setup link: %d %s", fresh.Code, fresh.Body)
	}
	if resp := mail(ctx, added.Account.ID, token); resp.Code != http.StatusConflict {
		t.Errorf("the replaced link: %d, want 409", resp.Code)
	}
	if len(m.sent) != 1 {
		t.Errorf("%d mails, want still 1", len(m.sent))
	}
}

func TestMailSetupLinkRules(t *testing.T) {
	// Without a mail server there is nothing to send with.
	off, st := memberAPI(t, fixedClient{}, "active")
	owner := localAdmin(t, st, "246813")
	added := addAlice(t, off, as(t, owner, true, false))
	resp := off.DoCtx(as(t, owner, true, false), http.MethodPost, "/api/accounts/"+itoa64(added.Account.ID)+"/setup-link/email",
		map[string]any{"token": setupToken(t, added.SetupURL)})
	if resp.Code != http.StatusConflict {
		t.Errorf("without a mail server: %d, want 409", resp.Code)
	}

	// The mail server refusing is an error the administrator sees.
	api, st2, m := mailAPI(t)
	owner2 := localAdmin(t, st2, "246813")
	ctx := as(t, owner2, true, false)
	added = addAlice(t, api, ctx)
	m.err = errors.New("relay said no")
	resp = api.DoCtx(ctx, http.MethodPost, "/api/accounts/"+itoa64(added.Account.ID)+"/setup-link/email",
		map[string]any{"token": setupToken(t, added.SetupURL)})
	if resp.Code != http.StatusBadGateway {
		t.Errorf("the mail server refusing: %d, want 502", resp.Code)
	}
	if strings.Contains(resp.Body.String(), setupToken(t, added.SetupURL)) {
		t.Error("the error answer holds the setup token")
	}
}
