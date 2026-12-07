package auth

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/jemang/headboard/internal/auth/webauthntest"
	"github.com/jemang/headboard/internal/store"
)

const (
	testOrigin = "https://headboard.example.com"
	testRPID   = "headboard.example.com"
	testUA     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36"
)

type passkeyRig struct {
	t  *testing.T
	st *store.Store
	a  *Auth
	h  http.Handler
}

// newPasskeyRig is the auth routes plus a few test-only routes that call the
// registration functions the API calls, for whoever this session is.
func newPasskeyRig(t *testing.T, enable bool) *passkeyRig {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	a := New(Config{}, st)
	if enable {
		if err := a.EnablePasskeys(PasskeyConfig{RPID: testRPID, Origin: testOrigin}); err != nil {
			t.Fatal(err)
		}
	}

	mux := http.NewServeMux()
	a.Routes(mux, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	mux.HandleFunc("POST /test/as/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		u, err := st.UserByID(r.Context(), id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)

			return
		}
		if err := a.login(r.Context(), u); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("POST /test/register/begin", func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.CurrentUser(r.Context())
		if !ok {
			http.Error(w, "not signed in", http.StatusUnauthorized)

			return
		}
		options, err := a.BeginPasskeyRegistration(r.Context(), u)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}
		_, _ = w.Write(options)
	})
	mux.HandleFunc("POST /test/register/finish", func(w http.ResponseWriter, r *http.Request) {
		u, _ := a.CurrentUser(r.Context())
		body, _ := io.ReadAll(r.Body)
		pk, err := a.FinishPasskeyRegistration(r.Context(), u, "", r.UserAgent(), body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": pk.ID, "name": pk.Name})
	})
	mux.HandleFunc("POST /test/keep", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if err := a.KeepSignedIn(r.Context(), id); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	})
	// age the pending sign-in ceremony past its expiry
	mux.HandleFunc("POST /test/age", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := a.sessions.Get(r.Context(), sessionKeyPasskeyLogin).([]byte)
		var s webauthn.SessionData
		_ = json.Unmarshal(raw, &s)
		s.Expires = time.Now().Add(-time.Second)
		_ = a.putCeremony(r.Context(), sessionKeyPasskeyLogin, &s)
	})
	mux.HandleFunc("GET /test/whoami", func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.CurrentUser(r.Context())
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		_, _ = io.WriteString(w, u.Email)
	})

	return &passkeyRig{t: t, st: st, a: a, h: a.Sessions().LoadAndSave(mux)}
}

// browser keeps one session cookie, like one browser profile.
type browser struct {
	rig    *passkeyRig
	ip     string
	cookie *http.Cookie
}

func (r *passkeyRig) browser(ip string) *browser { return &browser{rig: r, ip: ip} }

func (b *browser) do(method, path string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(string(body)))
	req.RemoteAddr = b.ip + ":4000"
	req.Header.Set("User-Agent", testUA)
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	w := httptest.NewRecorder()
	b.rig.h.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		if c.Name == "headboard_session" {
			b.cookie = c
		}
	}

	return w
}

func (b *browser) signInAs(id int64) {
	b.rig.t.Helper()
	if w := b.do(http.MethodPost, "/test/as/"+strconv.FormatInt(id, 10), nil); w.Code != http.StatusOK {
		b.rig.t.Fatalf("sign in as %d: %d %s", id, w.Code, w.Body)
	}
}

func (b *browser) whoami() string {
	w := b.do(http.MethodGet, "/test/whoami", nil)
	if w.Code != http.StatusOK {
		return ""
	}

	return w.Body.String()
}

// register adds a passkey for whoever this browser is signed in as.
func (b *browser) register(key *webauthntest.Authenticator) *httptest.ResponseRecorder {
	b.rig.t.Helper()
	begin := b.do(http.MethodPost, "/test/register/begin", nil)
	if begin.Code != http.StatusOK {
		b.rig.t.Fatalf("register begin: %d %s", begin.Code, begin.Body)
	}
	answer, err := key.Register(begin.Body.Bytes())
	if err != nil {
		b.rig.t.Fatal(err)
	}

	return b.do(http.MethodPost, "/test/register/finish", answer)
}

// passkeyLogin runs the sign-in ceremony and returns the finish response.
func (b *browser) passkeyLogin(key *webauthntest.Authenticator) *httptest.ResponseRecorder {
	b.rig.t.Helper()
	begin := b.do(http.MethodPost, "/auth/passkey/login/begin", nil)
	if begin.Code != http.StatusOK {
		return begin
	}
	answer, err := key.Login(begin.Body.Bytes())
	if err != nil {
		b.rig.t.Fatal(err)
	}

	return b.do(http.MethodPost, "/auth/passkey/login/finish", answer)
}

