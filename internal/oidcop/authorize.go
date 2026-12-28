package oidcop

import (
	"html"
	"net/http"
	"net/url"
	"strings"
)

const (
	// maxParam bounds state and nonce, which are stored with the code.
	maxParam = 512
	// maxQuery bounds the request that is carried through the sign-in page.
	maxQuery = 4096
	// challengeLen is the length of a base64url SHA-256, without padding.
	challengeLen = 43
)

// The messages an error page can show. They are fixed text: nothing a request
// carries is ever written into the page.
const (
	pageWrongClient = "This sign-in request did not come from the Headscale server that this Headboard is set up for. " +
		"An administrator should compare the client ID and the redirect address in Headscale's configuration with the ones shown in Headboard's settings."
	pageNoUsername = "Your account has no username for the tailnet yet. Ask an administrator to set it, then start the sign-in again from your device."
	pageTooLong    = "This sign-in request is too long. Start the sign-in again from your device."
	pageBroken     = "Sign-in could not be completed. Start it again from your device."
)

// authorize is where Headscale sends the browser. The order of the checks is
// the point of this handler:
//
//  1. Who is asking and where the answer goes. If either is wrong the browser
//     is shown a page and sent nowhere: redirecting to an address that was not
//     registered is how an authorization endpoint becomes an open redirect.
//  2. Whether the request is one this provider supports. From here on the
//     redirect address is known to be Headscale's, so refusals go back there.
//  3. Whether someone is signed in. If not, the sign-in page, which returns
//     the browser to this same address so every check runs again.
//  4. Whether that account may sign in to the tailnet.
func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	q := r.URL.Query()

	if !single(q, "client_id") || q.Get("client_id") != p.cfg.ClientID ||
		!single(q, "redirect_uri") || q.Get("redirect_uri") != p.cfg.RedirectURI {
		errorPage(w, http.StatusBadRequest, pageWrongClient)

		return
	}

	if len(r.URL.RawQuery) > maxQuery {
		errorPage(w, http.StatusBadRequest, pageTooLong)

		return
	}

	state := q.Get("state")
	refuse := func(code, description string) {
		p.redirect(w, r, url.Values{"error": {code}, "error_description": {description}}, state)
	}

	// A parameter given twice is read differently by different parsers, so it
	// is refused rather than resolved. state is checked first because it is
	// echoed in every answer after this.
	if len(q["state"]) > 1 || len(state) > maxParam {
		state = ""
		refuse("invalid_request", "state must be given once and be at most 512 characters")

		return
	}

	for _, name := range []string{"response_type", "scope", "nonce", "code_challenge", "code_challenge_method", "prompt", "max_age"} {
		if len(q[name]) > 1 {
			refuse("invalid_request", name+" must be given once")

			return
		}
	}

	switch {
	case q.Has("request"):
		refuse("request_not_supported", "request objects are not supported")
	case q.Has("request_uri"):
		refuse("request_uri_not_supported", "request objects are not supported")
	case q.Get("response_type") != "code":
		refuse("unsupported_response_type", "only the authorization code flow is supported")
	case !hasScope(q.Get("scope"), "openid"):
		refuse("invalid_scope", "the openid scope is required")
	case q.Get("code_challenge_method") != "S256" || !isChallenge(q.Get("code_challenge")):
		refuse("invalid_request", "PKCE with the S256 method is required; in Headscale set oidc.pkce.enabled to true")
	case q.Has("prompt") || q.Has("max_age"):
		// Honouring these means forcing a fresh sign-in or answering without
		// one. Neither is implemented, and guessing would be worse than
		// refusing.
		refuse("invalid_request", "prompt and max_age are not supported")
	case len(q.Get("nonce")) > maxParam:
		refuse("invalid_request", "nonce must be at most 512 characters")
	default:
		p.authorizeAccount(w, r, q, refuse)
	}
}

