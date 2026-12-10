package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/store"
)

// fakeIdP is a minimal OIDC provider: discovery, JWKS and a token endpoint
// that signs an ID token for whichever subject the test chose next.
type fakeIdP struct {
	srv *httptest.Server
	key *rsa.PrivateKey

	mu    sync.Mutex
	sub   string
	nonce string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	idp := &fakeIdP{key: key}
	mux := http.NewServeMux()
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)

	b64 := base64.RawURLEncoding.EncodeToString
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                idp.srv.URL,
			"authorization_endpoint":                idp.srv.URL + "/authorize",
			"token_endpoint":                        idp.srv.URL + "/token",
			"jwks_uri":                              idp.srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		idp.mu.Lock()
		sub, nonce := idp.sub, idp.nonce
		idp.mu.Unlock()

		now := time.Now().Unix()
		header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
		payload, _ := json.Marshal(map[string]any{
			"iss": idp.srv.URL, "sub": sub, "aud": "headboard", "exp": now + 300, "iat": now,
			"auth_time": now, "nonce": nonce, "email": sub + "@example.com", "name": sub,
		})
		signing := b64(header) + "." + b64(payload)
		sum := sha256.Sum256([]byte(signing))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at", "token_type": "Bearer", "expires_in": 300,
			"id_token": signing + "." + b64(sig),
		})
	})

	return idp
}

type noUsers struct{}

func (noUsers) ListUsers(context.Context) ([]types.User, error) { return nil, nil }

// oidcRig is a Headboard auth layer wired to the fake IdP, with a browser
// that keeps its session cookie between requests.
type oidcRig struct {
	t      *testing.T
	st     *store.Store
	a      *Auth
	idp    *fakeIdP
	h      http.Handler
	cookie *http.Cookie
}

func newOIDCRig(t *testing.T) *oidcRig {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	idp := newFakeIdP(t)
	a := New(Config{}, st)
	if err := a.EnableOIDC(t.Context(), OIDCConfig{Issuer: idp.srv.URL, ClientID: "headboard", RedirectURL: "http://headboard.example/auth/callback"}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	a.Routes(mux, noUsers{}, slog.Default())
	mux.HandleFunc("GET /who", func(w http.ResponseWriter, r *http.Request) {
		u, _ := a.CurrentUser(r.Context())
		_ = json.NewEncoder(w).Encode(map[string]any{"id": u.ID, "reauthAt": a.sessionTime(r.Context(), sessionKeyReauthAt).Unix()})
	})

	return &oidcRig{t: t, st: st, a: a, idp: idp, h: a.Sessions().LoadAndSave(mux)}
}

func (r *oidcRig) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "203.0.113.5:4000"
	if r.cookie != nil {
		req.AddCookie(r.cookie)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)

	for _, c := range w.Result().Cookies() {
		if c.Name == "headboard_session" {
			r.cookie = c
		}
	}

	return w
}

// signIn runs one round trip through the provider, which answers as sub.
// start is /auth/oidc with its query. It returns the callback's redirect.
func (r *oidcRig) signIn(start, sub string) string {
	r.t.Helper()

	w := r.get(start)
	if w.Code != http.StatusSeeOther {
		r.t.Fatalf("%s: %d %s", start, w.Code, w.Body)
	}
	authURL, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		r.t.Fatal(err)
	}

	r.idp.mu.Lock()
	r.idp.sub, r.idp.nonce = sub, authURL.Query().Get("nonce")
	r.idp.mu.Unlock()

	cb := r.get("/auth/callback?code=c&state=" + url.QueryEscape(authURL.Query().Get("state")))
	if cb.Code != http.StatusSeeOther {
		r.t.Fatalf("callback: %d %s", cb.Code, cb.Body)
	}

	return cb.Header().Get("Location")
}

func (r *oidcRig) who() (id, reauthAt int64) {
	r.t.Helper()

	var got struct{ ID, ReauthAt int64 }
	if err := json.Unmarshal(r.get("/who").Body.Bytes(), &got); err != nil {
		r.t.Fatal(err)
	}

	return got.ID, got.ReauthAt
}

