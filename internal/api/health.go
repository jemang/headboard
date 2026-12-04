package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
)

// HealthBody is the payload of GET /api/health.
type HealthBody struct {
	Status string `json:"status" doc:"Always \"ok\" when the process is serving." example:"ok"`

	Version string `json:"version" doc:"Headboard build version." example:"0.1.0-dev"`

	// HeadscaleVersion is the version of Headscale that Headboard's policy
	// engine was compiled against, not the version of the server it is
	// pointed at.
	HeadscaleVersion string `json:"headscaleVersion" doc:"Headscale version Headboard was built against." example:"v0.29.3"`

	// HeadscaleServerVersion is what the server actually reports. It can be
	// empty when the probe could not reach Headscale at startup.
	HeadscaleServerVersion string `json:"headscaleServerVersion" doc:"Headscale version reported by the server." example:"v0.29.3"`

	// HeadscaleVersionMatch is false when the two disagree on minor version.
	// Headboard still serves, but its effective-rules views are computed by
	// a different policy engine than the one enforcing traffic, so the UI
	// shows a banner rather than presenting them as authoritative.
	HeadscaleVersionMatch bool `json:"headscaleVersionMatch" doc:"Whether the server's version matches the compiled-in policy engine."`

	// HeadscaleState reports the latest authenticated tailnet poll state. It is
	// connected, stale, or unavailable; error details are never exposed.
	HeadscaleState string `json:"headscaleState" doc:"Authenticated Headscale connection state."`

	// HeadscaleLastSynced is the most recent successful authenticated poll.
	HeadscaleLastSynced *time.Time `json:"headscaleLastSynced,omitempty" doc:"Most recent successful Headscale sync."`

	// HeadscaleReason is why the last poll failed: unauthorized (Headscale
	// rejected Headboard's API key), unreachable or error. Only signed-in
	// owners and admins get it; this endpoint is public, and "the key is
	// dead" is not something to tell anyone who asks.
	HeadscaleReason string `json:"headscaleReason,omitempty" doc:"Why the last Headscale poll failed; signed-in admins only."`
}

type healthOutput struct {
	Body HealthBody
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "health",
			Method:      http.MethodGet,
			Path:        "/api/health",
			Summary:     "Liveness and build information",
			Tags:        []string{"meta"},
		}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
			body := healthBodyFor(deps)
			if p, ok := auth.PrincipalFrom(ctx); !ok || !p.User.Active() || !p.Can(auth.CapManageKeys) {
				body.HeadscaleReason = ""
			}

			return &healthOutput{Body: body}, nil
		})
	})
}

func healthBodyFor(deps Deps) HealthBody {
	body := HealthBody{
		Status:           "ok",
		Version:          deps.Version,
		HeadscaleVersion: deps.HeadscaleVersion,
		HeadscaleState:   "unavailable",
	}

	if deps.Versions != nil {
		if p, known := deps.Versions.Current(); known {
			body.HeadscaleServerVersion = p.Server
			body.HeadscaleVersionMatch = p.Match
		}
	}

	if deps.Tailnet == nil {
		return body
	}

	connection := deps.Tailnet.ConnectionStatus()
	body.HeadscaleState = connection.State
	body.HeadscaleLastSynced = connection.LastSynced
	body.HeadscaleReason = connection.Reason

	return body
}
