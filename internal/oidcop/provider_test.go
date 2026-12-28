package oidcop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/jemang/headboard/internal/store"
)

const (
	testClient   = "headscale"
	testSecret   = "0123456789abcdef0123456789abcdef"
	testRedirect = "https://hs.example.com/oidc/callback"
)

type memAccounts struct {
	mu sync.Mutex
	m  map[int64]Account
}

func (a *memAccounts) Account(_ context.Context, id int64) (Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	acc, ok := a.m[id]
	if !ok {
		return Account{}, errors.New("no such account")
	}

	return acc, nil
}

func (a *memAccounts) set(acc Account) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.m[acc.ID] = acc
}

// fakeSession is the browser's sign-in state: zero means anonymous.
type fakeSession struct {
	id    int64
	since time.Time
}

func (s *fakeSession) Current(*http.Request) (int64, time.Time, bool) {
	return s.id, s.since, s.id != 0
}

type memKeys struct {
	mu   sync.Mutex
	keys []store.OIDCKey
}

func (k *memKeys) OIDCKeys(context.Context) ([]store.OIDCKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	// Newest first, as the store returns them.
	out := make([]store.OIDCKey, len(k.keys))
	for i, key := range k.keys {
		out[len(k.keys)-1-i] = key
	}

	return out, nil
}

func (k *memKeys) AddOIDCKey(_ context.Context, key store.OIDCKey) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.keys = append(k.keys, key)

	return nil
}

type rig struct {
	t        *testing.T
	srv      *httptest.Server
	p        *Provider
	issuer   string
	accounts *memAccounts
	session  *fakeSession
	keys     *memKeys
	skew     time.Duration
	rp       *oidc.Provider
	oauth    oauth2.Config
	browser  *http.Client
}

// newRig serves a provider under prefix ("" or "/manage") and prepares the
// client Headscale uses: go-oidc discovery plus an oauth2 config.
func newRig(t *testing.T, prefix string) *rig {
	t.Helper()

	r := &rig{
		t:        t,
		accounts: &memAccounts{m: map[int64]Account{}},
		session:  &fakeSession{},
		keys:     &memKeys{},
	}
	r.accounts.set(Account{ID: 7, Username: "alice", Name: "Alice Tan", Email: "alice@example.com", Active: true})

	mux := http.NewServeMux()
	var handler http.Handler = mux
	if prefix != "" {
		handler = http.StripPrefix(prefix, mux)
	}
	r.srv = httptest.NewServer(handler)
	t.Cleanup(r.srv.Close)

	r.issuer = r.srv.URL + prefix + "/oidc"
	r.p = r.build(testSecret)
	r.p.Routes(mux)

	// A browser that reports redirects and does not follow them.
	r.browser = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	rp, err := oidc.NewProvider(t.Context(), r.issuer)
	if err != nil {
		t.Fatalf("discovery: %v", err)
	}
	r.rp = rp
	r.oauth = oauth2.Config{
		ClientID: testClient, ClientSecret: testSecret, Endpoint: rp.Endpoint(),
		RedirectURL: testRedirect, Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
	}

	return r
}

func (r *rig) build(secret string) *Provider {
	r.t.Helper()

	p, err := New(Config{
		Issuer: r.issuer, ClientID: testClient, ClientSecret: secret, RedirectURI: testRedirect,
		LoginURL: "/login", LogoutURL: "/auth/logout", Now: func() time.Time { return time.Now().Add(r.skew) },
	}, r.accounts, r.session, r.keys, slog.Default())
	if err != nil {
		r.t.Fatalf("New: %v", err)
	}

	return p
}

// authorize sends the browser to the authorization endpoint and returns the
// response without following it.
func (r *rig) authorize(rawURL string) *http.Response {
	r.t.Helper()

	resp, err := r.browser.Get(rawURL)
	if err != nil {
		r.t.Fatalf("authorize: %v", err)
	}
	t := r.t
	t.Cleanup(func() { _ = resp.Body.Close() })

	return resp
}

// authURL is the request Headscale builds: state, nonce and an S256 challenge.
func (r *rig) authURL(verifier string) string {
	return r.oauth.AuthCodeURL("state-123", oidc.Nonce("nonce-456"), oauth2.S256ChallengeOption(verifier))
}

