// Package agent is headboard-agent: it pulls the SSH keys Headboard wants on
// this host's targets and writes them into authorized_keys.
package agent

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/jemang/headboard/internal/sshsync"
)

type Config struct {
	URL   string
	Token string
	// AllowUsers, when set, are the only unix users this agent writes keys
	// for. It is the host admin's own limit on what Headboard can reach here:
	// with it, a Headboard that has been taken over still cannot add a key to
	// an account outside the list. Empty means no limit.
	AllowUsers []string
	// RemoteUpdate lets Headboard tell this agent to fetch a new agent and
	// run it. Off unless the host says so: the binary is not signed, so
	// whoever controls Headboard would otherwise run code as root here.
	RemoteUpdate bool
}

// TakesRemoteUpdates reports whether Headboard may trigger an update. Never
// while AllowUsers is set: that list exists to limit what Headboard can reach
// on this host, and a binary Headboard chooses would walk straight past it.
func (c Config) TakesRemoteUpdates() bool {
	return c.RemoteUpdate && len(c.AllowUsers) == 0
}

// LoadConfig reads the key=value file the installer writes.
func LoadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()

	var c Config
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}

		switch k {
		case "url":
			c.URL = strings.TrimRight(v, "/")
		case "token":
			c.Token = v
		case "remote_update":
			c.RemoteUpdate = v == "yes"
		case "allow_users":
			for _, u := range strings.Split(v, ",") {
				if u = strings.TrimSpace(u); u != "" {
					c.AllowUsers = append(c.AllowUsers, u)
				}
			}
		}
	}

	return c, sc.Err()
}

// Validate refuses anything but HTTPS: whoever can alter a sync response can
// plant a login key on every target.
func (c Config) Validate() error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("url must be an https:// Headboard address")
	}

	if !strings.HasPrefix(c.Token, "hbk_") {
		return errors.New("token must be an hbk_ agent token")
	}

	// A misspelt name must stop the agent, not quietly allow nothing or
	// everything.
	for _, u := range c.AllowUsers {
		if !sshsync.ValidUnixUser(u) {
			return fmt.Errorf("allow_users has %q, which is not a unix user name", u)
		}
	}

	return nil
}
