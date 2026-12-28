// Package config loads Headboard's runtime configuration from the environment.
//
// Everything Headboard needs to reach Headscale and its own database is
// supplied by env vars so the container stays the only artifact; there is no
// config file to mount.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jemang/headboard/internal/realip"
)

// Config is the fully-resolved configuration for one Headboard process.
type Config struct {
	// Addr is the listen address for the HTTP server.
	Addr string

	// HeadscaleURL is the base URL of the Headscale instance, without a
	// trailing slash (e.g. https://headscale.example.com).
	HeadscaleURL string

	// HeadscalePublicURL is the address *devices* use to reach Headscale, as
	// opposed to the address Headboard uses. They differ whenever Headboard
	// talks to Headscale over an internal name — a Docker network, a
	// Kubernetes service, localhost — and the enrolment command Headboard
	// prints has to carry the one a laptop can actually resolve.
	//
	// Empty means "same as HeadscaleURL", which is correct for a single-address
	// deployment and wrong in a way the Keys screen points out.
	HeadscalePublicURL string

	// HeadscaleAPIKey is an admin API key minted with
	// `headscale apikeys create`. It never leaves this process.
	HeadscaleAPIKey string

	// HeadscaleDebugKey is sent as ?debugkey= to the debug server, which
	// accepts it when it equals the file at Headscale's TS_DEBUG_KEY_PATH.
	// Without it, Headscale must trust Headboard's address instead
	// (TS_DEBUG_TRUSTED_CIDRS or TS_ALLOW_DEBUG_IP).
	HeadscaleDebugKey string

	// PollInterval is how often the tailnet snapshot is refreshed from
	// Headscale. Headscale exposes no event stream, so this is the staleness
	// bound for node online/offline state.
	PollInterval time.Duration

	// DatabaseURL is the SQLite file holding Headboard's own store (accounts,
	// sessions, audit log, policy revisions). A bare name is relative to the
	// working directory; the container image points it at the mounted volume.
	DatabaseURL string

	// TrustedProxies are the reverse proxies whose X-Forwarded-For is
	// believed. Empty means none: the direct peer is the client.
	TrustedProxies []netip.Prefix

	// PublicURL is where browsers reach Headboard, without a trailing
	// slash. The OIDC redirect is derived from it, so it must match what is
	// registered with the identity provider.
	PublicURL string

	// OIDCIssuer is the identity provider, ideally the same one Headscale
	// uses: identities are matched to Headscale users on issuer + subject,
	// which only lines up when both sides trust the same IdP.
	OIDCIssuer string

	OIDCClientID     string
	OIDCClientSecret string

	// Dev enables development behaviour: verbose logging, and proxying
	// unmatched routes to the Vite dev server instead of serving the
	// embedded SPA.
	Dev bool

	// DevUIProxy is the optional Vite dev server to proxy to when Dev is set.
	// An explicitly empty value keeps development behaviour but serves the
	// embedded UI, which is what the all-in-Docker development stack needs.
	DevUIProxy string

	// AdminEmail names the local owner created on first run.
	AdminEmail string

	// AdminReset sets a fresh random password on the local owner at startup
	// and prints it. The way back in when the password is lost or the
	// identity provider is misconfigured.
	AdminReset bool

	// AgentDir is where the image bundles headboard-agent binaries.
	AgentDir string

	// KeyReminder configures the SMTP relay for notification e-mail (off
	// unless HEADBOARD_SMTP_HOST is set) and the API key expiry check.
	KeyReminder KeyReminder

	// OIDCProvider is the built-in sign-in for Headscale: Headboard acting
	// as Headscale's OpenID Connect provider. Off unless a secret is set.
	OIDCProvider OIDCProvider

	// Passkeys is passkey (WebAuthn) sign-in, derived from PublicURL.
	Passkeys Passkeys

	// ServerOffline tunes the "server is offline" notification.
	ServerOffline ServerOffline
}