// code signs account 7 in and returns a fresh authorization code.
func (r *rig) code(verifier string) string {
	r.t.Helper()

	r.session.id = 7
	resp := r.authorize(r.authURL(verifier))
	loc := location(r.t, resp)
	if got := loc.Query().Get("code"); got != "" {
		return got
	}
	r.t.Fatalf("no code: %d %s", resp.StatusCode, loc)

	return ""
}

func location(t *testing.T, resp *http.Response) *url.URL {
	t.Helper()

	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("Location: %v", err)
	}

	return loc
}

// token posts to the token endpoint by hand, for the refusals.
func (r *rig) token(form url.Values, basic bool, secret string) (int, map[string]any, http.Header) {
	r.t.Helper()

	if !basic {
		form.Set("client_id", testClient)
		form.Set("client_secret", secret)
	}
	req, _ := http.NewRequest(http.MethodPost, r.rp.Endpoint().TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic {
		req.SetBasicAuth(url.QueryEscape(testClient), url.QueryEscape(secret))
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("token: %v", err)
	}
	defer resp.Body.Close()

	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)

	return resp.StatusCode, body, resp.Header
}

func exchangeForm(code, verifier string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {testRedirect}, "code_verifier": {verifier},
	}
}

func wantTokenError(t *testing.T, label string, status int, body map[string]any, wantStatus int, wantCode string) {
	t.Helper()

	if status != wantStatus || body["error"] != wantCode {
		t.Errorf("%s: %d %v, want %d %s", label, status, body, wantStatus, wantCode)
	}
	if _, leaked := body["id_token"]; leaked {
		t.Errorf("%s: a refused request got an id_token", label)
	}
}

// signIn runs the whole flow the way Headscale does and returns what it gets.
func (r *rig) signIn() (*oidc.IDToken, *oauth2.Token) {
	r.t.Helper()

	verifier := oauth2.GenerateVerifier()
	code := r.code(verifier)

	tok, err := r.oauth.Exchange(r.t.Context(), code, oauth2.VerifierOption(verifier))
	if err != nil {
		r.t.Fatalf("exchange: %v", err)
	}

	raw, _ := tok.Extra("id_token").(string)
	idToken, err := r.rp.Verifier(&oidc.Config{ClientID: testClient}).Verify(r.t.Context(), raw)
	if err != nil {
		r.t.Fatalf("verifying the id token: %v", err)
	}

	return idToken, tok
}

func TestHeadscaleStyleClientSignsIn(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7
	r.session.since = time.Now().Add(-time.Minute).Truncate(time.Second)

	verifier := oauth2.GenerateVerifier()
	resp := r.authorize(r.authURL(verifier))
	loc := location(t, resp)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc.String(), testRedirect+"?") {
		t.Fatalf("authorize: %d %s, want a redirect to the callback", resp.StatusCode, loc)
	}
	if loc.Query().Get("state") != "state-123" || loc.Query().Get("code") == "" {
		t.Fatalf("callback = %s, want the same state and a code", loc)
	}

	tok, err := r.oauth.Exchange(t.Context(), loc.Query().Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}

	raw, _ := tok.Extra("id_token").(string)
	idToken, err := r.rp.Verifier(&oidc.Config{ClientID: testClient}).Verify(t.Context(), raw)
	if err != nil {
		t.Fatalf("verifying the id token: %v", err)
	}

	var c struct {
		Sub           string `json:"sub"`
		Username      string `json:"preferred_username"`
		Name          string `json:"name"`
		Email         string `json:"email"`
		EmailVerified *bool  `json:"email_verified"`
		Nonce         string `json:"nonce"`
		AuthTime      int64  `json:"auth_time"`
		Exp           int64  `json:"exp"`
		Iat           int64  `json:"iat"`
	}
	if err := idToken.Claims(&c); err != nil {
		t.Fatal(err)
	}
	if c.Sub != "7" || c.Username != "alice" || c.Name != "Alice Tan" || c.Email != "alice@example.com" {
		t.Errorf("claims = %+v", c)
	}
	if c.EmailVerified == nil || *c.EmailVerified {
		t.Errorf("email_verified = %v, want false: Headboard never verifies an address", c.EmailVerified)
	}
	if c.Nonce != "nonce-456" || c.Exp-c.Iat != 300 || c.AuthTime != r.session.since.Unix() {
		t.Errorf("nonce=%q lifetime=%d auth_time=%d", c.Nonce, c.Exp-c.Iat, c.AuthTime)
	}
	if idToken.Issuer != r.issuer {
		t.Errorf("iss = %q, want %q", idToken.Issuer, r.issuer)
	}

	info, err := r.rp.UserInfo(t.Context(), oauth2.StaticTokenSource(tok))
	if err != nil {
		t.Fatalf("userinfo: %v", err)
	}
	if info.Subject != "7" || info.Email != "alice@example.com" || info.EmailVerified {
		t.Errorf("userinfo = %+v", info)
	}
}