func (r *oidcRig) mismatchRows() int {
	r.t.Helper()

	rows, err := r.st.ListAudit(r.t.Context(), store.AuditFilter{Action: "auth.reauth_mismatch"})
	if err != nil {
		r.t.Fatal(err)
	}

	return len(rows)
}

const reauthStart = "/auth/oidc?reauth=1&return_to=" + "%2Faccount%3Ftab%3Dsecurity"

func TestReauthAsTheSameIdentityConfirms(t *testing.T) {
	rig := newOIDCRig(t)
	rig.signIn("/auth/oidc", "alice")
	alice, _ := rig.who()

	if to := rig.signIn(reauthStart, "alice"); to != "/account?tab=security" {
		t.Fatalf("redirect = %q", to)
	}

	id, reauthAt := rig.who()
	if id != alice || reauthAt <= 0 {
		t.Fatalf("after a matching re-auth: id %d (want %d), reauthAt %d", id, alice, reauthAt)
	}
	if n := rig.mismatchRows(); n != 0 {
		t.Fatalf("%d mismatch rows for a matching re-auth", n)
	}
}

func TestReauthAsAnotherExistingAccountIsRefused(t *testing.T) {
	rig := newOIDCRig(t)

	// bob signs in once so that his account exists, then alice signs in.
	rig.signIn("/auth/oidc", "bob")
	bob, _ := rig.who()
	rig.cookie = nil
	rig.signIn("/auth/oidc", "alice")
	alice, _ := rig.who()
	if alice == bob {
		t.Fatal("alice and bob share an account")
	}
	before, _ := rig.st.UserByOIDC(t.Context(), rig.idp.srv.URL, "bob")

	to := rig.signIn(reauthStart, "bob")
	if to != "/account?reauth=mismatch&tab=security" {
		t.Fatalf("redirect = %q", to)
	}

	id, reauthAt := rig.who()
	if id != alice {
		t.Fatalf("session switched to account %d, want alice %d", id, alice)
	}
	if reauthAt > 0 {
		t.Fatalf("a refused re-auth set reauthAt %d", reauthAt)
	}
	if n := rig.mismatchRows(); n != 1 {
		t.Fatalf("%d mismatch audit rows, want 1", n)
	}

	// bob's account was not touched by the refused sign-in.
	after, err := rig.st.UserByOIDC(t.Context(), rig.idp.srv.URL, "bob")
	if err != nil || !sameTime(before.LastLoginAt, after.LastLoginAt) {
		t.Fatalf("bob's account changed: err %v, last login %v -> %v", err, before.LastLoginAt, after.LastLoginAt)
	}
}

func TestReauthAsABrandNewIdentityCreatesNoAccount(t *testing.T) {
	rig := newOIDCRig(t)
	rig.signIn("/auth/oidc", "alice")
	alice, _ := rig.who()

	before, err := rig.st.CountUsers(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if to := rig.signIn("/auth/oidc?reauth=1&return_to=%2F", "mallory"); to != "/?reauth=mismatch" {
		t.Fatalf("redirect = %q", to)
	}

	if id, _ := rig.who(); id != alice {
		t.Fatalf("session switched to account %d, want alice %d", id, alice)
	}
	if _, err := rig.st.UserByOIDC(t.Context(), rig.idp.srv.URL, "mallory"); err == nil {
		t.Fatal("the refused identity got an account")
	}
	if after, _ := rig.st.CountUsers(t.Context()); after != before {
		t.Fatalf("accounts %d -> %d", before, after)
	}
	if n := rig.mismatchRows(); n != 1 {
		t.Fatalf("%d mismatch audit rows, want 1", n)
	}
}

func TestReauthMismatchReturn(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "/?reauth=mismatch",
		"/":                     "/?reauth=mismatch",
		"/account?tab=security": "/account?reauth=mismatch&tab=security",
		"/devices?reauth=1&x=2": "/devices?reauth=mismatch&x=2",
	} {
		if got := reauthMismatchReturn(in); got != want {
			t.Errorf("reauthMismatchReturn(%q) = %q, want %q", in, got, want)
		}
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Equal(*b)
}