// ServerOffline tunes the notification for a device marked important that
// went offline. A marked laptop sleeps, so both values can be raised.
type ServerOffline struct {
	// After is how long the device must be offline before it is reported
	// (HEADBOARD_SERVER_OFFLINE_AFTER, default 30m, at least 5m).
	After time.Duration
	// MailCooldown is how long after an e-mail the next offline episode of
	// the same device is in-app only (HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN,
	// default 6h, 0 e-mails every episode).
	MailCooldown time.Duration
	// Problem lists the values that were not usable and fell back to their
	// default. Like a bad mail setting, it never stops Headboard.
	Problem string
}

const (
	defaultServerOfflineAfter        = 30 * time.Minute
	minServerOfflineAfter            = 5 * time.Minute
	defaultServerOfflineMailCooldown = 6 * time.Hour
)

// loadServerOffline reads the two settings; a bad one keeps its default.
func loadServerOffline(after, cooldown string) ServerOffline {
	s := ServerOffline{After: defaultServerOfflineAfter, MailCooldown: defaultServerOfflineMailCooldown}
	var problems []string

	if after = strings.TrimSpace(after); after != "" {
		d, err := time.ParseDuration(after)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("HEADBOARD_SERVER_OFFLINE_AFTER: %q is not a duration such as 30m or 2h; using 30m", after))
		case d < minServerOfflineAfter:
			problems = append(problems, fmt.Sprintf("HEADBOARD_SERVER_OFFLINE_AFTER: %s is below the 5m minimum; using 30m", d))
		default:
			s.After = d
		}
	}

	if cooldown = strings.TrimSpace(cooldown); cooldown != "" {
		d, err := time.ParseDuration(cooldown)
		if cooldown == "0" {
			d, err = 0, nil
		}
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN: %q is not a duration such as 6h, or 0; using 6h", cooldown))
		case d < 0:
			problems = append(problems, fmt.Sprintf("HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN: %s is negative; using 6h", d))
		default:
			s.MailCooldown = d
		}
	}

	s.Problem = strings.Join(problems, "; ")

	return s
}

// Passkeys is passkey sign-in. Nothing here is configured on its own: the
// relying party is the host browsers reach Headboard at, so it comes from
// HEADBOARD_PUBLIC_URL. Whether they are on is the passkeys setting
// (internal/settings), which can only turn on what the URL allows.
type Passkeys struct {
	Enabled bool
	// RPID is the WebAuthn relying party ID: the host of PublicURL, without
	// the port or a base path.
	RPID string
	// Origin is scheme://host[:port] of PublicURL, what the browser reports.
	Origin string
	// Problem is why passkeys are off when they were asked for, or when the
	// public URL cannot carry them. Like a bad mail setting, it never stops
	// Headboard: password and identity-provider sign-in keep working.
	Problem string
}

// KeyReminder is the SMTP relay for notification e-mail and the schedule of
// the API key expiry check.
type KeyReminder struct {
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	// SMTPPassword is a secret: environment only, never logged or shown.
	SMTPPassword string
	SMTPFrom     string
	// SMTPTLS is starttls (default), implicit, or none (HEADBOARD_DEV only).
	SMTPTLS string
	// Problem is why the SMTP settings were rejected. A bad mail setting
	// switches e-mail off instead of stopping Headboard.
	Problem string
}

// Enabled reports whether notification e-mail is configured and usable.
func (k KeyReminder) Enabled() bool { return k.SMTPHost != "" && k.Problem == "" }

// OIDCConfigured reports whether login is available. Headboard starts without
// it so an operator can reach the console and read the configuration error,
// rather than facing a process that exits.
func (c Config) OIDCConfigured() bool {
	return c.OIDCIssuer != "" && c.OIDCClientID != ""
}

// RedirectURL is the OIDC callback Headboard serves.
func (c Config) RedirectURL() string {
	return c.PublicURL + "/auth/callback"
}

// BasePath is the path Headboard is served under, without a trailing slash.
// Empty means the site root.
//
// It is derived from PublicURL rather than configured separately, because the
// two cannot legally disagree: the OIDC redirect is PublicURL + /auth/callback,
// so a deployment reached at https://host/manage has already had to say so
// there. A second variable would only add a way to get it wrong.
//
//	HEADBOARD_PUBLIC_URL=https://guard.example.com/manage
//	  → served under /manage, cookie scoped to /manage,
//	    redirect https://guard.example.com/manage/auth/callback
func (c Config) BasePath() string {
	u, err := url.Parse(c.PublicURL)
	if err != nil {
		return ""
	}

	return strings.TrimRight(u.Path, "/")
}