func (r *passkeyRig) owner() store.User {
	r.t.Helper()
	hash, _ := HashPassword("correct horse battery")
	u, err := r.st.CreateLocalOwner(r.t.Context(), "alice@example.com", hash)
	if err != nil {
		r.t.Fatal(err)
	}

	return u
}

func (r *passkeyRig) lastFailure() map[string]string {
	r.t.Helper()
	entries, err := r.st.ListAudit(r.t.Context(), store.AuditFilter{Prefixes: []string{"auth.login_failed"}})
	if err != nil || len(entries) == 0 {
		r.t.Fatalf("no failed sign-in audited: %v", err)
	}
	var detail map[string]string
	_ = json.Unmarshal(entries[0].After, &detail)

	return detail
}

func TestPasskeyRegisterThenSignIn(t *testing.T) {
	rig := newPasskeyRig(t, true)
	alice := rig.owner()

	laptop := rig.browser("203.0.113.5")
	laptop.signInAs(alice.ID)
	key := webauthntest.New(testOrigin)
	key.BackupEligible, key.BackupState = true, true

	fin := laptop.register(key)
	if fin.Code != http.StatusOK || !strings.Contains(fin.Body.String(), "Passkey on Chrome, macOS") {
		t.Fatalf("register finish: %d %s", fin.Code, fin.Body)
	}

	// a new browser with no session signs in with the passkey alone
	phone := rig.browser("203.0.113.6")
	if w := phone.passkeyLogin(key); w.Code != http.StatusNoContent {
		t.Fatalf("passkey sign-in: %d %s", w.Code, w.Body)
	}
	if got := phone.whoami(); got != "alice@example.com" {
		t.Errorf("signed in as %q", got)
	}

	entries, _ := rig.st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"auth.login"}})
	if len(entries) == 0 || entries[0].Action != "auth.login" || !strings.Contains(string(entries[0].After), `"method":"passkey"`) {
		t.Errorf("sign-in not audited as a passkey: %+v", entries)
	}

	keys, _ := rig.st.ListPasskeys(t.Context(), alice.ID)
	if len(keys) != 1 || keys[0].LastUsedAt == nil || keys[0].LastUsedIP != "203.0.113.6" || keys[0].SignCount != 1 || !keys[0].BackupState {
		t.Errorf("passkey after use: %+v", keys)
	}
}

func TestPasskeySignInRefusals(t *testing.T) {
	for _, tt := range []struct {
		name   string
		break_ func(k *webauthntest.Authenticator)
		reason string
	}{
		{"wrong origin", func(k *webauthntest.Authenticator) { k.Origin = "https://evil.example.net" }, "verification failed"},
		{"wrong relying party", func(k *webauthntest.Authenticator) { k.RPID = "evil.example.net" }, "verification failed"},
		{"user not verified", func(k *webauthntest.Authenticator) { k.UserVerified = false }, "verification failed"},
		{"unknown credential", func(k *webauthntest.Authenticator) { k.CredentialID = []byte("not-a-registered-credential") }, "unknown credential"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rig := newPasskeyRig(t, true)
			alice := rig.owner()
			b := rig.browser("203.0.113.5")
			b.signInAs(alice.ID)
			key := webauthntest.New(testOrigin)
			if w := b.register(key); w.Code != http.StatusOK {
				t.Fatalf("register: %d %s", w.Code, w.Body)
			}

			tt.break_(key)
			other := rig.browser("203.0.113.9")
			w := other.passkeyLogin(key)
			if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), passkeyFailed) {
				t.Fatalf("got %d %s, want 401 with the generic message", w.Code, w.Body)
			}
			if other.whoami() != "" {
				t.Error("a refused passkey signed the browser in")
			}
			if got := rig.lastFailure()["reason"]; got != tt.reason {
				t.Errorf("audited reason %q, want %q", got, tt.reason)
			}
		})
	}
}

