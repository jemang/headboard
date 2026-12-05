package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/auth/webauthntest"
	"github.com/jemang/headboard/internal/store"
)

// A pending or rejected account gets the same from a passkey as from its
// password: a session that shows who it is, and a refusal on every data call.
// The whole stack is real here: sessions, the auth routes, the API guard.
func TestPasskeySignInOfAnUnapprovedAccountMatchesPassword(t *testing.T) {
	const origin = "https://headboard.example.com"

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	authn := auth.New(auth.Config{}, st)
	if err := authn.EnablePasskeys(auth.PasskeyConfig{RPID: "headboard.example.com", Origin: origin}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	router := chi.NewRouter()
	router.Use(authn.Sessions().LoadAndSave)
	router.Use(authn.Middleware)
	authMux := http.NewServeMux()
	authn.Routes(authMux, nil, log)
	router.Mount("/auth/", authMux)
	// Registration needs a step-up through the API; the ceremony itself is
	// what matters here, so a test route calls it directly.
	router.Post("/test/register/{step}", func(w http.ResponseWriter, r *http.Request) {
		u, _ := authn.CurrentUser(r.Context())
		if chi.URLParam(r, "step") == "begin" {
			options, err := authn.BeginPasskeyRegistration(r.Context(), u)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)

				return
			}
			_, _ = w.Write(options)

			return
		}
		body, _ := io.ReadAll(r.Body)
		if _, err := authn.FinishPasskeyRegistration(r.Context(), u, "Laptop", "", body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	})
	Mount(router, Deps{Store: st, Sessions: authn, Passkeys: authn, Log: log})

	const password = "correct horse battery"
	hash, _ := auth.HashPassword(password)
	alice, err := st.CreateLocalOwner(t.Context(), "alice@example.com", hash)
	if err != nil {
		t.Fatal(err)
	}

	type browser struct{ ip, cookie string }
	do := func(b *browser, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = b.ip + ":4000"
		req.Header.Set("Content-Type", "application/json")
		if b.cookie != "" {
			req.AddCookie(&http.Cookie{Name: "headboard_session", Value: b.cookie})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		for _, c := range w.Result().Cookies() {
			if c.Name == "headboard_session" {
				b.cookie = c.Value
			}
		}

		return w
	}
	passwordLogin := func(b *browser) int {
		return do(b, http.MethodPost, "/auth/login", `{"email":"alice@example.com","password":"`+password+`"}`).Code
	}
	key := webauthntest.New(origin)
	passkeyLogin := func(b *browser) int {
		begin := do(b, http.MethodPost, "/auth/passkey/login/begin", "")
		answer, err := key.Login(begin.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}

		return do(b, http.MethodPost, "/auth/passkey/login/finish", string(answer)).Code
	}

	// alice adds a passkey while approved
	setup := &browser{ip: "203.0.113.5"}
	if code := passwordLogin(setup); code != http.StatusNoContent {
		t.Fatalf("setup sign-in: %d", code)
	}
	begin := do(setup, http.MethodPost, "/test/register/begin", "")
	answer, err := key.Register(begin.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if w := do(setup, http.MethodPost, "/test/register/finish", string(answer)); w.Code != http.StatusOK {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}

	ip := 10
	for _, state := range []store.AdmissionState{store.AdmissionActive, store.AdmissionPending, store.AdmissionRejected} {
		if _, err := st.SetAdmission(t.Context(), alice.ID, state); err != nil {
			t.Fatal(err)
		}
		for _, method := range []struct {
			name  string
			login func(*browser) int
		}{{"password", passwordLogin}, {"passkey", passkeyLogin}} {
			t.Run(string(state)+"/"+method.name, func(t *testing.T) {
				ip++
				b := &browser{ip: "203.0.113." + strconv.Itoa(ip)}
				if code := method.login(b); code != http.StatusNoContent {
					t.Fatalf("sign-in: %d", code)
				}

				me := do(b, http.MethodGet, "/api/me", "")
				var body struct {
					User struct {
						Email string `json:"email"`
					} `json:"user"`
					Admission    string   `json:"admission"`
					Capabilities []string `json:"capabilities"`
				}
				_ = json.Unmarshal(me.Body.Bytes(), &body)
				if me.Code != http.StatusOK || body.User.Email != "alice@example.com" || body.Admission != string(state) {
					t.Fatalf("/api/me: %d %s", me.Code, me.Body)
				}

				// The guard's own refusal, not a later check such as the PIN.
				refusal := map[store.AdmissionState]string{
					store.AdmissionPending:  "account approval is pending",
					store.AdmissionRejected: "account access was rejected",
				}[state]
				w := do(b, http.MethodGet, "/api/accounts", "")
				if refusal == "" {
					if strings.Contains(w.Body.String(), "account approval") || strings.Contains(w.Body.String(), "access was rejected") {
						t.Errorf("approved account refused for admission: %s", w.Body)
					}

					return
				}
				if len(body.Capabilities) != 0 {
					t.Errorf("unapproved account has capabilities %v", body.Capabilities)
				}
				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), refusal) {
					t.Errorf("/api/accounts: %d %s, want 403 %q", w.Code, w.Body, refusal)
				}
			})
		}
	}
}
