package oidcop

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
)

// token redeems an authorization code. Only Headscale's server calls it.
//
// The caller proves it is the client first. Only then is the code looked at,
// and it is spent on that first look, whatever the later checks say: a code
// that failed once is never good again. Doing it in this order means someone
// without the client secret cannot spend a code they intercepted, and someone
// with it gets exactly one attempt.
//
// There is no lockout for wrong secrets, on purpose. Behind a mis-set proxy
// every caller shares one address, so a lockout would let anyone switch off
// device sign-in for everyone. The secret's length is the defence instead.
func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request", "the request could not be read")

		return
	}

	form := r.PostForm

	if basic, ok := p.clientAuthenticated(r, form); !ok {
		if basic {
			w.Header().Set("WWW-Authenticate", `Basic realm="headboard"`)
		}
		tokenError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")

		return
	}

	if form.Get("grant_type") != "authorization_code" {
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code is supported")

		return
	}

	g, ok := p.codes.take(form.Get("code"))
	if !ok {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "the code is unknown, used or expired")

		return
	}

	if form.Get("redirect_uri") != p.cfg.RedirectURI {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "redirect_uri does not match the authorization request")

		return
	}

	if !verifierMatches(form.Get("code_verifier"), g.challenge) {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "code_verifier does not match the authorization request")

		return
	}

	// Read again: an account switched off since the code was issued must not
	// finish signing in.
	account, err := p.accounts.Account(r.Context(), g.accountID)
	if err != nil || !account.Active || account.Username == "" {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "the account can no longer sign in")

		return
	}

	now := p.cfg.Now()

	payload := claims(account)
	payload["iss"] = p.cfg.Issuer
	payload["aud"] = p.cfg.ClientID
	payload["iat"] = now.Unix()
	payload["exp"] = now.Add(tokenLifetime).Unix()
	if g.nonce != "" {
		payload["nonce"] = g.nonce
	}
	if !g.since.IsZero() {
		payload["auth_time"] = g.since.Unix()
	}

	idToken, err := p.sign(r.Context(), payload)
	if err != nil {
		p.log.Error("oidc provider: signing an id token", "err", err)
		tokenError(w, http.StatusInternalServerError, "server_error", "the token could not be signed")

		return
	}

	p.log.Info("oidc provider: sign-in completed", "account", account.ID, "username", account.Username)

	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": p.tokens.put(grant{accountID: account.ID}),
		"token_type":   "Bearer",
		"expires_in":   int(tokenLifetime.Seconds()),
		"id_token":     idToken,
	})
}

// clientAuthenticated checks the client ID and secret, from the Basic header
// or from the form. basic reports which was used, for the challenge header.
func (p *Provider) clientAuthenticated(r *http.Request, form url.Values) (basic, ok bool) {
	id, secret, basic := r.BasicAuth()
	if basic {
		// RFC 6749 section 2.3.1: both parts are form-encoded before they are
		// put in the header.
		var errID, errSecret error
		id, errID = url.QueryUnescape(id)
		secret, errSecret = url.QueryUnescape(secret)
		if errID != nil || errSecret != nil {
			return true, false
		}
	} else {
		id, secret = form.Get("client_id"), form.Get("client_secret")
	}

	// Hash both sides so the comparison takes the same time for any input,
	// including one of another length.
	gotSecret := sha256.Sum256([]byte(secret))
	gotID, wantID := sha256.Sum256([]byte(id)), sha256.Sum256([]byte(p.cfg.ClientID))

	secretOK := subtle.ConstantTimeCompare(gotSecret[:], p.secretHash[:])
	idOK := subtle.ConstantTimeCompare(gotID[:], wantID[:])

	return basic, secretOK&idOK == 1 && secret != ""
}

// verifierMatches reports whether a PKCE verifier hashes to the challenge the
// authorization request carried (RFC 7636, method S256).
func verifierMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}

	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])

	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

func tokenError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}
