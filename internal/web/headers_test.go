package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func headersFor(t *testing.T, devUI bool, target string) http.Header {
	t.Helper()

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	rec := httptest.NewRecorder()
	SecurityHeaders(devUI)(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))

	return rec.Header()
}

func TestEveryResponseCarriesTheSecurityHeaders(t *testing.T) {
	for _, target := range []string{"/", "/devices/12", "/api/devices", "/auth/login"} {
		h := headersFor(t, false, target)

		for name, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "same-origin",
		} {
			if got := h.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", target, name, got, want)
			}
		}

		csp := h.Get("Content-Security-Policy")
		for _, part := range []string{"default-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'", "form-action 'self'"} {
			if !strings.Contains(csp, part) {
				t.Errorf("%s: content policy %q lacks %q", target, csp, part)
			}
		}

		if strings.Contains(csp, "unsafe") {
			t.Errorf("%s: content policy allows unsafe sources: %q", target, csp)
		}
	}
}

// The API reference loads its viewer from a CDN, and the Vite dev server
// needs inline scripts. Both lose the content policy and keep the rest.
func TestTheContentPolicyIsSkippedOnlyWhereItCannotHold(t *testing.T) {
	for _, tc := range []struct {
		name   string
		devUI  bool
		target string
	}{
		{"api reference", false, "/api/docs"},
		{"vite dev server", true, "/"},
	} {
		h := headersFor(t, tc.devUI, tc.target)

		if got := h.Get("Content-Security-Policy"); got != "" {
			t.Errorf("%s: content policy = %q, want none", tc.name, got)
		}

		if got := h.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q, want DENY", tc.name, got)
		}
	}
}
