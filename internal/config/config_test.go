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
	if !k.Enabled() || k.SMTPPort != 587 || k.SMTPTLS != "starttls" || k.Interval != time.Hour || k.AllKeys {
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

	_, err := Load()
	if err == nil {
		t.Fatal("want errors")
	}
	for _, want := range []string{"HEADBOARD_SMTP_FROM", "HEADBOARD_SMTP_USERNAME", "HEADBOARD_SMTP_TLS=none"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
	if strings.Contains(err.Error(), "not-a-real-password") {
		t.Error("the SMTP password leaked into an error")
	}
}
