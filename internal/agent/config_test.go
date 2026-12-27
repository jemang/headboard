package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigAndValidate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("url=https://hb.example\ntoken=hbk_abc\n"), 0o600)

	c, err := LoadConfig(p)
	if err != nil || c.URL != "https://hb.example" || c.Token != "hbk_abc" {
		t.Fatalf("LoadConfig = %+v, %v", c, err)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []Config{
		{URL: "http://hb.example", Token: "hbk_abc"},
		{URL: "http://100.64.0.1", Token: "hbk_abc"},
		{URL: "https://hb.example", Token: "abc"},
		{URL: "", Token: "hbk_abc"},
	} {
		if bad.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestLoadConfigReadsTheAllowList(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("url=https://hb.example\ntoken=hbk_abc\nallow_users= deploy, sysadmin ,\n"), 0o600)

	c, err := LoadConfig(p)
	if err != nil || len(c.AllowUsers) != 2 || c.AllowUsers[0] != "deploy" || c.AllowUsers[1] != "sysadmin" {
		t.Fatalf("LoadConfig = %+v, %v", c, err)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}

	c.AllowUsers = []string{"deploy", "Not A User"}
	if c.Validate() == nil {
		t.Fatal("accepted a name that is not a unix user")
	}
}

// Remote update is the host's choice, spelt out, and never alongside a list
// that limits what Headboard may reach.
func TestRemoteUpdateIsOffUnlessTheHostSaysYes(t *testing.T) {
	load := func(extra string) Config {
		t.Helper()

		p := filepath.Join(t.TempDir(), "config")
		os.WriteFile(p, []byte("url=https://hb.example\ntoken=hbk_abc\n"+extra), 0o600)

		c, err := LoadConfig(p)
		if err != nil {
			t.Fatal(err)
		}

		return c
	}

	for extra, want := range map[string]bool{
		"":                     false,
		"remote_update=yes\n":  true,
		"remote_update=no\n":   false,
		"remote_update=true\n": false,
		"remote_update=yes\nallow_users=deploy\n": false,
	} {
		if got := load(extra).TakesRemoteUpdates(); got != want {
			t.Errorf("config %q: TakesRemoteUpdates = %v, want %v", extra, got, want)
		}
	}
}