// SecureCookies reports whether the session cookie may be marked Secure, which
// depends on Headboard being reached over HTTPS.
func (c Config) SecureCookies() bool {
	return strings.HasPrefix(c.PublicURL, "https://")
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Addr:              env("HEADBOARD_ADDR", ":3000"),
		HeadscaleURL:      strings.TrimRight(os.Getenv("HEADSCALE_URL"), "/"),
		HeadscaleAPIKey:   os.Getenv("HEADSCALE_API_KEY"),
		HeadscaleDebugKey: os.Getenv("HEADSCALE_DEBUG_KEY"),
		DatabaseURL:       env("DATABASE_URL", "headboard.db"),
		AdminEmail:        env("HEADBOARD_ADMIN_EMAIL", "admin@headboard.local"),
		AdminReset:        envBool("HEADBOARD_ADMIN_RESET", false),
		PublicURL:         strings.TrimRight(env("HEADBOARD_PUBLIC_URL", "http://127.0.0.1:3000"), "/"),
		OIDCIssuer:        os.Getenv("OIDC_ISSUER"),
		OIDCClientID:      os.Getenv("OIDC_CLIENT_ID"),
		OIDCClientSecret:  os.Getenv("OIDC_CLIENT_SECRET"),
		Dev:               envBool("HEADBOARD_DEV", false),
		DevUIProxy:        devUIProxy(),
		AgentDir:          env("HEADBOARD_AGENT_DIR", "/usr/local/share/headboard/agent"),
	}

	poll, err := time.ParseDuration(env("HEADBOARD_POLL_INTERVAL", "5s"))
	if err != nil {
		return Config{}, fmt.Errorf("HEADBOARD_POLL_INTERVAL: %w", err)
	}
	c.PollInterval = poll

	proxies, err := realip.Parse(os.Getenv("HEADBOARD_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, fmt.Errorf("HEADBOARD_TRUSTED_PROXIES: %w", err)
	}
	c.TrustedProxies = proxies

	// Devices reach Headscale at the same address Headboard does unless told
	// otherwise, which is the common single-address case.
	c.HeadscalePublicURL = strings.TrimRight(os.Getenv("HEADSCALE_PUBLIC_URL"), "/")
	if c.HeadscalePublicURL == "" {
		c.HeadscalePublicURL = c.HeadscaleURL
	}

	reminder, err := loadKeyReminder()
	if err != nil {
		return Config{}, err
	}
	if reminder.SMTPHost != "" && reminder.Problem == "" {
		if problems := reminder.smtpProblems(c.Dev); len(problems) > 0 {
			reminder.Problem = errors.Join(problems...).Error()
		}
	}
	c.KeyReminder = reminder
	// "on": whether the URL can carry passkeys. The passkeys setting decides
	// whether they are used.
	c.Passkeys = loadPasskeys(c.PublicURL, "on")
	c.ServerOffline = loadServerOffline(os.Getenv("HEADBOARD_SERVER_OFFLINE_AFTER"), os.Getenv("HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN"))
	c.OIDCProvider = loadOIDCProvider(os.Getenv("HEADBOARD_OIDC_PROVIDER_SECRET"), os.Getenv("HEADBOARD_OIDC_PROVIDER_CLIENT_ID"),
		c.PublicURL, os.Getenv("HEADSCALE_PUBLIC_URL"))

	return c, c.validate()
}

// OIDCProvider is the built-in sign-in for Headscale.
type OIDCProvider struct {
	Enabled bool
	// ClientID and Secret are what Headscale presents. The secret exists only
	// in the environment and is never stored or shown.
	ClientID string
	Secret   string
	// Issuer is PublicURL + /oidc: what Headscale's oidc.issuer must be.
	Issuer string
	// RedirectURI is Headscale's callback, the only address a sign-in may
	// return to.
	RedirectURI string
	// Problem says why it is off although a secret was given.
	Problem string
}