func TestProviderWorksUnderABasePath(t *testing.T) {
	r := newRig(t, "/manage")

	var doc map[string]any
	resp, err := http.Get(r.issuer + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_ = json.NewDecoder(resp.Body).Decode(&doc)

	for _, k := range []string{"issuer", "authorization_endpoint", "token_endpoint", "userinfo_endpoint", "jwks_uri"} {
		if v, _ := doc[k].(string); !strings.HasPrefix(v, r.issuer) {
			t.Errorf("%s = %q, want it under %s", k, v, r.issuer)
		}
	}

	idToken, _ := r.signIn()
	if idToken.Issuer != r.issuer || !strings.HasSuffix(r.issuer, "/manage/oidc") {
		t.Errorf("iss = %q, want %q", idToken.Issuer, r.issuer)
	}
}

func TestDiscoveryListsOnlyWhatIsSupported(t *testing.T) {
	r := newRig(t, "")

	resp, err := http.Get(r.issuer + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var doc map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&doc)

	want := map[string][]string{
		"response_types_supported":              {"code"},
		"grant_types_supported":                 {"authorization_code"},
		"code_challenge_methods_supported":      {"S256"},
		"id_token_signing_alg_values_supported": {"RS256"},
		"token_endpoint_auth_methods_supported": {"client_secret_basic", "client_secret_post"},
		"subject_types_supported":               {"public"},
		"scopes_supported":                      {"openid", "profile", "email"},
	}
	for k, w := range want {
		got, _ := json.Marshal(doc[k])
		exp, _ := json.Marshal(w)
		if string(got) != string(exp) {
			t.Errorf("%s = %s, want %s", k, got, exp)
		}
	}
}

func TestAuthorizeRefusesUnknownRedirectWithoutRedirecting(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7

	for _, bad := range []string{
		"https://evil.example.com/oidc/callback",
		testRedirect + "/extra",
		testRedirect + "?x=1",
		"https://hs.example.com/oidc/callback/",
		"",
	} {
		u, _ := url.Parse(r.authURL(oauth2.GenerateVerifier()))
		q := u.Query()
		q.Set("redirect_uri", bad)
		u.RawQuery = q.Encode()

		resp := r.authorize(u.String())
		if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
			t.Errorf("redirect_uri %q: %d Location=%q, want 400 and no redirect", bad, resp.StatusCode, resp.Header.Get("Location"))
		}

		page, _ := io.ReadAll(resp.Body)
		if bad != "" && strings.Contains(string(page), bad) {
			t.Errorf("the error page echoes the redirect_uri %q", bad)
		}
	}
}

func TestAuthorizeRefusesUnknownClient(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7

	u, _ := url.Parse(r.authURL(oauth2.GenerateVerifier()))
	q := u.Query()
	q.Set("client_id", "someone-else")
	u.RawQuery = q.Encode()

	resp := r.authorize(u.String())
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
		t.Errorf("unknown client: %d Location=%q, want 400 and no redirect", resp.StatusCode, resp.Header.Get("Location"))
	}

	page, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(page), "<form") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "form-action 'none'") {
		t.Errorf("a page that is not about the signed-in account offers a form: %s", page)
	}
}

