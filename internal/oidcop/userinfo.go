package oidcop

import (
	"net/http"
	"strings"
)

// userinfo answers with the claims of the account an access token was issued
// for. Headscale prefers these over the ID token's when the subject matches,
// which it always does here: both come from the same account id.
func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || bearer == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="headboard"`)
		http.Error(w, "an access token is required", http.StatusUnauthorized)

		return
	}

	denied := func() {
		w.Header().Set("WWW-Authenticate", `Bearer realm="headboard", error="invalid_token"`)
		http.Error(w, "the access token is unknown or expired", http.StatusUnauthorized)
	}

	g, ok := p.tokens.get(bearer)
	if !ok {
		denied()

		return
	}

	// Read again, as at the token endpoint: the answer is about the account
	// as it is now.
	account, err := p.accounts.Account(r.Context(), g.accountID)
	if err != nil || !account.Active {
		denied()

		return
	}

	writeJSON(w, http.StatusOK, claims(account))
}
