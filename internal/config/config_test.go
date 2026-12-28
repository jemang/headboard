package config

import (
	"strings"
	"testing"
	"time"
)

func TestValidatePublicURLRequiresHTTPSOutsideDevelopment(t *testing.T) {
	for _, tt := range []struct {
		name      string
		publicURL string
		dev       bool
		wantErr   bool
	}{
		{"production http", "http://headboard.example", false, true},
		{"production https", "https://headboard.example", false, false},
		{"development http", "http://127.0.0.1:3000", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				HeadscaleURL:    "https://headscale.example",
				HeadscaleAPIKey: "test-key",
				PollInterval:    5 * time.Second,
				PublicURL:       tt.publicURL,
				Dev:             tt.dev,
			}
			if err := cfg.validate(); (err != nil) != tt.wantErr {
				t.Fatalf("validate() error = %v, wantErr=%v", err, tt.wantErr)
			}
		})
	}
}

func TestDevUIProxyAllowsExplicitEmptyOverride(t *testing.T) {
	t.Setenv("HEADBOARD_DEV_UI_PROXY", "")
	if got := devUIProxy(); got != "" {
		t.Fatalf("devUIProxy() = %q, want embedded UI", got)
	}
}

func TestLoadPreservesOIDCIssuerTrailingSlash(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")
	t.Setenv("OIDC_ISSUER", "https://auth.example/application/o/headscale/")
	t.Setenv("OIDC_CLIENT_ID", "headboard")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got, want := cfg.OIDCIssuer, "https://auth.example/application/o/headscale/"; got != want {
		t.Fatalf("OIDCIssuer = %q, want %q", got, want)
	}
}

// A deployment behind a proxy at /manage has to say so in HEADBOARD_PUBLIC_URL
// anyway, because the OIDC redirect is derived from it. BasePath reads it back
// out rather than adding a second variable that could disagree.
func TestBasePathComesFromThePublicURL(t *testing.T) {
	for _, tc := range []struct{ publicURL, want string }{
		{"https://guard.example.com", ""},
		{"https://guard.example.com/", ""},
		{"https://guard.example.com/manage", "/manage"},
		{"https://guard.example.com/manage/", "/manage"},
		{"http://127.0.0.1:3000/a/b/", "/a/b"},
		{"://nonsense", ""},
	} {
		c := Config{PublicURL: tc.publicURL}
		if got := c.BasePath(); got != tc.want {
			t.Errorf("BasePath(%q) = %q, want %q", tc.publicURL, got, tc.want)
		}
	}
}

func TestTrustedProxies(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "k")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")

	t.Setenv("HEADBOARD_TRUSTED_PROXIES", "")
	if c, err := Load(); err != nil || len(c.TrustedProxies) != 0 {
		t.Errorf("default = %v, %v; want no trusted proxies", c.TrustedProxies, err)
	}

	t.Setenv("HEADBOARD_TRUSTED_PROXIES", "172.16.0.0/12, 127.0.0.1")
	if c, err := Load(); err != nil || len(c.TrustedProxies) != 2 {
		t.Errorf("two entries = %v, %v", c.TrustedProxies, err)
	}

	t.Setenv("HEADBOARD_TRUSTED_PROXIES", "proxy.example")
	if _, err := Load(); err == nil {
		t.Error("a hostname was accepted; it must fail at startup, not trust nothing silently")
	}
}

func TestKeyReminderOffByDefault(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.KeyReminder.Enabled() {
		t.Error("key reminders enabled without HEADBOARD_SMTP_HOST")
	}
}

func TestKeyReminderConfig(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")
	t.Setenv("HEADBOARD_SMTP_HOST", "smtp.example.com")
	t.Setenv("HEADBOARD_SMTP_FROM", "Headboard <headboard@example.com>")
	t.Setenv("HEADBOARD_SMTP_USERNAME", "headboard")
	t.Setenv("HEADBOARD_SMTP_PASSWORD", "not-a-real-password")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	k := c.KeyReminder
	if !k.Enabled() || k.SMTPPort != 587 || k.SMTPTLS != "starttls" {
		t.Errorf("defaults = %+v", k)
	}

	t.Setenv("HEADBOARD_SMTP_TLS", "implicit")
	if c, err = Load(); err != nil || c.KeyReminder.SMTPPort != 465 {
		t.Errorf("implicit TLS default port = %d, err %v", c.KeyReminder.SMTPPort, err)
	}
}