// refused changes one parameter of a good request and expects the browser
// sent back to the callback with an error, the state, and no code.
func (r *rig) refused(label string, change func(url.Values), wantError string) {
	r.t.Helper()

	u, _ := url.Parse(r.authURL(oauth2.GenerateVerifier()))
	q := u.Query()
	change(q)
	u.RawQuery = q.Encode()

	resp := r.authorize(u.String())
	loc := location(r.t, resp)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc.String(), testRedirect+"?") {
		r.t.Errorf("%s: %d %s, want a redirect to the callback", label, resp.StatusCode, loc)

		return
	}
	if got := loc.Query().Get("error"); got != wantError {
		r.t.Errorf("%s: error = %q, want %q", label, got, wantError)
	}
	if loc.Query().Get("code") != "" {
		r.t.Errorf("%s: a refused request got a code", label)
	}
	if loc.Query().Get("state") != "state-123" {
		r.t.Errorf("%s: state = %q, want it returned", label, loc.Query().Get("state"))
	}
}

func TestAuthorizeNeedsPKCE(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7

	r.refused("no challenge", func(q url.Values) { q.Del("code_challenge"); q.Del("code_challenge_method") }, "invalid_request")
	r.refused("plain method", func(q url.Values) { q.Set("code_challenge_method", "plain") }, "invalid_request")
	r.refused("no method", func(q url.Values) { q.Del("code_challenge_method") }, "invalid_request")
	r.refused("a challenge that is not a SHA-256", func(q url.Values) { q.Set("code_challenge", "short") }, "invalid_request")
}

func TestAuthorizeRefusesWhatItDoesNotSupport(t *testing.T) {
	r := newRig(t, "")

	// Signed in or not: none of these may reach the sign-in page or a code.
	for _, id := range []int64{0, 7} {
		r.session.id = id

		r.refused("implicit flow", func(q url.Values) { q.Set("response_type", "token") }, "unsupported_response_type")
		r.refused("hybrid flow", func(q url.Values) { q.Set("response_type", "code id_token") }, "unsupported_response_type")
		r.refused("no openid scope", func(q url.Values) { q.Set("scope", "profile email") }, "invalid_scope")
		r.refused("prompt=login", func(q url.Values) { q.Set("prompt", "login") }, "invalid_request")
		r.refused("prompt=none", func(q url.Values) { q.Set("prompt", "none") }, "invalid_request")
		r.refused("max_age", func(q url.Values) { q.Set("max_age", "0") }, "invalid_request")
		r.refused("request object", func(q url.Values) { q.Set("request", "eyJ") }, "request_not_supported")
		r.refused("a repeated parameter", func(q url.Values) { q.Add("scope", "openid") }, "invalid_request")
	}
}

func TestAuthorizeSendsAnonymousToLogin(t *testing.T) {
	r := newRig(t, "")

	raw := r.authURL(oauth2.GenerateVerifier())
	u, _ := url.Parse(raw)

	resp := r.authorize(raw)
	want := "/login?return_to=" + url.QueryEscape("/oidc/authorize?"+u.RawQuery)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != want {
		t.Errorf("anonymous: %d\n got %s\nwant %s", resp.StatusCode, resp.Header.Get("Location"), want)
	}
}

func TestAuthorizeDeniesInactiveAccount(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7
	r.accounts.set(Account{ID: 7, Username: "alice", Email: "alice@example.com", Active: false})

	r.refused("inactive account", func(url.Values) {}, "access_denied")
}

func TestAuthorizeExplainsMissingUsername(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7
	r.accounts.set(Account{ID: 7, Email: "alice@example.com", Active: true})

	resp := r.authorize(r.authURL(oauth2.GenerateVerifier()))
	page, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusConflict || resp.Header.Get("Location") != "" {
		t.Fatalf("no username: %d Location=%q, want 409 and no redirect", resp.StatusCode, resp.Header.Get("Location"))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script") {
		t.Errorf("error page policy = %q, want nothing but its own styles", csp)
	}
	if !strings.Contains(string(page), "administrator") {
		t.Errorf("the page does not say who can fix it: %s", page)
	}
	if strings.Contains(string(page), "state-123") || strings.Contains(string(page), "nonce-456") {
		t.Error("the error page echoes a request value")
	}
}

// Someone signed in with the wrong account must be able to leave it from this
// page: it is the only one they see, and it sends them nowhere.
func TestMissingUsernamePageNamesTheAccountAndOffersSignOut(t *testing.T) {
	r := newRig(t, "")
	r.session.id = 7
	r.accounts.set(Account{ID: 7, Email: "al&ice@example.com", Active: true})

	resp := r.authorize(r.authURL(oauth2.GenerateVerifier()))
	body, _ := io.ReadAll(resp.Body)
	page := string(body)

	if !strings.Contains(page, "Signed in as al&amp;ice@example.com") {
		t.Errorf("the page does not name the signed-in account, escaped: %s", page)
	}
	if !strings.Contains(page, `<form method="post" action="/auth/logout">`) || !strings.Contains(page, "Sign out") {
		t.Errorf("the page has no sign-out form: %s", page)
	}

	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self'") || !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script") {
		t.Errorf("policy = %q, want the sign-out form allowed and nothing else added", csp)
	}
}