// minProviderSecret is the shortest client secret accepted. Headboard cannot
// tell a random secret from a typed one, so the documents say to generate it.
const minProviderSecret = 32

// loadOIDCProvider decides whether the built-in sign-in for Headscale is on.
//
// Setting the secret turns it on. A setup that could not work turns it off
// with a reason and never stops Headboard from starting, like passkeys on a
// URL that cannot carry them.
//
// headscalePublicURL is HEADSCALE_PUBLIC_URL as given, not the value Load
// falls back to: that fallback is the address Headboard itself uses, often an
// internal one, and a browser must be sent to the public one.
func loadOIDCProvider(secret, clientID, publicURL, headscalePublicURL string) OIDCProvider {
	if secret == "" {
		return OIDCProvider{}
	}

	if len(secret) < minProviderSecret {
		return OIDCProvider{Problem: fmt.Sprintf(
			"HEADBOARD_OIDC_PROVIDER_SECRET must be at least %d characters; generate one with: openssl rand -hex 32", minProviderSecret)}
	}

	headscalePublicURL = strings.TrimRight(strings.TrimSpace(headscalePublicURL), "/")

	u, err := url.Parse(headscalePublicURL)
	if headscalePublicURL == "" || err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return OIDCProvider{Problem: "HEADSCALE_PUBLIC_URL must be set to the address devices use for Headscale (its server_url); " +
			"sign-in returns the browser to that address"}
	}

	if clientID = strings.TrimSpace(clientID); clientID == "" {
		clientID = "headscale"
	}

	return OIDCProvider{
		Enabled:     true,
		ClientID:    clientID,
		Secret:      secret,
		Issuer:      publicURL + "/oidc",
		RedirectURI: headscalePublicURL + "/oidc/callback",
	}
}

// loadPasskeys decides whether passkey sign-in is on.
//
// Unset means on when the public URL can carry passkeys: https, or plain http
// on localhost, which browsers treat as secure. WebAuthn refuses an IP address
// as the relying party ID, so http://127.0.0.1 and a LAN address get passkeys
// off with a reason, never a failed start.
func loadPasskeys(publicURL, mode string) Passkeys {
	explicit := false
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "":
	case "on", "true", "1", "yes":
		explicit = true
	case "off", "false", "0", "no":
		return Passkeys{}
	default:
		return Passkeys{Problem: fmt.Sprintf("HEADBOARD_PASSKEYS: want on or off, got %q", mode)}
	}

	u, err := url.Parse(publicURL)
	if err != nil || u.Hostname() == "" {
		return Passkeys{Problem: "HEADBOARD_PUBLIC_URL is not an absolute URL"}
	}

	host := u.Hostname()
	local := host == "localhost" || strings.HasSuffix(host, ".localhost")

	var problem string
	switch {
	case isIP(host):
		problem = fmt.Sprintf("HEADBOARD_PUBLIC_URL uses the IP address %s; passkeys need a host name (in development browse http://localhost:<port> and set it as the public URL)", host)
	case u.Scheme == "https":
	case u.Scheme == "http" && local:
	default:
		problem = "passkeys need HEADBOARD_PUBLIC_URL to use https (or http://localhost in development)"
	}

	if problem != "" {
		if !explicit {
			problem += "; set HEADBOARD_PASSKEYS=off to silence this"
		}

		return Passkeys{Problem: problem}
	}

	return Passkeys{Enabled: true, RPID: host, Origin: u.Scheme + "://" + u.Host}
}

func isIP(host string) bool {
	_, err := netip.ParseAddr(strings.Trim(host, "[]"))

	return err == nil
}

func loadKeyReminder() (KeyReminder, error) {
	k := KeyReminder{
		SMTPHost:     strings.TrimSpace(os.Getenv("HEADBOARD_SMTP_HOST")),
		SMTPUsername: os.Getenv("HEADBOARD_SMTP_USERNAME"),
		SMTPPassword: os.Getenv("HEADBOARD_SMTP_PASSWORD"),
		SMTPFrom:     strings.TrimSpace(os.Getenv("HEADBOARD_SMTP_FROM")),
		SMTPTLS:      strings.ToLower(env("HEADBOARD_SMTP_TLS", "starttls")),
	}

	defaultPort := "587"
	if k.SMTPTLS == "implicit" {
		defaultPort = "465"
	}
	port, err := strconv.Atoi(env("HEADBOARD_SMTP_PORT", defaultPort))
	if err != nil {
		k.Problem = fmt.Sprintf("HEADBOARD_SMTP_PORT: %v", err)
	}
	k.SMTPPort = port

	return k, nil
}

