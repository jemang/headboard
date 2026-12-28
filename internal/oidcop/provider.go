// Package oidcop is a small OpenID Connect provider with exactly one client:
// the Headscale server this Headboard drives. With it, Headscale signs people
// in against Headboard's own accounts and no separate identity provider is
// needed.
//
// It is deliberately narrow. One client, one redirect address compared as an
// exact string, the authorization code flow with PKCE, and nothing else: no
// refresh tokens, no implicit or hybrid flow, no dynamic registration. What it
// does not support it refuses, so a request can never fall into behaviour
// nobody reviewed.
package oidcop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jemang/headboard/internal/store"
)

const (
	// codeLifetime is how long an authorization code can be redeemed.
	codeLifetime = 60 * time.Second
	// tokenLifetime is how long an access token and an ID token are good for.
	// Headscale uses both within a second of receiving them.
	tokenLifetime = 5 * time.Minute
	// maxGrants bounds each in-memory table.
	maxGrants = 10_000
	// maxCodesPerAccount is how many unredeemed codes one account may have. A
	// person signs in a device or two at a time; anything past this replaces
	// their own oldest code and never someone else's.
	maxCodesPerAccount = 5
)

// Config is the provider's fixed setup.
type Config struct {
	// Issuer is the public address of the provider, e.g.
	// https://headboard.example.com/manage/oidc. Headscale is configured with
	// exactly this string, and every endpoint lives below it.
	Issuer string

	ClientID     string
	ClientSecret string

	// RedirectURI is the one address a code may be sent to: Headscale's
	// callback. It is compared as an exact string.
	RedirectURI string

	// LoginURL is where a browser that is not signed in is sent, e.g.
	// /manage/login. It gets a return_to parameter.
	LoginURL string

	// LogoutURL is where the sign-out form on the "no username" page posts,
	// e.g. /manage/auth/logout.
	LogoutURL string

	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Account is what the provider needs to know about a person.
type Account struct {
	ID int64
	// Username becomes the name of their Headscale user.
	Username string
	Name     string
	Email    string
	// Active is whether the account may sign in at all.
	Active bool
}

// Accounts reads an account fresh, so a change takes effect at once.
type Accounts interface {
	Account(ctx context.Context, id int64) (Account, error)
}

// Session reports who is signed in to Headboard on this request, and since
// when (zero when the session does not know).
type Session interface {
	Current(r *http.Request) (id int64, since time.Time, ok bool)
}

// KeyStore holds the signing keys, sealed.
type KeyStore interface {
	// OIDCKeys lists them newest first.
	OIDCKeys(ctx context.Context) ([]store.OIDCKey, error)
	AddOIDCKey(ctx context.Context, k store.OIDCKey) error
}

// Provider serves the endpoints.
type Provider struct {
	cfg      Config
	accounts Accounts
	session  Session
	keys     KeyStore
	log      *slog.Logger

	// secretHash is compared with the hash of what a caller presents, so the
	// comparison takes the same time whatever was sent.
	secretHash [sha256.Size]byte
	sealKey    []byte

	codes  *table
	tokens *table

	keyMu    sync.Mutex
	keyCache map[string]signingKey
}

// New builds a provider. It fails on a setup that could not work, so that a
// half-configured provider is never mounted.
func New(cfg Config, accounts Accounts, session Session, keys KeyStore, log *slog.Logger) (*Provider, error) {
	switch {
	case cfg.Issuer == "":
		return nil, errors.New("oidc provider: no issuer")
	case cfg.ClientID == "":
		return nil, errors.New("oidc provider: no client id")
	case cfg.ClientSecret == "":
		return nil, errors.New("oidc provider: no client secret")
	case cfg.RedirectURI == "":
		return nil, errors.New("oidc provider: no redirect address")
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	codes := newTable(codeLifetime, maxGrants, cfg.Now)
	codes.perAccount = maxCodesPerAccount

	return &Provider{
		cfg: cfg, accounts: accounts, session: session, keys: keys, log: log,
		secretHash: sha256.Sum256([]byte(cfg.ClientSecret)),
		sealKey:    sealKeyFor(cfg.ClientSecret),
		codes:      codes,
		tokens:     newTable(tokenLifetime, maxGrants, cfg.Now),
		keyCache:   map[string]signingKey{},
	}, nil
}

// Routes registers the endpoints. The paths are the ones the handlers see
// after any base path was stripped.
func (p *Provider) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /oidc/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /oidc/jwks", p.jwks)
	mux.HandleFunc("GET /oidc/authorize", p.authorize)
	mux.HandleFunc("POST /oidc/token", p.token)
	mux.HandleFunc("GET /oidc/userinfo", p.userinfo)
	mux.HandleFunc("POST /oidc/userinfo", p.userinfo)
}

// discovery lists what is supported, and only that: a client that reads this
// document never asks for something the provider would have to refuse.
func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                p.cfg.Issuer,
		"authorization_endpoint":                p.cfg.Issuer + "/authorize",
		"token_endpoint":                        p.cfg.Issuer + "/token",
		"userinfo_endpoint":                     p.cfg.Issuer + "/userinfo",
		"jwks_uri":                              p.cfg.Issuer + "/jwks",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "profile", "email"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported": []string{
			"sub", "iss", "aud", "exp", "iat", "auth_time", "nonce",
			"preferred_username", "name", "email", "email_verified",
		},
	})
}

// claims is what the provider says about an account, in the ID token and from
// the userinfo endpoint alike.
func claims(a Account) map[string]any {
	c := map[string]any{
		// The account id never changes and is never given to another account.
		"sub":                subject(a.ID),
		"preferred_username": a.Username,
		// Headboard never checks that a person controls an address, so it
		// never claims so. Whether Headscale keeps an unverified address is
		// Headscale's own setting.
		"email_verified": false,
	}

	if a.Name != "" {
		c["name"] = a.Name
	}
	if a.Email != "" {
		c["email"] = a.Email
	}

	return c
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
