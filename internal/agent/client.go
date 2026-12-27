package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jemang/headboard/internal/sshsync"
)

// ErrUnauthorized means the token was revoked or rotated. The agent stops;
// keys already written stay, because revoking an agent is not revoking access.
var ErrUnauthorized = errors.New("agent token rejected")

type Client struct {
	base  string
	token string
	http  *http.Client
	// Version, when set, is sent as the User-Agent, so Headboard knows what
	// the agent runs before its first report.
	Version string
}

func NewClient(base, token string, hc *http.Client) *Client {
	if hc == nil {
		// Longer than the longest wait a sync may ask for.
		hc = &http.Client{Timeout: 60 * time.Second}
	}

	c := *hc
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("refusing a redirect to a non-https URL")
		}
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}

		return nil
	}

	return &Client{base: strings.TrimRight(base, "/"), token: token, http: &c}
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if c.Version != "" {
		req.Header.Set("User-Agent", "headboard-agent/"+c.Version)
	}

	return c.http.Do(req)
}

// waitHeader is set by a Headboard that holds a sync open until something
// changes. An older one answers at once and must not be asked in a tight loop.
const waitHeader = "X-Headboard-Wait"

// SyncResult is one answer to a sync. Changed is false on 304, in which case
// Response is empty and ETag is the one that was sent.
type SyncResult struct {
	Response sshsync.SyncResponse
	ETag     string
	Changed  bool
	Waits    bool
}

// Sync asks for the desired state. With an ETag and a wait, Headboard holds
// the request for up to that long while nothing changed: the agent sleeps in
// the request instead of polling.
func (c *Client) Sync(ctx context.Context, etag string, wait time.Duration) (SyncResult, error) {
	same := SyncResult{ETag: etag}

	target := c.base + "/api/ssh/agent/sync"
	if etag != "" && wait >= time.Second {
		target += "?wait=" + strconv.Itoa(int(wait/time.Second))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return same, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	res, err := c.do(req)
	if err != nil {
		return same, err
	}
	defer res.Body.Close()

	same.Waits = res.Header.Get(waitHeader) != ""

	switch res.StatusCode {
	case http.StatusNotModified:
		return same, nil
	case http.StatusUnauthorized:
		return same, ErrUnauthorized
	case http.StatusOK:
	default:
		return same, fmt.Errorf("sync: %s", res.Status)
	}

	var resp sshsync.SyncResponse
	if err := decodeLimited(res.Body, &resp); err != nil {
		return same, fmt.Errorf("sync: %w", err)
	}
	if resp.Protocol != sshsync.Protocol {
		return same, fmt.Errorf("Headboard speaks protocol %d, this agent %d; reinstall the agent", resp.Protocol, sshsync.Protocol)
	}

	return SyncResult{Response: resp, ETag: res.Header.Get("ETag"), Changed: true, Waits: same.Waits}, nil
}

func (c *Client) Report(ctx context.Context, r sshsync.Report) error {
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/ssh/agent/report", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case res.StatusCode >= 300:
		return fmt.Errorf("report: %s", res.Status)
	}

	return nil
}

// maxJSON bounds what the agent reads from Headboard's JSON answers. A real
// sync is a few kilobytes per server.
var maxJSON int64 = 16 << 20

// decodeLimited refuses a body past maxJSON instead of decoding a truncated
// prefix of it.
func decodeLimited(r io.Reader, into any) error {
	body, err := io.ReadAll(io.LimitReader(r, maxJSON+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > maxJSON {
		return fmt.Errorf("answer is larger than %d bytes", maxJSON)
	}

	return json.Unmarshal(body, into)
}