func TestCodeIsSingleUse(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()
	code := r.code(verifier)

	if status, body, _ := r.token(exchangeForm(code, verifier), true, testSecret); status != http.StatusOK || body["id_token"] == nil {
		t.Fatalf("first exchange: %d %v", status, body)
	}

	status, body, _ := r.token(exchangeForm(code, verifier), true, testSecret)
	wantTokenError(t, "second exchange", status, body, http.StatusBadRequest, "invalid_grant")
}

func TestCodeExpiresAfterSixtySeconds(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()
	code := r.code(verifier)

	r.skew = 61 * time.Second
	status, body, _ := r.token(exchangeForm(code, verifier), true, testSecret)
	wantTokenError(t, "after 61 s", status, body, http.StatusBadRequest, "invalid_grant")
}

func TestTokenRefusesWrongVerifier(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()
	code := r.code(verifier)

	status, body, _ := r.token(exchangeForm(code, oauth2.GenerateVerifier()), true, testSecret)
	wantTokenError(t, "another verifier", status, body, http.StatusBadRequest, "invalid_grant")

	// The code is spent by the failed attempt, so the right verifier is too late.
	status, body, _ = r.token(exchangeForm(code, verifier), true, testSecret)
	wantTokenError(t, "the right verifier afterwards", status, body, http.StatusBadRequest, "invalid_grant")

	missing := exchangeForm(r.code(verifier), verifier)
	missing.Del("code_verifier")
	status, body, _ = r.token(missing, true, testSecret)
	wantTokenError(t, "no verifier", status, body, http.StatusBadRequest, "invalid_grant")
}

func TestTokenRefusesWrongSecret(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()

	for _, basic := range []bool{true, false} {
		code := r.code(verifier)

		status, body, header := r.token(exchangeForm(code, verifier), basic, "wrong-secret-wrong-secret-wrong-00")
		wantTokenError(t, "wrong secret", status, body, http.StatusUnauthorized, "invalid_client")
		if basic && !strings.HasPrefix(header.Get("WWW-Authenticate"), "Basic") {
			t.Errorf("WWW-Authenticate = %q, want a Basic challenge", header.Get("WWW-Authenticate"))
		}

		// A caller who is not the client must not be able to burn the code.
		if status, body, _ := r.token(exchangeForm(code, verifier), basic, testSecret); status != http.StatusOK {
			t.Errorf("the real client afterwards: %d %v, want 200", status, body)
		}
	}

	status, body, _ := r.token(exchangeForm(r.code(verifier), verifier), true, "")
	wantTokenError(t, "no secret", status, body, http.StatusUnauthorized, "invalid_client")
}

func TestTokenRefusesOtherRedirectURI(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()

	form := exchangeForm(r.code(verifier), verifier)
	form.Set("redirect_uri", "https://evil.example.com/oidc/callback")
	status, body, _ := r.token(form, true, testSecret)
	wantTokenError(t, "another redirect_uri", status, body, http.StatusBadRequest, "invalid_grant")
}

func TestTokenRefusesAccountMadeInactive(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()
	code := r.code(verifier)

	r.accounts.set(Account{ID: 7, Username: "alice", Email: "alice@example.com", Active: false})

	status, body, _ := r.token(exchangeForm(code, verifier), true, testSecret)
	wantTokenError(t, "account rejected after the code", status, body, http.StatusBadRequest, "invalid_grant")
}

func TestTokenRefusesOtherGrants(t *testing.T) {
	r := newRig(t, "")

	for _, grant := range []string{"refresh_token", "client_credentials", "password", ""} {
		status, body, _ := r.token(url.Values{"grant_type": {grant}}, true, testSecret)
		wantTokenError(t, "grant "+grant, status, body, http.StatusBadRequest, "unsupported_grant_type")
	}

	resp, err := http.Get(r.rp.Endpoint().TokenURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET on the token endpoint: %d, want 405", resp.StatusCode)
	}
}

