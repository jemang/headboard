package hs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"
)

// Debug reads Headscale's debug server for what the REST API leaves out.
//
// The v0.29.x REST API returns no hostinfo, so it cannot say which Tailscale
// version a node runs. The debug server's /debug/nodestore can: it dumps every
// node with its full Hostinfo. It is not a stable API, so this client reads only
// the one field it needs and treats anything else as an error. Replace it with
// v0.30's /api/v2/devices once Headboard is built against v0.30.
type Debug struct {
	baseURL string
	key     string
	client  *http.Client
}

// NewDebug returns a client for the debug server at baseURL (Headscale's
// metrics_listen_addr).
//
// The /debug/<page> handlers are guarded by Tailscale's tsweb.Protected, not
// by Headscale's private-network allowance: they answer loopback and tailnet
// addresses, TS_ALLOW_DEBUG_IP / TS_DEBUG_TRUSTED_CIDRS set on Headscale, or a
// ?debugkey= equal to the file at Headscale's TS_DEBUG_KEY_PATH. key is that
// debug key; empty relies on Headscale trusting Headboard's address.
func NewDebug(baseURL, key string, timeout time.Duration) *Debug {
	return &Debug{
		baseURL: strings.TrimRight(baseURL, "/"),
		key:     key,
		client: &http.Client{
			Timeout: timeout,
			// A redirect would carry the debug key in the URL to wherever
			// it points.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// ClientVersions returns each node's Tailscale client version as the client
// reported it (Hostinfo.IPNVersion, e.g. "1.106.4-t88274021a-g0d21e28df").
// A node that has never sent hostinfo is absent from the map.
func (d *Debug) ClientVersions(ctx context.Context) (map[types.NodeID]string, error) {
	target := d.baseURL + "/debug/nodestore"
	if d.key != "" {
		target += "?debugkey=" + url.QueryEscape(d.key)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}

	// Without this header the endpoint answers in plain text.
	req.Header.Set("Accept", "application/json")

	resp, err := d.client.Do(req)
	if err != nil {
		// *url.Error quotes the full URL, debug key included; keep only
		// the cause so the key never reaches a log line.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}

		return nil, fmt.Errorf("headscale debug /debug/nodestore: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))

		return nil, fmt.Errorf("headscale debug /debug/nodestore: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var nodes map[string]struct {
		Hostinfo *struct {
			IPNVersion string
		}
	}

	if err := json.NewDecoder(resp.Body).Decode(&nodes); err != nil {
		return nil, fmt.Errorf("headscale debug /debug/nodestore: decode: %w", err)
	}

	out := make(map[types.NodeID]string, len(nodes))

	for key, n := range nodes {
		id, err := strconv.ParseUint(key, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("headscale debug /debug/nodestore: node id %q: %w", key, err)
		}

		if n.Hostinfo != nil && n.Hostinfo.IPNVersion != "" {
			out[types.NodeID(id)] = n.Hostinfo.IPNVersion
		}
	}

	return out, nil
}
