package main

import (
	"context"
	"fmt"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/settings"
	"github.com/jemang/headboard/internal/tailnet"
)

// debugSource reads client versions from the Headscale debug server the
// settings currently name. Only the watcher's poll calls it, one call at a
// time, so it needs no lock.
type debugSource struct {
	settings *settings.Service
	key      string
	timeout  time.Duration
	// headscaleHost is HEADSCALE_URL's host. A debug URL saved on the
	// Settings page must point at it, so a changed setting can never send
	// the debug key somewhere else; one set in the environment is the
	// operator's own and is trusted.
	headscaleHost string

	url    string
	client *hs.Debug
}

func (d *debugSource) ClientVersions(ctx context.Context) (map[types.NodeID]string, error) {
	u := d.settings.String(settings.HeadscaleDebugURL)
	if u == "" {
		return nil, tailnet.ErrClientVersionsOff
	}
	if d.settings.View(settings.HeadscaleDebugURL).Source == settings.FromSaved && !settings.SameHost(u, d.headscaleHost) {
		return nil, fmt.Errorf("the saved debug URL %s is not on the Headscale host %s; refusing to send the debug key there", u, d.headscaleHost)
	}

	if u != d.url || d.client == nil {
		d.url, d.client = u, hs.NewDebug(u, d.key, d.timeout)
	}

	return d.client.ClientVersions(ctx)
}

// passkeysUnavailable is the reason passkeys cannot be turned on, for the
// Settings page; empty when the public URL carries them.
func passkeysUnavailable(a interface{ PasskeysAvailable() bool }, problem string) string {
	if a.PasskeysAvailable() {
		return ""
	}
	if problem == "" {
		return "the public URL cannot carry passkeys"
	}

	return problem
}