func (r *rig) userinfo(bearer string) *http.Response {
	r.t.Helper()

	req, _ := http.NewRequest(http.MethodGet, r.issuer+"/userinfo", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	t := r.t
	t.Cleanup(func() { _ = resp.Body.Close() })

	return resp
}

func TestUserinfoRefusesUnknownOrExpiredToken(t *testing.T) {
	r := newRig(t, "")
	_, tok := r.signIn()

	for _, bearer := range []string{"", "not-a-token"} {
		resp := r.userinfo(bearer)
		if resp.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("bearer %q: %d %q, want 401 with a Bearer challenge", bearer, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
	}

	if resp := r.userinfo(tok.AccessToken); resp.StatusCode != http.StatusOK {
		t.Fatalf("a live token: %d", resp.StatusCode)
	}

	r.skew = 301 * time.Second
	if resp := r.userinfo(tok.AccessToken); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("after 301 s: %d, want 401", resp.StatusCode)
	}
}

func TestUserinfoRefusesAccountMadeInactive(t *testing.T) {
	r := newRig(t, "")
	_, tok := r.signIn()

	r.accounts.set(Account{ID: 7, Username: "alice", Email: "alice@example.com", Active: false})

	if resp := r.userinfo(tok.AccessToken); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("account rejected after the token: %d, want 401", resp.StatusCode)
	}
}

func TestAccessTokenIsNotAnIDToken(t *testing.T) {
	r := newRig(t, "")
	_, tok := r.signIn()

	raw, _ := tok.Extra("id_token").(string)
	if resp := r.userinfo(raw); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("an id token used as a bearer: %d, want 401", resp.StatusCode)
	}
	if tok.AccessToken == raw || strings.Count(tok.AccessToken, ".") == 2 {
		t.Errorf("the access token looks like a JWT: %q", tok.AccessToken)
	}
}

func TestFirstUseCreatesOneKey(t *testing.T) {
	r := newRig(t, "")
	r.signIn()
	r.signIn()

	if n := len(r.keys.keys); n != 1 {
		t.Fatalf("keys in the store = %d, want 1", n)
	}

	// Another provider on the same store, as after a restart, signs with it.
	again := r.build(testSecret)
	keys, err := again.signingKeys(t.Context())
	if err != nil || len(keys) != 1 || keys[0].kid != r.keys.keys[0].KID || len(r.keys.keys) != 1 {
		t.Errorf("after a restart: %d keys, %v, store holds %d, want the same one", len(keys), err, len(r.keys.keys))
	}
}

func TestKeyIsSealedInTheStore(t *testing.T) {
	r := newRig(t, "")
	r.signIn()

	sealed := r.keys.keys[0].Sealed
	if strings.Contains(sealed, "PRIVATE KEY") || strings.Contains(sealed, "BEGIN") {
		t.Fatalf("the stored key is readable: %.40s", sealed)
	}
	if _, err := openKey(sealKeyFor("another-secret-another-secret-0000"), sealed); err == nil {
		t.Fatal("the stored key opens under another secret")
	}

	// A provider with another client secret cannot use it and makes its own.
	other := r.build("another-secret-another-secret-0000")
	keys, err := other.signingKeys(t.Context())
	if err != nil || len(keys) != 1 || keys[0].kid == r.keys.keys[0].KID {
		t.Errorf("under another secret: %d keys, %v, want one new key", len(keys), err)
	}
	if n := len(r.keys.keys); n != 2 {
		t.Errorf("keys in the store = %d, want 2", n)
	}
}