func TestPasskeyChallengeIsSingleUseAndExpires(t *testing.T) {
	rig := newPasskeyRig(t, true)
	alice := rig.owner()
	b := rig.browser("203.0.113.5")
	b.signInAs(alice.ID)
	key := webauthntest.New(testOrigin)
	b.register(key)

	other := rig.browser("203.0.113.9")
	begin := other.do(http.MethodPost, "/auth/passkey/login/begin", nil)
	answer, _ := key.Login(begin.Body.Bytes())
	if w := other.do(http.MethodPost, "/auth/passkey/login/finish", answer); w.Code != http.StatusNoContent {
		t.Fatalf("first use: %d %s", w.Code, w.Body)
	}
	if w := other.do(http.MethodPost, "/auth/passkey/login/finish", answer); w.Code != http.StatusUnauthorized {
		t.Errorf("replayed assertion: %d, want 401", w.Code)
	}
	if got := rig.lastFailure()["reason"]; got != "expired or reused challenge" {
		t.Errorf("replay reason %q", got)
	}

	late := rig.browser("203.0.113.10")
	begin = late.do(http.MethodPost, "/auth/passkey/login/begin", nil)
	answer, _ = key.Login(begin.Body.Bytes())
	late.do(http.MethodPost, "/test/age", nil)
	if w := late.do(http.MethodPost, "/auth/passkey/login/finish", answer); w.Code != http.StatusUnauthorized {
		t.Errorf("expired challenge: %d, want 401", w.Code)
	}
}

func TestPasskeySignCountRegressionIsACloneAndSyncedZeroIsFine(t *testing.T) {
	rig := newPasskeyRig(t, true)
	alice := rig.owner()
	b := rig.browser("203.0.113.5")
	b.signInAs(alice.ID)

	device := webauthntest.New(testOrigin)
	b.register(device)
	for range 2 {
		if w := rig.browser("203.0.113.6").passkeyLogin(device); w.Code != http.StatusNoContent {
			t.Fatalf("device sign-in: %d %s", w.Code, w.Body)
		}
	}

	device.Increment, device.SignCount = false, 1
	if w := rig.browser("203.0.113.7").passkeyLogin(device); w.Code != http.StatusUnauthorized {
		t.Fatalf("counter went back: %d, want 401", w.Code)
	}
	entries, _ := rig.st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"auth.login_failed"}})
	if len(entries) == 0 || !strings.Contains(string(entries[0].After), "possible cloned key") || entries[0].ActorUserID == nil || *entries[0].ActorUserID != alice.ID {
		t.Errorf("clone not audited against the account: %+v", entries)
	}

	synced := webauthntest.New(testOrigin)
	synced.Increment, synced.BackupEligible, synced.BackupState = false, true, true
	b.register(synced)
	for range 3 {
		if w := rig.browser("203.0.113.8").passkeyLogin(synced); w.Code != http.StatusNoContent {
			t.Fatalf("synced passkey with a zero counter: %d %s", w.Code, w.Body)
		}
	}
}

func TestPasskeyOfADeletedAccountIsUnknown(t *testing.T) {
	rig := newPasskeyRig(t, true)
	alice := rig.owner()
	bob, _ := rig.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "bob", Email: "bob@example.com"})
	b := rig.browser("203.0.113.5")
	b.signInAs(bob.ID)
	key := webauthntest.New(testOrigin)
	b.register(key)

	if err := rig.st.DeleteUser(t.Context(), bob.ID); err != nil {
		t.Fatal(err)
	}
	if w := rig.browser("203.0.113.6").passkeyLogin(key); w.Code != http.StatusUnauthorized {
		t.Fatalf("deleted account: %d", w.Code)
	}
	if got := rig.lastFailure()["reason"]; got != "unknown credential" {
		t.Errorf("reason %q", got)
	}
	_ = alice
}

// Admission is the API guard's job, as after a password sign-in: a pending
// account signs in and then sees only the waiting screen.
func TestPendingAccountSignsInWithAPasskey(t *testing.T) {
	rig := newPasskeyRig(t, true)
	rig.owner()
	pending, _ := rig.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example", OIDCSubject: "carol", Email: "carol@example.com"})
	if pending.Admission != store.AdmissionPending {
		t.Fatalf("admission %s", pending.Admission)
	}
	b := rig.browser("203.0.113.5")
	b.signInAs(pending.ID)
	key := webauthntest.New(testOrigin)
	b.register(key)

	other := rig.browser("203.0.113.6")
	if w := other.passkeyLogin(key); w.Code != http.StatusNoContent {
		t.Fatalf("pending sign-in: %d %s", w.Code, w.Body)
	}
	if other.whoami() != "carol@example.com" {
		t.Error("pending account not signed in")
	}
}

