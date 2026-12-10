package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/usermerge"
)

// Merging a hand-made Headscale user into the same-name user Headscale made
// at an identity-provider sign-in. The rules live in internal/usermerge; the
// background check uses the same code for the automatic merge.

type mergePlanInput struct {
	ID   uint `path:"id"`
	Into uint `query:"into" required:"true"`
}

type mergePlanOutput struct {
	Body usermerge.MergePlan
}

type mergeInput struct {
	ID   uint `path:"id"`
	Body struct {
		// Into is the user that stays: the one from the identity provider.
		// The page sends what it showed, so a change in between is caught.
		Into uint `json:"into" minimum:"1"`

		// AcceptNoRefresh confirms a merge after the page showed that
		// Headscale keeps the policy in a file, so peer lists cannot be
		// refreshed. Without it such a merge is refused.
		AcceptNoRefresh bool `json:"acceptNoRefresh,omitempty"`
	}
}

type mergeOutput struct {
	Body usermerge.MergeResult
}

// mergeHeadscale is the read and write surface a merge needs, from the two
// halves Deps keeps apart.
type mergeHeadscale struct {
	hs.Client
	hs.Mutator
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "planUserMerge",
			Method:      http.MethodGet,
			Path:        "/api/users/{id}/merge",
			Summary:     "What merging this user into a same-name user would do",
			Tags:        []string{"users"},
		}, func(ctx context.Context, in *mergePlanInput) (*mergePlanOutput, error) {
			if _, err := require(ctx, auth.CapManageUsers); err != nil {
				return nil, err
			}

			if deps.Headscale == nil || deps.Mutator == nil {
				return nil, huma.Error503ServiceUnavailable("headscale is not configured")
			}

			users, err := deps.Headscale.ListUsers(ctx)
			if err != nil {
				return nil, upstream(err, "could not list users")
			}
			nodes, err := deps.Headscale.ListNodes(ctx)
			if err != nil {
				return nil, upstream(err, "could not list devices")
			}
			keys, err := deps.Mutator.ListPreAuthKeys(ctx, 0)
			if err != nil {
				return nil, upstream(err, "could not list pre-auth keys")
			}

			plan := usermerge.Build(users, nodes, keys, in.Into, in.ID, time.Now())
			if plan.Problem == "" {
				mode, err := usermerge.PeerRefreshFor(deps.Headscale.Policy(ctx))
				if err != nil {
					return nil, upstream(err, "could not read the policy")
				}
				plan.SetPeerRefresh(mode)
			}

			return &mergePlanOutput{Body: plan}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "mergeUser",
			Method:      http.MethodPost,
			Path:        "/api/users/{id}/merge",
			Summary:     "Merge this hand-made user into the same-name user from the identity provider",
			Description: "Removes the old records of devices that already signed in as the kept user, " +
				"moves SSH keys, SSH assignments and the linked account, then deletes this user. " +
				"Refused, with nothing changed, while this user owns a device that has not signed in " +
				"again or a pre-auth key that can still enrol.",
			Tags: []string{"users"},
		}, func(ctx context.Context, in *mergeInput) (*mergeOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			// Removing old device records is a device change too.
			if !p.Can(auth.CapManageDevices) {
				return nil, huma.Error403Forbidden("merging users also removes device records, which your role cannot do")
			}

			if deps.Headscale == nil || deps.Mutator == nil {
				return nil, huma.Error503ServiceUnavailable("headscale is not configured")
			}

			res, err := usermerge.Merge(ctx, mergeHeadscale{deps.Headscale, deps.Mutator}, deps.Store, in.Body.Into, in.ID, time.Now(), in.Body.AcceptNoRefresh)
			if res.RefreshErr != nil {
				deps.Log.Warn("user merge: peer lists not refreshed", "keep", in.Body.Into, "remove", in.ID, "err", res.RefreshErr)
			}

			if usermerge.Changed(res) {
				e := usermerge.AuditEntry(res, err)
				e.ActorUserID, e.ActorLabel, e.IP = &p.User.ID, p.User.Email, p.IP
				if aerr := deps.Store.Audit(ctx, e); aerr != nil {
					deps.Log.Error("audit write failed", "action", e.Action, "err", aerr)
				}
				if deps.Tailnet != nil {
					deps.Tailnet.Refresh(ctx)
				}
			}

			var refused *usermerge.RefusedError
			var partial *usermerge.PartialError

			switch {
			case errors.As(err, &refused):
				return nil, huma.Error409Conflict(refused.Problem)
			case errors.As(err, &partial):
				deps.Log.Error("user merge stopped partway", "keep", in.Body.Into, "remove", in.ID, "err", partial.Err)

				return nil, huma.Error409Conflict(partial.Message)
			case err != nil:
				return nil, upstream(err, "could not merge the users; nothing was changed")
			}

			return &mergeOutput{Body: res}, nil
		})
	})
}
