package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/oidcop"
	"github.com/jemang/headboard/internal/store"
)

// The built-in sign-in for Headscale reads accounts and the session through
// two small interfaces. These adapt Headboard's own store and sessions to them.

// providerAccounts reads an account fresh on every call, so rejecting an
// account stops its sign-ins at once.
type providerAccounts struct{ store *store.Store }

func (a providerAccounts) Account(ctx context.Context, id int64) (oidcop.Account, error) {
	u, err := a.store.UserByID(ctx, id)
	if err != nil {
		return oidcop.Account{}, err
	}

	account := oidcop.Account{
		ID:       u.ID,
		Username: u.Username,
		Name:     u.DisplayName,
		Active:   u.Active(),
	}

	// Headscale matches a policy name against a user's e-mail, so an e-mail is
	// stated only when an administrator entered it. One that an outside
	// identity provider sent was checked by nobody here, and the person may be
	// able to change it there.
	if u.Local() {
		account.Email = u.Email
	}

	return account, nil
}

// providerSession reports who is signed in to Headboard on a request.
type providerSession struct{ auth *auth.Auth }

func (s providerSession) Current(r *http.Request) (int64, time.Time, bool) {
	u, ok := s.auth.CurrentUser(r.Context())
	if !ok {
		return 0, time.Time{}, false
	}

	return u.ID, s.auth.SignedInSince(r.Context()), true
}

// headscaleSignIn asks Headscale whether its sign-in callback exists.
// Headscale registers /oidc/callback only while it uses an identity provider,
// and it decides that once, at start: if Headboard was unreachable then, it
// runs without sign-in until it is restarted.
//
// A 404 is reported as what it is, a missing callback. It usually means
// Headscale started without sign-in, but a wrong address answers the same.
func headscaleSignIn(headscaleURL string) func(context.Context) string {
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return func(ctx context.Context) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, headscaleURL+"/oidc/callback", nil)
		if err != nil {
			return "unknown"
		}

		resp, err := client.Do(req)
		if err != nil {
			return "unknown"
		}
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound {
			return "callback-missing"
		}

		return "active"
	}
}