// authorizeAccount handles a request that passed every protocol check.
func (p *Provider) authorizeAccount(w http.ResponseWriter, r *http.Request, q url.Values, refuse func(code, description string)) {
	id, since, ok := p.session.Current(r)
	if !ok {
		// The request is not kept anywhere. The sign-in page sends the
		// browser back to this address, and it is checked again from the top.
		target := p.cfg.LoginURL + "?return_to=" + url.QueryEscape("/oidc/authorize?"+r.URL.RawQuery)
		http.Redirect(w, r, target, http.StatusSeeOther)

		return
	}

	account, err := p.accounts.Account(r.Context(), id)
	if err != nil {
		p.log.Error("oidc provider: reading the signed-in account", "account", id, "err", err)
		errorPage(w, http.StatusInternalServerError, pageBroken)

		return
	}

	if !account.Active {
		p.log.Info("oidc provider: sign-in refused, account is not active", "account", id)
		refuse("access_denied", "this account is not allowed to sign in")

		return
	}

	if account.Username == "" {
		p.noUsernamePage(w, account.Email)

		return
	}

	code := p.codes.put(grant{
		accountID: account.ID,
		nonce:     q.Get("nonce"),
		challenge: q.Get("code_challenge"),
		since:     since,
	})

	p.log.Info("oidc provider: authorization code issued", "account", account.ID, "username", account.Username)
	p.redirect(w, r, url.Values{"code": {code}}, q.Get("state"))
}

// redirect sends the browser back to Headscale's callback. The address is the
// configured one, never one taken from the request.
func (p *Provider) redirect(w http.ResponseWriter, r *http.Request, params url.Values, state string) {
	if state != "" {
		params.Set("state", state)
	}

	sep := "?"
	if strings.Contains(p.cfg.RedirectURI, "?") {
		sep = "&"
	}

	http.Redirect(w, r, p.cfg.RedirectURI+sep+params.Encode(), http.StatusSeeOther)
}

func single(q url.Values, name string) bool { return len(q[name]) == 1 }

func hasScope(scope, want string) bool {
	for _, s := range strings.Fields(scope) {
		if s == want {
			return true
		}
	}

	return false
}

// isChallenge reports whether s has the shape of an S256 code challenge:
// 43 characters of unpadded base64url.
func isChallenge(s string) bool {
	if len(s) != challengeLen {
		return false
	}

	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}

	return true
}

const errorPagePolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// errorPage shows one of the fixed messages. It is the answer when the browser
// must not be redirected, or when only a person can fix the problem.
func errorPage(w http.ResponseWriter, status int, message string) {
	// The page is fixed text with its own small style block and nothing
	// else. This replaces the app's policy for this one response: styles
	// only, no script, no requests, no framing.
	writePage(w, status, errorPagePolicy, "<p>"+html.EscapeString(message)+"</p>")
}

// noUsernamePolicy is errorPagePolicy with one thing added: the sign-out form
// may post to this site.
const noUsernamePolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// noUsernamePage is the one error page about the signed-in account, so it is
// the one that names the account and lets the person leave it: someone signed
// in with the wrong account sees only this page and is sent nowhere. The
// e-mail comes from the store, not from the request.
func (p *Provider) noUsernamePage(w http.ResponseWriter, email string) {
	writePage(w, http.StatusConflict, noUsernamePolicy,
		"<p>"+html.EscapeString(pageNoUsername)+"</p>"+
			`<p class="who">Signed in as `+html.EscapeString(email)+`. Not the account you meant to use? Sign out, then open the sign-in link from your device again.</p>`+
			`<form method="post" action="`+html.EscapeString(p.cfg.LogoutURL)+`"><button type="submit">Sign out</button></form>`)
}

// writePage writes an error page. body is HTML that the caller has escaped.
func writePage(w http.ResponseWriter, status int, policy, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", policy)
	w.WriteHeader(status)

	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Sign-in could not continue</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0f1216;color:#e8eaed;font:16px/1.5 system-ui,sans-serif}
main{max-width:30rem;margin:1.5rem;padding:1.5rem;border:1px solid #2b313a;border-radius:.75rem;background:#171b21}
h1{margin:0 0 .75rem;font-size:1.25rem}
p{margin:0;color:#b6bcc6}
.who{margin-top:1rem;overflow-wrap:anywhere}
form{margin:1.25rem 0 0}
button{min-height:2.75rem;padding:0 1rem;border:1px solid #3a424d;border-radius:.5rem;background:transparent;color:inherit;font:inherit;font-weight:500;cursor:pointer}
button:hover{background:#222831}
button:focus-visible{outline:2px solid #7aa2f7;outline-offset:2px}
@media (prefers-color-scheme:light){body{background:#f5f6f8;color:#16191d}main{background:#fff;border-color:#d9dde3}p{color:#4b5563}button{border-color:#c5cad3}button:hover{background:#eef0f3}button:focus-visible{outline-color:#2563eb}}
</style>
</head>
<body><main><h1>Sign-in could not continue</h1>` + body + `</main></body>
</html>
`))
}