// The sign-in page starts a passkey begin on every load for autofill, so a
// begin is not a failure: only a failed finish counts against the strict
// limit, and a loose cap on begins stops a script that loops on begin.
func TestPasskeySignInLimitCountsOnlyFailedCeremonies(t *testing.T) {
	begin := func(b *browser) int { return b.do(http.MethodPost, "/auth/passkey/login/begin", nil).Code }

	t.Run("reloading the sign-in page does not block", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		for i := range 5 * passkeyLoginsPerMinute {
			if c := begin(b); c != http.StatusOK {
				t.Fatalf("begin %d: %d", i, c)
			}
		}
	})

	t.Run("failed finishes count and stop begins", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		for i := range passkeyLoginsPerMinute {
			if c := begin(b); c != http.StatusOK {
				t.Fatalf("begin %d: %d", i, c)
			}
			if w := b.do(http.MethodPost, "/auth/passkey/login/finish", []byte(`{}`)); w.Code != http.StatusUnauthorized {
				t.Fatalf("bad finish %d: %d", i, w.Code)
			}
		}
		if c := begin(b); c != http.StatusTooManyRequests {
			t.Errorf("begin past the limit: %d, want 429", c)
		}
		// another address is not affected
		if c := begin(rig.browser("203.0.113.6")); c != http.StatusOK {
			t.Errorf("other address: %d", c)
		}
	})

	t.Run("a script looping on begin is stopped", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		for i := range passkeyLoginStarts {
			if c := begin(b); c != http.StatusOK {
				t.Fatalf("begin %d: %d", i, c)
			}
		}
		if c := begin(b); c != http.StatusTooManyRequests {
			t.Errorf("begin past the cap: %d, want 429", c)
		}
	})
}

// Steady normal traffic must not pile up: a fixed window resets on time even
// when attempts keep coming, where a sliding one would never reset.
func TestWindowLimiterResetsUnderSteadyTraffic(t *testing.T) {
	l := newWindowLimiter(3, 50*time.Millisecond)
	for range 3 {
		l.fail("k")
	}
	if _, blocked := l.blocked("k"); !blocked {
		t.Fatal("not blocked at the cap")
	}
	time.Sleep(60 * time.Millisecond)
	if _, blocked := l.blocked("k"); blocked {
		t.Fatal("still blocked after the window")
	}

	// four attempts 20 ms apart span two windows, so neither holds three
	// (a sliding window would count all four and block)
	fixed := newWindowLimiter(3, 50*time.Millisecond)
	for range 4 {
		fixed.fail("k")
		time.Sleep(20 * time.Millisecond)
	}
	if _, blocked := fixed.blocked("k"); blocked {
		t.Error("fixed window blocked by attempts spread over two windows")
	}
}

// Pressing "Add a passkey" is not a failure: closing the browser's prompt and
// trying again must not lock anyone out. A failed finish counts, and a loose
// cap on begins stops a script that loops on begin.
func TestPasskeyRegistrationLimitCountsOnlyFailedCeremonies(t *testing.T) {
	t.Run("finished registrations never block", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		b.signInAs(rig.owner().ID)
		for i := range passkeyRegistrationsPerMinute + 3 {
			if w := b.register(webauthntest.New(testOrigin)); w.Code != http.StatusOK {
				t.Fatalf("registration %d: %d %s", i, w.Code, w.Body)
			}
		}
	})

	t.Run("pressing add and closing the prompt does not block", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		b.signInAs(rig.owner().ID)
		for i := range 3 * passkeyRegistrationsPerMinute {
			if w := b.do(http.MethodPost, "/test/register/begin", nil); w.Code != http.StatusOK {
				t.Fatalf("begin %d: %d %s", i, w.Code, w.Body)
			}
		}
	})

	t.Run("a script looping on begin is stopped", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		b.signInAs(rig.owner().ID)
		for i := range passkeyRegistrationStarts {
			if w := b.do(http.MethodPost, "/test/register/begin", nil); w.Code != http.StatusOK {
				t.Fatalf("begin %d: %d %s", i, w.Code, w.Body)
			}
		}
		w := b.do(http.MethodPost, "/test/register/begin", nil)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "You tried to add a passkey several times. Wait ") {
			t.Fatalf("past the cap: %d %s", w.Code, w.Body)
		}
	})

	t.Run("failed finishes count", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		b.signInAs(rig.owner().ID)
		for i := range passkeyRegistrationsPerMinute {
			if w := b.do(http.MethodPost, "/test/register/begin", nil); w.Code != http.StatusOK {
				t.Fatalf("begin %d: %d %s", i, w.Code, w.Body)
			}
			if w := b.do(http.MethodPost, "/test/register/finish", []byte(`{}`)); w.Code != http.StatusBadRequest {
				t.Fatalf("bad finish %d: %d", i, w.Code)
			}
		}
		if w := b.do(http.MethodPost, "/test/register/begin", nil); !strings.Contains(w.Body.String(), "several times") {
			t.Fatalf("past the limit: %d %s", w.Code, w.Body)
		}
		// a good key is refused too until the wait is over
		if w := b.do(http.MethodPost, "/test/register/finish", []byte(`{}`)); !strings.Contains(w.Body.String(), "several times") {
			t.Fatalf("finish past the limit: %d %s", w.Code, w.Body)
		}
	})

	t.Run("a success clears earlier misses", func(t *testing.T) {
		rig := newPasskeyRig(t, true)
		b := rig.browser("203.0.113.5")
		b.signInAs(rig.owner().ID)
		for range passkeyRegistrationsPerMinute - 1 {
			b.do(http.MethodPost, "/test/register/begin", nil)
			b.do(http.MethodPost, "/test/register/finish", []byte(`{}`))
		}
		if w := b.register(webauthntest.New(testOrigin)); w.Code != http.StatusOK {
			t.Fatalf("register: %d %s", w.Code, w.Body)
		}
		for range passkeyRegistrationsPerMinute - 1 {
			b.do(http.MethodPost, "/test/register/begin", nil)
			b.do(http.MethodPost, "/test/register/finish", []byte(`{}`))
		}
		if w := b.do(http.MethodPost, "/test/register/begin", nil); w.Code != http.StatusOK {
			t.Fatalf("blocked after a success reset the count: %d %s", w.Code, w.Body)
		}
	})
}

