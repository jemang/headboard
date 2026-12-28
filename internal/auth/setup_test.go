package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

const wantSetupGone = "This link has expired or was already used. Ask for a new one."

type setupRig struct {
	t      *testing.T
	st     *store.Store
	a      *Auth
	h      http.Handler
	member store.User
	token  string
}

func newSetupRig(t *testing.T) *setupRig {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	member, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", DisplayName: "Alice", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	token, hash, err := NewSetupToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.IssueSetupToken(t.Context(), member.ID, hash, time.Now().Add(SetupLinkTTL)); err != nil {
		t.Fatal(err)
	}

	a := New(Config{}, st)
	mux := http.NewServeMux()
	a.Routes(mux, nil, slog.Default())

	return &setupRig{t: t, st: st, a: a, h: a.Sessions().LoadAndSave(mux), member: member, token: token}
}

func (r *setupRig) post(path string, body any, addr string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r.t.Helper()

	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.RemoteAddr = addr + ":4000"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)

	return w
}

func detail(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()

	var body struct {
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	return body.Detail
}

func TestSetupTokenIsHashedAndUnguessable(t *testing.T) {
	token, hash, err := NewSetupToken()
	if err != nil {
		t.Fatal(err)
	}
	// 32 random bytes in unpadded base64url is 43 characters.
	if len(token) != 43 || hash == token || SetupTokenHash(token) != hash {
		t.Errorf("token=%q hash=%q", token, hash)
	}

	other, _, _ := NewSetupToken()
	if other == token {
		t.Error("two setup tokens were equal")
	}
}

func TestSetupPageShowsWhoItIsFor(t *testing.T) {
	r := newSetupRig(t)

	w := r.post("/auth/setup/lookup", map[string]string{"token": r.token}, "203.0.113.5")
	if w.Code != http.StatusOK {
		t.Fatalf("lookup: %d %s", w.Code, w.Body)
	}

	var body struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Email != "alice@example.com" || body.DisplayName != "Alice" {
		t.Errorf("body = %+v", body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestSetupRefusesUnknownOrSpentToken(t *testing.T) {
	r := newSetupRig(t)

	for _, path := range []string{"/auth/setup/lookup", "/auth/setup/complete"} {
		w := r.post(path, map[string]string{"token": "not-a-token", "password": "correct horse battery"}, "203.0.113.5")
		if w.Code != http.StatusNotFound || detail(t, w) != wantSetupGone {
			t.Errorf("%s: %d %q, want 404 and the expired-link message", path, w.Code, detail(t, w))
		}
	}

	if ok := r.post("/auth/setup/complete", map[string]string{"token": r.token, "password": "correct horse battery"}, "203.0.113.6"); ok.Code != http.StatusNoContent {
		t.Fatalf("complete: %d %s", ok.Code, ok.Body)
	}
	if w := r.post("/auth/setup/lookup", map[string]string{"token": r.token}, "203.0.113.7"); w.Code != http.StatusNotFound {
		t.Errorf("a spent link still looks up: %d", w.Code)
	}
}

func TestSetupSetsThePasswordAndSignsIn(t *testing.T) {
	r := newSetupRig(t)

	w := r.post("/auth/setup/complete", map[string]string{"token": r.token, "password": "correct horse battery"}, "203.0.113.5")
	if w.Code != http.StatusNoContent {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}

	// The cookie it set is a signed-in session for the member.
	var who store.User
	probe := r.a.Sessions().LoadAndSave(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		who, _ = r.a.CurrentUser(req.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	probe.ServeHTTP(httptest.NewRecorder(), req)
	if who.ID != r.member.ID {
		t.Errorf("signed in as account %d, want %d", who.ID, r.member.ID)
	}

	if in := r.post("/auth/login", map[string]string{"email": "alice@example.com", "password": "correct horse battery"}, "203.0.113.5"); in.Code != http.StatusNoContent {
		t.Errorf("the new password does not sign in: %d", in.Code)
	}

	entries, _ := r.st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	if len(entries) == 0 {
		t.Fatal("setting the password was not audited")
	}
	if len(entries) != 1 || entries[0].Action != "account.setup_complete" || entries[0].IP != "203.0.113.5" {
		t.Errorf("audit = %+v, want one account.setup_complete from the caller's address", entries)
	}
	if strings.Contains(string(entries[0].After), "horse") {
		t.Errorf("the audit entry holds the password: %s", entries[0].After)
	}
}

func TestSetupRefusesAShortPassword(t *testing.T) {
	r := newSetupRig(t)

	w := r.post("/auth/setup/complete", map[string]string{"token": r.token, "password": "elevenchars"}, "203.0.113.5")
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short password: %d, want 422", w.Code)
	}
	if look := r.post("/auth/setup/lookup", map[string]string{"token": r.token}, "203.0.113.5"); look.Code != http.StatusOK {
		t.Errorf("a refused password spent the link: %d", look.Code)
	}
}

func TestSetupLimitsWrongTokens(t *testing.T) {
	r := newSetupRig(t)

	for i := range 5 {
		if w := r.post("/auth/setup/lookup", map[string]string{"token": "wrong"}, "203.0.113.5"); w.Code != http.StatusNotFound {
			t.Fatalf("attempt %d: %d, want 404", i+1, w.Code)
		}
	}

	if w := r.post("/auth/setup/lookup", map[string]string{"token": "wrong"}, "203.0.113.5"); w.Code != http.StatusTooManyRequests {
		t.Errorf("sixth wrong token: %d, want 429", w.Code)
	}
	// Even the right token waits out the lock from that address.
	if w := r.post("/auth/setup/lookup", map[string]string{"token": r.token}, "203.0.113.5"); w.Code != http.StatusTooManyRequests {
		t.Errorf("right token while locked: %d, want 429", w.Code)
	}
	// Another address is not affected.
	if w := r.post("/auth/setup/lookup", map[string]string{"token": r.token}, "203.0.113.9"); w.Code != http.StatusOK {
		t.Errorf("another address: %d, want 200", w.Code)
	}
}

func TestSetupRenewsTheSessionToken(t *testing.T) {
	r := newSetupRig(t)

	// A session that exists before the setup, as an attacker would plant one.
	var planted *http.Cookie
	seed := r.a.Sessions().LoadAndSave(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		r.a.Sessions().Put(req.Context(), "seed", "x")
	}))
	sw := httptest.NewRecorder()
	seed.ServeHTTP(sw, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, c := range sw.Result().Cookies() {
		planted = c
	}
	if planted == nil {
		t.Fatal("no session cookie to plant")
	}

	w := r.post("/auth/setup/complete", map[string]string{"token": r.token, "password": "correct horse battery"}, "203.0.113.5", planted)
	if w.Code != http.StatusNoContent {
		t.Fatalf("complete: %d", w.Code)
	}

	for _, c := range w.Result().Cookies() {
		if c.Name == planted.Name && c.Value == planted.Value {
			t.Error("the session token was kept across the sign-in")
		}
	}
}

func TestSetupTwoSubmissionsOneWins(t *testing.T) {
	r := newSetupRig(t)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		wins int
	)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := r.post("/auth/setup/complete", map[string]string{"token": r.token, "password": "correct horse battery"}, "203.0.113."+string(rune('1'+i)))
			if w.Code == http.StatusNoContent {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if wins != 1 {
		t.Errorf("%d submissions of one link succeeded, want exactly 1", wins)
	}
}