func TestKeyReminderValidation(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")
	t.Setenv("HEADBOARD_SMTP_HOST", "smtp.example.com")
	t.Setenv("HEADBOARD_SMTP_PASSWORD", "not-a-real-password")
	t.Setenv("HEADBOARD_SMTP_TLS", "none")

	c, err := Load()
	if err != nil {
		t.Fatalf("a bad mail setting must not stop Headboard: %v", err)
	}
	if c.KeyReminder.Enabled() {
		t.Error("e-mail stayed on with unusable SMTP settings")
	}
	for _, want := range []string{"HEADBOARD_SMTP_FROM", "HEADBOARD_SMTP_USERNAME", "HEADBOARD_SMTP_TLS=none"} {
		if !strings.Contains(c.KeyReminder.Problem, want) {
			t.Errorf("problem %q does not mention %s", c.KeyReminder.Problem, want)
		}
	}
	if strings.Contains(c.KeyReminder.Problem, "not-a-real-password") {
		t.Error("the SMTP password leaked into the problem text")
	}
}

func TestKeyReminderBadFromDoesNotStopStart(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")
	t.Setenv("HEADBOARD_SMTP_HOST", "smtp.example.com")
	t.Setenv("HEADBOARD_SMTP_FROM", `"Headboard <headboard@example.com>"`)
	t.Setenv("HEADBOARD_SMTP_PORT", "not-a-port")

	c, err := Load()
	if err != nil {
		t.Fatalf("a bad mail setting must not stop Headboard: %v", err)
	}
	if c.KeyReminder.Enabled() || c.KeyReminder.Problem == "" {
		t.Errorf("want e-mail off with a reason, got enabled=%v problem=%q", c.KeyReminder.Enabled(), c.KeyReminder.Problem)
	}
}

func TestPasskeysFollowThePublicURL(t *testing.T) {
	for _, tt := range []struct {
		name, publicURL, mode string
		on                    bool
		rpID, origin          string
		problem               bool
	}{
		{"https host", "https://headboard.example.com", "", true, "headboard.example.com", "https://headboard.example.com", false},
		{"https under a path", "https://headboard.example.com/manage", "", true, "headboard.example.com", "https://headboard.example.com", false},
		{"https with a port", "https://headboard.example.com:8443", "", true, "headboard.example.com", "https://headboard.example.com:8443", false},
		{"localhost", "http://localhost:3000", "", true, "localhost", "http://localhost:3000", false},
		{"loopback IP", "http://127.0.0.1:3000", "", false, "", "", true},
		{"LAN IP over https", "https://192.0.2.10", "", false, "", "", true},
		{"IPv6", "http://[::1]:3000", "", false, "", "", true},
		{"plain http host", "http://headboard.example.com", "", false, "", "", true},
		{"explicit off", "https://headboard.example.com", "off", false, "", "", false},
		{"explicit on with an IP", "http://192.0.2.10:3000", "on", false, "", "", true},
		{"nonsense mode", "https://headboard.example.com", "maybe", false, "", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := loadPasskeys(tt.publicURL, tt.mode)
			if got.Enabled != tt.on || got.RPID != tt.rpID || got.Origin != tt.origin || (got.Problem != "") != tt.problem {
				t.Errorf("loadPasskeys(%q, %q) = %+v", tt.publicURL, tt.mode, got)
			}
		})
	}
}

// A public URL that cannot carry passkeys turns them off with a reason; it
// never stops Headboard from starting.
func TestBadPasskeyConfigDoesNotStopStart(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://headscale.example")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_DEV", "true")
	t.Setenv("HEADBOARD_PUBLIC_URL", "http://192.0.2.10:3000")
	t.Setenv("HEADBOARD_PASSKEYS", "on")

	c, err := Load()
	if err != nil {
		t.Fatalf("a bad passkey setting must not stop Headboard: %v", err)
	}
	if c.Passkeys.Enabled || !strings.Contains(c.Passkeys.Problem, "192.0.2.10") {
		t.Errorf("want passkeys off naming the IP, got %+v", c.Passkeys)
	}
}

