package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/juanfont/headscale/hscontrol/types"
	"gorm.io/gorm"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/tailnet"
)

// dialErr is what Go's HTTP client returns when Headscale cannot be reached:
// its text names the internal address.
var dialErr = &url.Error{Op: "Post", URL: "http://headscale.internal:8080/api/v1/x", Err: errors.New("dial tcp 10.9.9.9:8080: connect: connection refused")}

// downMutator fails every write the way an unreachable Headscale does.
type downMutator struct{}

func (downMutator) RenameNode(context.Context, types.NodeID, string) (types.Node, error) {
	return types.Node{}, dialErr
}
func (downMutator) SetTags(context.Context, types.NodeID, []string) (types.Node, error) {
	return types.Node{}, dialErr
}
func (downMutator) ApproveRoutes(context.Context, types.NodeID, []string) (types.Node, error) {
	return types.Node{}, dialErr
}
func (downMutator) ExpireNode(context.Context, types.NodeID) (types.Node, error) {
	return types.Node{}, dialErr
}
func (downMutator) DeleteNode(context.Context, types.NodeID) error    { return dialErr }
func (downMutator) ApproveRegistration(context.Context, string) error { return dialErr }
func (downMutator) RejectRegistration(context.Context, string) error  { return dialErr }
func (downMutator) RegisterNode(context.Context, string, string) (types.Node, error) {
	return types.Node{}, dialErr
}
func (downMutator) CreateUser(context.Context, string, string, string) (types.User, error) {
	return types.User{}, dialErr
}
func (downMutator) RenameUser(context.Context, uint, string) (types.User, error) {
	return types.User{}, dialErr
}
func (downMutator) DeleteUser(context.Context, uint) error { return dialErr }
func (downMutator) ListPreAuthKeys(context.Context, uint) ([]hs.PreAuthKey, error) {
	return nil, dialErr
}
func (downMutator) CreatePreAuthKey(context.Context, uint, bool, bool, time.Time, []string) (hs.PreAuthKey, error) {
	return hs.PreAuthKey{}, dialErr
}
func (downMutator) ExpirePreAuthKey(context.Context, string) error          { return dialErr }
func (downMutator) DeletePreAuthKey(context.Context, string) error          { return dialErr }
func (downMutator) ListAPIKeys(context.Context) ([]hs.APIKey, error)        { return nil, dialErr }
func (downMutator) CreateAPIKey(context.Context, time.Time) (string, error) { return "", dialErr }
func (downMutator) ExpireAPIKey(context.Context, string) error              { return dialErr }
func (downMutator) DeleteAPIKey(context.Context, string) error              { return dialErr }
func (downMutator) SetPolicy(context.Context, string) (hs.Policy, error)    { return hs.Policy{}, dialErr }
func (downMutator) CheckPolicy(context.Context, string) error               { return dialErr }

// readsOK serves one user, one node and a small policy, so writes get as far
// as the (failing) mutator.
type readsOK struct{}

func (readsOK) Version(context.Context) (hs.Version, error) {
	return hs.Version{Version: "v0.29.3"}, nil
}
func (readsOK) ListNodes(context.Context) ([]types.Node, error) {
	uid := uint(1)
	return []types.Node{{ID: 1, Hostname: "web-1", GivenName: "web-1", UserID: &uid,
		User: &types.User{Model: gorm.Model{ID: 1}, Name: "alice"}}}, nil
}
func (readsOK) ListUsers(context.Context) ([]types.User, error) {
	return []types.User{{Model: gorm.Model{ID: 1}, Name: "alice"}}, nil
}
func (readsOK) Policy(context.Context) (hs.Policy, error) {
	return hs.Policy{HuJSON: `{"acls":[{"action":"accept","src":["*"],"dst":["*:*"]}]}`}, nil
}

func leaks(body string) string {
	for _, l := range []string{"headscale.internal", "8080", "10.9.9.9", "dial tcp", "connection refused", "/api/v1"} {
		if strings.Contains(body, l) {
			return l
		}
	}
	return ""
}

// Retest 3: hussen checked GET only. Every write that reaches an unreachable
// Headscale answers with a sentence and no internal address.
func TestWritesToAnUnreachableHeadscaleLeakNothing(t *testing.T) {
	st := openAccountStore(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := tailnet.New(readsOK{}, time.Hour, quiet)
	w.Refresh(t.Context())
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: quiet, Sessions: &fakeSessions{}, Tailnet: w, Mutator: downMutator{}, Headscale: readsOK{}})
	}
	admin := localAdmin(t, st, "246813")
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: admin, SudoUntil: time.Now().Add(time.Minute)})

	authID := "hskey-authreq-" + strings.Repeat("A", 24)
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/devices/1/rename", map[string]any{"name": "web-2"}},
		{http.MethodPost, "/api/devices/1/tags", map[string]any{"tags": []string{}}},
		{http.MethodPost, "/api/devices/1/expire", nil},
		{http.MethodDelete, "/api/devices/1", nil},
		{http.MethodPost, "/api/registrations/approve", map[string]any{"authId": authID}},
		{http.MethodPost, "/api/registrations/approve", map[string]any{"authId": authID, "user": "alice"}},
		{http.MethodPost, "/api/registrations/reject", map[string]any{"authId": authID}},
		{http.MethodPost, "/api/users", map[string]any{"name": "bob"}},
		{http.MethodPost, "/api/users/1/rename", map[string]any{"name": "carol"}},
		{http.MethodDelete, "/api/users/1", nil},
		{http.MethodPost, "/api/headscale-keys", map[string]any{"expiration": time.Now().Add(24 * time.Hour)}},
		{http.MethodPost, "/api/headscale-keys/abc123/expire", nil},
		{http.MethodDelete, "/api/headscale-keys/abc123", nil},
		{http.MethodPost, "/api/preauth-keys/revoke-active", nil},
	}

	reached := 0
	for _, c := range calls {
		args := []any{}
		if c.body != nil {
			args = append(args, c.body)
		}
		resp := api.DoCtx(ctx, c.method, c.path, args...)
		body := resp.Body.String()
		if l := leaks(body); l != "" {
			t.Errorf("%s %s: %d leaks %q: %s", c.method, c.path, resp.Code, l, body)
		}
		if resp.Code >= 500 {
			reached++
		}
	}
	if reached < len(calls)/2 {
		t.Errorf("only %d of %d writes reached the failing Headscale; the test is not exercising the 5xx path", reached, len(calls))
	}

	// Every other write too, with whatever body: nothing may echo the address.
	for _, path := range []string{"/api/policy", "/api/policy/preview", "/api/policy/tests", "/api/preauth-keys", "/api/preauth-keys/expire",
		"/api/ssh/access/app/deploy", "/api/ssh/agents", "/api/devices/1/routes", "/api/devices/1/reassign"} {
		for _, m := range []string{http.MethodPost, http.MethodPut} {
			if l := leaks(api.DoCtx(ctx, m, path, map[string]any{}).Body.String()); l != "" {
				t.Errorf("%s %s leaks %q", m, path, l)
			}
		}
	}
}