func devUIProxy() string {
	if value, ok := os.LookupEnv("HEADBOARD_DEV_UI_PROXY"); ok {
		return strings.TrimRight(value, "/")
	}

	return "http://127.0.0.1:5173"
}

func (c Config) validate() error {
	var errs []error

	if c.HeadscaleURL == "" {
		errs = append(errs, errors.New("HEADSCALE_URL is required"))
	} else if u, err := url.Parse(c.HeadscaleURL); err != nil {
		errs = append(errs, fmt.Errorf("HEADSCALE_URL: %w", err))
	} else if u.Scheme != "http" && u.Scheme != "https" {
		errs = append(errs, fmt.Errorf("HEADSCALE_URL: want http or https scheme, got %q", u.Scheme))
	}

	if c.HeadscaleAPIKey == "" {
		errs = append(errs, errors.New("HEADSCALE_API_KEY is required (headscale apikeys create)"))
	}

	if c.PollInterval < time.Second {
		errs = append(errs, fmt.Errorf("HEADBOARD_POLL_INTERVAL: %s is too aggressive, minimum 1s", c.PollInterval))
	}

	if u, err := url.Parse(c.PublicURL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("HEADBOARD_PUBLIC_URL: %q is not an absolute URL", c.PublicURL))
	} else if !c.Dev && u.Scheme != "https" {
		errs = append(errs, errors.New("HEADBOARD_PUBLIC_URL must use https outside HEADBOARD_DEV=true"))
	}

	// Half-configured OIDC is worse than none: it looks like login should
	// work and fails at the redirect.
	if c.OIDCIssuer != "" || c.OIDCClientID != "" || c.OIDCClientSecret != "" {
		if c.OIDCIssuer == "" {
			errs = append(errs, errors.New("OIDC_ISSUER is required when any OIDC_* variable is set"))
		}

		if c.OIDCClientID == "" {
			errs = append(errs, errors.New("OIDC_CLIENT_ID is required when any OIDC_* variable is set"))
		}
	}

	return errors.Join(errs...)
}

// smtpProblems lists what is wrong with the SMTP settings. They are not
// fatal: Load records them in Problem and e-mail stays off.
func (k KeyReminder) smtpProblems(dev bool) []error {
	var errs []error

	if k.SMTPPort < 1 || k.SMTPPort > 65535 {
		errs = append(errs, fmt.Errorf("HEADBOARD_SMTP_PORT: %d is not a port", k.SMTPPort))
	}

	switch k.SMTPTLS {
	case "starttls", "implicit":
	case "none":
		if !dev {
			errs = append(errs, errors.New("HEADBOARD_SMTP_TLS=none is allowed only with HEADBOARD_DEV=true"))
		}
	default:
		errs = append(errs, fmt.Errorf("HEADBOARD_SMTP_TLS: want starttls or implicit, got %q", k.SMTPTLS))
	}

	if _, err := mail.ParseAddress(k.SMTPFrom); err != nil {
		if k.SMTPFrom == "" {
			errs = append(errs, errors.New("HEADBOARD_SMTP_FROM is required when HEADBOARD_SMTP_HOST is set (e.g. Headboard <headboard@example.com>)"))
		} else {
			errs = append(errs, fmt.Errorf("HEADBOARD_SMTP_FROM %q is not a valid address: use Name <user@example.com> or user@example.com, without quotes, a comma or a trailing comment", k.SMTPFrom))
		}
	}

	if k.SMTPPassword != "" && k.SMTPUsername == "" {
		errs = append(errs, errors.New("HEADBOARD_SMTP_USERNAME is required when HEADBOARD_SMTP_PASSWORD is set"))
	}

	return errs
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}

func envBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}

	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}

	return b
}
