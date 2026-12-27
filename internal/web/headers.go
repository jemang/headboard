package web

import "net/http"

// contentPolicy allows only what the build ships: its own scripts, styles,
// images, and requests back to this origin. React writes inline styles through
// the DOM, which a policy does not restrict, so 'unsafe-inline' is not needed.
const contentPolicy = "default-src 'self'; img-src 'self' data:; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// docsPath is the API reference page. It loads its viewer from a CDN, so the
// content policy is left off there and nowhere else.
const docsPath = "/api/docs"

// SecurityHeaders tells the browser not to frame Headboard, not to guess
// content types, and to run only the app's own code.
//
// devUI is true when the UI comes from the Vite dev server, whose hot reload
// needs inline scripts and a websocket. The content policy is skipped then;
// the other headers stay.
func SecurityHeaders(devUI bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "same-origin")

			if !devUI && r.URL.Path != docsPath {
				h.Set("Content-Security-Policy", contentPolicy)
			}

			next.ServeHTTP(w, r)
		})
	}
}