func TestServerOfflineSettings(t *testing.T) {
	for _, tt := range []struct {
		name, after, cooldown string
		wantAfter, wantCool   time.Duration
		problem               string
	}{
		{"defaults", "", "", 30 * time.Minute, 6 * time.Hour, ""},
		{"set", "2h", "12h", 2 * time.Hour, 12 * time.Hour, ""},
		{"zero cooldown e-mails every time", "", "0", 30 * time.Minute, 0, ""},
		{"the minimum", "5m", "0s", 5 * time.Minute, 0, ""},
		{"below the minimum", "1m", "", 30 * time.Minute, 6 * time.Hour, "below the 5m minimum"},
		{"not a duration", "soon", "often", 30 * time.Minute, 6 * time.Hour, "HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN"},
		{"negative cooldown", "", "-1h", 30 * time.Minute, 6 * time.Hour, "negative"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := loadServerOffline(tt.after, tt.cooldown)
			if got.After != tt.wantAfter || got.MailCooldown != tt.wantCool {
				t.Errorf("got %s / %s, want %s / %s", got.After, got.MailCooldown, tt.wantAfter, tt.wantCool)
			}
			if (tt.problem == "") != (got.Problem == "") || !strings.Contains(got.Problem, tt.problem) {
				t.Errorf("problem %q, want %q", got.Problem, tt.problem)
			}
		})
	}
}

// A bad value is a warning, never a failed start.
func TestBadServerOfflineSettingDoesNotStopStart(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "https://hs.example.com")
	t.Setenv("HEADSCALE_API_KEY", "fake-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example.com")
	t.Setenv("HEADBOARD_SERVER_OFFLINE_AFTER", "30")
	t.Setenv("HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN", "1m")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.ServerOffline.After != 30*time.Minute || c.ServerOffline.MailCooldown != time.Minute || c.ServerOffline.Problem == "" {
		t.Errorf("got %+v", c.ServerOffline)
	}
}

func TestOIDCProvider(t *testing.T) {
	secret := strings.Repeat("s", 32)

	tests := []struct {
		label                       string
		secret, clientID, headscale string
		enabled                     bool
		problem                     string
	}{
		{label: "no secret", headscale: "https://h.example.com"},
		{label: "short secret", secret: strings.Repeat("s", 31), headscale: "https://h.example.com", problem: "at least 32 characters"},
		{label: "no headscale address", secret: secret, problem: "HEADSCALE_PUBLIC_URL"},
		{label: "not an address", secret: secret, headscale: "h.example.com", problem: "HEADSCALE_PUBLIC_URL"},
		{label: "on", secret: secret, headscale: "https://h.example.com/", enabled: true},
		{label: "own client id", secret: secret, clientID: "hs", headscale: "https://h.example.com", enabled: true},
	}

	for _, tt := range tests {
		got := loadOIDCProvider(tt.secret, tt.clientID, "https://h.example.com/manage", tt.headscale)

		if got.Enabled != tt.enabled || !strings.Contains(got.Problem, tt.problem) || (tt.problem == "") != (got.Problem == "") {
			t.Errorf("%s: enabled=%v problem=%q, want enabled=%v problem containing %q", tt.label, got.Enabled, got.Problem, tt.enabled, tt.problem)
		}
		if !got.Enabled {
			if got.Secret != "" || got.Issuer != "" {
				t.Errorf("%s: an off provider carries settings: %+v", tt.label, got)
			}

			continue
		}

		wantID := tt.clientID
		if wantID == "" {
			wantID = "headscale"
		}
		if got.Issuer != "https://h.example.com/manage/oidc" || got.RedirectURI != "https://h.example.com/oidc/callback" || got.ClientID != wantID {
			t.Errorf("%s: %+v", tt.label, got)
		}
	}
}

// The fallback for HEADSCALE_PUBLIC_URL is the address Headboard itself uses,
// which a browser often cannot reach. The provider must not be built on it.
func TestOIDCProviderNeedsTheHeadscaleAddressSetExplicitly(t *testing.T) {
	t.Setenv("HEADSCALE_URL", "http://headscale:8080")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://headboard.example")
	t.Setenv("HEADBOARD_OIDC_PROVIDER_SECRET", strings.Repeat("s", 32))
	t.Setenv("HEADSCALE_PUBLIC_URL", "")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.OIDCProvider.Enabled || !strings.Contains(c.OIDCProvider.Problem, "HEADSCALE_PUBLIC_URL") {
		t.Errorf("provider = %+v, want off and naming HEADSCALE_PUBLIC_URL", c.OIDCProvider)
	}

	t.Setenv("HEADSCALE_PUBLIC_URL", "https://hs.example")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.OIDCProvider.Enabled || c.OIDCProvider.RedirectURI != "https://hs.example/oidc/callback" || c.OIDCProvider.Issuer != "https://headboard.example/oidc" {
		t.Errorf("provider = %+v, want on", c.OIDCProvider)
	}
}
