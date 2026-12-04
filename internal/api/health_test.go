package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

func TestHealthBodyForReportsUnavailableWithoutWatcher(t *testing.T) {
	body := healthBodyFor(Deps{})

	if body.HeadscaleState != "unavailable" {
		t.Errorf("HeadscaleState = %q, want unavailable", body.HeadscaleState)
	}
	if body.HeadscaleLastSynced != nil {
		t.Errorf("HeadscaleLastSynced = %v, want nil", body.HeadscaleLastSynced)
	}
}

// The public health endpoint keeps the coarse state; only a signed-in admin
// learns that Headscale rejected the key.
func TestHealthReasonOnlyForAdmins(t *testing.T) {
	st := openAccountStore(t)
	w := tailnet.New(rejectingClient{}, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.Refresh(t.Context())
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Tailnet: w})
	}

	anon := api.Get("/api/health")
	if !strings.Contains(anon.Body.String(), `"headscaleState":"unavailable"`) || strings.Contains(anon.Body.String(), "headscaleReason") {
		t.Errorf("anonymous: %s", anon.Body)
	}

	admin := localAdmin(t, st, "246813")
	as := func(r store.Role) store.User { u := admin; u.Role = r; return u }
	// Retest 2 (b): only roles that manage keys learn the key was rejected.
	for _, c := range []struct {
		u    store.User
		want bool
	}{{as(store.RoleOwner), true}, {admin, true}, {as(store.RoleNetworkAdmin), false}, {as(store.RoleAuditor), false}, {as(store.RoleMember), false}} {
		ctx := auth.WithPrincipal(t.Context(), auth.Principal{User: c.u})
		resp := api.DoCtx(ctx, http.MethodGet, "/api/health")
		if got := strings.Contains(resp.Body.String(), `"headscaleReason":"unauthorized"`); got != c.want {
			t.Errorf("%s: %s", c.u.Role, resp.Body)
		}
	}
}

type rejectingClient struct{}

func (rejectingClient) Version(context.Context) (hs.Version, error) { return hs.Version{}, nil }
func (rejectingClient) ListNodes(context.Context) ([]types.Node, error) {
	return nil, &hs.APIError{Status: 401, Method: "GET", Path: "/api/v1/node", Body: "Unauthorized"}
}
func (rejectingClient) ListUsers(context.Context) ([]types.User, error) { return nil, nil }
func (rejectingClient) Policy(context.Context) (hs.Policy, error)       { return hs.Policy{}, nil }