func TestTooManyPasskeyAddsReadsPlainly(t *testing.T) {
	err := tooManyPasskeyAdds(26*time.Second + 300*time.Millisecond)
	if got, want := err.Error(), "You tried to add a passkey several times. Wait 27 seconds and try again."; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	if !errors.Is(err, ErrTooManyAttempts) {
		t.Error("does not match ErrTooManyAttempts, so the API would not answer 429")
	}
	if got := tooManyPasskeyAdds(400 * time.Millisecond).Error(); !strings.Contains(got, "Wait 1 second and") {
		t.Errorf("singular: %q", got)
	}
}

func TestPasskeyEndpointsAre404WhenOff(t *testing.T) {
	rig := newPasskeyRig(t, false)
	if rig.a.PasskeysEnabled() {
		t.Fatal("enabled")
	}
	for _, path := range []string{"/auth/passkey/login/begin", "/auth/passkey/login/finish"} {
		if w := rig.browser("203.0.113.5").do(http.MethodPost, path, []byte("{}")); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
}

func TestEnablePasskeysRefusesAnIPAddress(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	a := New(Config{}, st)
	if err := a.EnablePasskeys(PasskeyConfig{RPID: "192.0.2.10", Origin: "http://192.0.2.10:3000"}); err == nil {
		t.Error("an IP address was accepted as the relying party")
	}
	if a.PasskeysEnabled() {
		t.Error("passkeys on after a refused setting")
	}
}

// Removing a passkey bumps the credential version: every other session ends,
// the one that asked stays.
func TestKeepSignedInAfterACredentialChange(t *testing.T) {
	rig := newPasskeyRig(t, true)
	alice := rig.owner()
	here, there := rig.browser("203.0.113.5"), rig.browser("203.0.113.6")
	here.signInAs(alice.ID)
	there.signInAs(alice.ID)
	key := webauthntest.New(testOrigin)
	here.register(key)

	keys, _ := rig.st.ListPasskeys(t.Context(), alice.ID)
	if _, err := rig.st.DeletePasskey(t.Context(), alice.ID, keys[0].ID); err != nil {
		t.Fatal(err)
	}
	// the API passes the caller it loaded before the change
	if w := here.do(http.MethodPost, "/test/keep?id="+strconv.FormatInt(alice.ID, 10), nil); w.Code != http.StatusOK {
		t.Fatalf("keep: %d %s", w.Code, w.Body)
	}
	if here.whoami() != "alice@example.com" {
		t.Error("the session that removed the passkey was signed out")
	}
	if there.whoami() != "" {
		t.Error("another session of the account survived")
	}
}

func TestDefaultPasskeyName(t *testing.T) {
	for ua, want := range map[string]string{
		testUA: "Passkey on Chrome, macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1": "Passkey on Safari, iOS",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0":                   "Passkey on Edge, Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                                  "Passkey on Firefox, Linux",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36":                                "Passkey on Chrome, Android",
		"": "Passkey",
	} {
		if got := DefaultPasskeyName(ua); got != want {
			t.Errorf("DefaultPasskeyName(%.40q) = %q, want %q", ua, got, want)
		}
	}
}
