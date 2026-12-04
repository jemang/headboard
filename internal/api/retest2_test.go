package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/tailnet"
)

// fixedClient answers every read with what the test set: an error, or a user
// list.
type fixedClient struct {
	err   error
	users []types.User
}

func (c fixedClient) Version(context.Context) (hs.Version, error) { return hs.Version{}, c.err }
func (c fixedClient) ListNodes(context.Context) ([]types.Node, error) {
	return nil, c.err
}
func (c fixedClient) ListUsers(context.Context) ([]types.User, error) { return c.users, c.err }
func (c fixedClient) Policy(context.Context) (hs.Policy, error)       { return hs.Policy{}, c.err }

func rigWith(t *testing.T, c hs.Client, versions VersionSource) (humatest.TestAPI, context.Context) {
	t.Helper()
	st := openAccountStore(t)
	w := tailnet.New(c, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.Refresh(t.Context())
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Sessions: &fakeSessions{}, Tailnet: w, Versions: versions})
	}

	admin := localAdmin(t, st, "246813")

	return api, auth.WithPrincipal(t.Context(), auth.Principal{User: admin, SudoUntil: time.Now().Add(time.Minute)})
}

// Retest 2 item 27: before the first good poll, GET /api/devices answered
// with the raw dial error, which names Headscale's internal host and port.
func TestColdStartDevicesHidesTheHeadscaleAddress(t *testing.T) {
	dial := &url.Error{Op: "Get", URL: "http://headscale.internal:8080/api/v1/node", Err: errors.New("dial tcp 10.9.9.9:8080: connect: connection refused")}
	api, ctx := rigWith(t, fixedClient{err: dial}, nil)

	resp := api.DoCtx(ctx, http.MethodGet, "/api/devices")
	body := resp.Body.String()
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d: %s", resp.Code, body)
	}
	if !strings.Contains(body, "Headscale has not answered yet. The list will appear after the first successful check.") {
		t.Errorf("body %s, want the plain sentence", body)
	}
	for _, leak := range []string{"headscale.internal", "8080", "10.9.9.9", "dial tcp", "/api/v1"} {
		if strings.Contains(body, leak) {
			t.Errorf("body leaks %q: %s", leak, body)
		}
	}
}

// Retest 2 item 31: "a Headscale user named alice already exists; ... from
// the accounts table".
func TestDuplicateUserNameIsAPlainSentence(t *testing.T) {
	api, ctx := rigWith(t, fixedClient{users: []types.User{{Name: "alice"}}}, nil)

	resp := api.DoCtx(ctx, http.MethodPost, "/api/users", map[string]any{"name": "Alice"})
	body := resp.Body.String()
	if resp.Code != http.StatusConflict {
		t.Fatalf("status %d: %s", resp.Code, body)
	}

	var problem struct{ Detail string }
	if err := json.Unmarshal(resp.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem.Detail == "" || !unicode.IsUpper([]rune(problem.Detail)[0]) || strings.Contains(problem.Detail, "table") {
		t.Errorf("detail %q: want a capitalised sentence with no table names", problem.Detail)
	}
	if !strings.Contains(problem.Detail, "already a user named Alice") {
		t.Errorf("detail %q", problem.Detail)
	}
}

type versionsAt struct {
	p     hs.Probe
	known bool
}

func (v *versionsAt) Current() (hs.Probe, bool) { return v.p, v.known }

// Retest 2 item 29: /api/health kept the startup probe until a restart.
func TestHealthFollowsTheLatestVersionProbe(t *testing.T) {
	v := &versionsAt{}
	api, _ := rigWith(t, fixedClient{}, v)

	if got := api.Get("/api/health").Body.String(); !strings.Contains(got, `"headscaleServerVersion":""`) {
		t.Errorf("unknown: %s", got)
	}

	v.p, v.known = hs.Probe{Server: "v0.28.0", CompiledAgainst: "v0.29.3"}, true
	if got := api.Get("/api/health").Body.String(); !strings.Contains(got, `"headscaleServerVersion":"v0.28.0"`) || !strings.Contains(got, `"headscaleVersionMatch":false`) {
		t.Errorf("mismatch: %s", got)
	}

	v.p = hs.Probe{Server: "v0.29.3", CompiledAgainst: "v0.29.3", Match: true}
	if got := api.Get("/api/health").Body.String(); !strings.Contains(got, `"headscaleVersionMatch":true`) {
		t.Errorf("restored: %s", got)
	}
}
