package auth

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

// The session lifetime is asked at each sign-in, so a changed setting applies
// to the next login without a restart.
func TestSignInUsesTheCurrentSessionLifetime(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	hash, _ := HashPassword("correct horse battery")
	if _, err := st.CreateLocalOwner(t.Context(), "ops@example.com", hash); err != nil {
		t.Fatal(err)
	}

	lifetime := 12 * time.Hour
	a := New(Config{SessionLifetime: func() time.Duration { return lifetime }}, st)
	mux := http.NewServeMux()
	a.Routes(mux, nil, slog.Default())
	h := a.Sessions().LoadAndSave(a.Middleware(mux))

	expiry := func() time.Duration {
		r := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"ops@example.com","password":"correct horse battery"}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Name == "headboard_session" {
				return time.Until(c.Expires)
			}
		}
		t.Fatalf("no session cookie: %d %s", w.Code, w.Body)
		return 0
	}

	if got := expiry(); got < 11*time.Hour || got > 12*time.Hour+2*time.Second {
		t.Errorf("12h setting: cookie expires in %s", got)
	}

	lifetime = 30 * time.Minute
	if got := expiry(); got < 29*time.Minute || got > 30*time.Minute+2*time.Second {
		t.Errorf("after changing the setting to 30m: cookie expires in %s", got)
	}
}

// The User-Agent is whatever the client sends: it is cut to a line of
// printable text before it is stored.
func TestClientAgentIsBoundedPrintableText(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("User-Agent", "  Mozilla/5.0\t(X11)\x00 Firefox/133.0 ")
	if got := ClientAgent(r); got != "Mozilla/5.0(X11) Firefox/133.0" {
		t.Errorf("ClientAgent = %q", got)
	}

	r.Header.Set("User-Agent", strings.Repeat("a", 5000))
	if got := ClientAgent(r); len(got) != 300 {
		t.Errorf("length = %d, want 300", len(got))
	}

	r.Header.Del("User-Agent")
	if got := ClientAgent(r); got != "" {
		t.Errorf("no header: %q", got)
	}
}