func TestRotatedKeyStillVerifiesOldTokens(t *testing.T) {
	r := newRig(t, "")
	_, before := r.signIn()
	oldRaw, _ := before.Extra("id_token").(string)

	fresh, err := NewSigningKey(testSecret, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	_ = r.keys.AddOIDCKey(t.Context(), fresh)

	_, after := r.signIn()
	newRaw, _ := after.Extra("id_token").(string)
	if kid(t, newRaw) != fresh.KID || kid(t, oldRaw) == fresh.KID {
		t.Errorf("kid before=%s after=%s, want the new key %s only afterwards", kid(t, oldRaw), kid(t, newRaw), fresh.KID)
	}

	resp, err := http.Get(r.issuer + "/jwks")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var set struct {
		Keys []map[string]any `json:"keys"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&set)
	if len(set.Keys) != 2 {
		t.Fatalf("published keys = %d, want 2", len(set.Keys))
	}
	for _, k := range set.Keys {
		for _, private := range []string{"d", "p", "q", "dp", "dq", "qi"} {
			if _, ok := k[private]; ok {
				t.Fatalf("the published key set holds the private part %q", private)
			}
		}
	}

	// A client that only now fetches the keys still accepts the earlier token.
	rp, err := oidc.NewProvider(t.Context(), r.issuer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rp.Verifier(&oidc.Config{ClientID: testClient}).Verify(t.Context(), oldRaw); err != nil {
		t.Errorf("the token signed before the rotation no longer verifies: %v", err)
	}
}

func kid(t *testing.T, rawJWT string) string {
	t.Helper()

	head, _, _ := strings.Cut(rawJWT, ".")
	raw, err := base64url(head)
	if err != nil {
		t.Fatal(err)
	}
	var h struct {
		KID string `json:"kid"`
		Alg string `json:"alg"`
	}
	_ = json.Unmarshal(raw, &h)
	if h.Alg != "RS256" {
		t.Errorf("alg = %q, want RS256", h.Alg)
	}

	return h.KID
}

func TestGrantTableIsCapped(t *testing.T) {
	now := time.Now()
	table := newTable(time.Minute, 10_000, func() time.Time { return now })

	var last string
	for i := range 10_001 {
		last = table.put(grant{accountID: int64(i)})
	}

	if n := table.len(); n > 10_000 {
		t.Errorf("table holds %d, want at most 10000", n)
	}
	if g, ok := table.take(last); !ok || g.accountID != 10_000 {
		t.Errorf("the newest code: %v %v, want it to redeem", g.accountID, ok)
	}
}

// One account asking for code after code must not cost anyone else theirs: it
// only replaces its own.
func TestOneAccountCannotPushOutAnothersCode(t *testing.T) {
	now := time.Now()
	table := newTable(time.Minute, 20, func() time.Time { return now })
	table.perAccount = maxCodesPerAccount

	victim := table.put(grant{accountID: 1})

	var mine []string
	for range 200 {
		mine = append(mine, table.put(grant{accountID: 2}))
	}

	if n := table.len(); n != 1+maxCodesPerAccount {
		t.Errorf("table holds %d, want the victim's code and %d of the other account's", n, maxCodesPerAccount)
	}
	if g, ok := table.take(victim); !ok || g.accountID != 1 {
		t.Errorf("the other person's code: %v %v, want it to redeem", g.accountID, ok)
	}
	if _, ok := table.take(mine[len(mine)-1]); !ok {
		t.Error("the account's newest code does not redeem")
	}
	if _, ok := table.take(mine[0]); ok {
		t.Error("the account's oldest code still redeems")
	}
}

func TestTokenResponsesAreNotCached(t *testing.T) {
	r := newRig(t, "")
	verifier := oauth2.GenerateVerifier()

	_, body, header := r.token(exchangeForm(r.code(verifier), verifier), true, testSecret)
	if header.Get("Cache-Control") != "no-store" {
		t.Errorf("token Cache-Control = %q, want no-store", header.Get("Cache-Control"))
	}

	access, _ := body["access_token"].(string)
	if resp := r.userinfo(access); resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("userinfo Cache-Control = %q, want no-store", resp.Header.Get("Cache-Control"))
	}
}

func TestNewRefusesAnIncompleteConfig(t *testing.T) {
	for _, cfg := range []Config{
		{ClientID: testClient, ClientSecret: testSecret, RedirectURI: testRedirect},
		{Issuer: "https://h.example.com/oidc", ClientSecret: testSecret, RedirectURI: testRedirect},
		{Issuer: "https://h.example.com/oidc", ClientID: testClient, RedirectURI: testRedirect},
		{Issuer: "https://h.example.com/oidc", ClientID: testClient, ClientSecret: testSecret},
	} {
		if _, err := New(cfg, &memAccounts{}, &fakeSession{}, &memKeys{}, slog.Default()); err == nil {
			t.Errorf("New accepted %+v", cfg)
		}
	}
}

func base64url(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
