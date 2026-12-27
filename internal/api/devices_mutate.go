package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
)

type renameInput struct {
	ID   uint64 `path:"id"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"63"`
	}
}

type tagsInput struct {
	ID   uint64 `path:"id"`
	Body struct {
		Tags []string `json:"tags"`
	}
}

type routesInput struct {
	ID   uint64 `path:"id"`
	Body struct {
		// Routes is the complete approved set, not an addition. Sending
		// an empty array revokes every route, which is how one is
		// withdrawn.
		Routes []string `json:"routes"`
	}
}

func init() {
	register(func(api huma.API, deps Deps) {
		// Renaming your own device is self-service; renaming anyone
		// else's needs the device capability. Both land here.
		huma.Register(api, huma.Operation{
			OperationID: "renameDevice",
			Method:      http.MethodPost,
			Path:        "/api/devices/{id}/rename",
			Summary:     "Rename a device",
			Tags:        []string{"devices"},
		}, func(ctx context.Context, in *renameInput) (*deviceOutput, error) {
			p, node, err := deviceForWrite(ctx, deps, in.ID)
			if err != nil {
				return nil, err
			}

			if err := validateDeviceName(in.Body.Name); err != nil {
				return nil, err
			}

			updated, err := deps.Mutator.RenameNode(ctx, node.ID, in.Body.Name)
			if err != nil {
				return nil, upstream(err, "could not rename the device")
			}

			finish(ctx, deps, p, "device.rename", "device", int64(node.ID), node.GivenName,
				toDevice(node, p), toDevice(updated, p))

			return &deviceOutput{Body: toDevice(updated, p)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "setDeviceTags",
			Method:      http.MethodPut,
			Path:        "/api/devices/{id}/tags",
			Summary:     "Replace a device's tags",
			Description: "Tags are an identity, not a label: a tagged node has no owning user. " +
				"Members cannot set them.",
			Tags: []string{"devices"},
		}, func(ctx context.Context, in *tagsInput) (*deviceOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageDevices)
			if err != nil {
				return nil, err
			}

			node, err := nodeByID(deps, in.ID)
			if err != nil {
				return nil, err
			}

			for _, tag := range in.Body.Tags {
				if !strings.HasPrefix(tag, "tag:") {
					return nil, huma.Error422UnprocessableEntity(
						"tags must start with \"tag:\", got " + tag)
				}
			}

			updated, err := deps.Mutator.SetTags(ctx, node.ID, in.Body.Tags)
			if err != nil {
				return nil, upstream(err, "could not set tags")
			}

			finish(ctx, deps, p, "device.tags", "device", int64(node.ID), node.GivenName,
				node.Tags, in.Body.Tags)

			return &deviceOutput{Body: toDevice(updated, p)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "approveDeviceRoutes",
			Method:      http.MethodPut,
			Path:        "/api/devices/{id}/routes",
			Summary:     "Replace the routes a device may advertise",
			Tags:        []string{"devices"},
		}, func(ctx context.Context, in *routesInput) (*deviceOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageDevices)
			if err != nil {
				return nil, err
			}

			node, err := nodeByID(deps, in.ID)
			if err != nil {
				return nil, err
			}

			before := toDevice(node, p)

			updated, err := deps.Mutator.ApproveRoutes(ctx, node.ID, in.Body.Routes)
			if err != nil {
				return nil, upstream(err, "could not approve routes")
			}

			finish(ctx, deps, p, "device.routes", "device", int64(node.ID), node.GivenName,
				before.ApprovedRoutes, in.Body.Routes)

			return &deviceOutput{Body: toDevice(updated, p)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "expireDevice",
			Method:      http.MethodPost,
			Path:        "/api/devices/{id}/expire",
			Summary:     "Expire a device's key, forcing it to sign in again",
			Tags:        []string{"devices"},
		}, func(ctx context.Context, in *deviceInput) (*deviceOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageDevices)
			if err != nil {
				return nil, err
			}

			node, err := nodeByID(deps, in.ID)
			if err != nil {
				return nil, err
			}

			updated, err := deps.Mutator.ExpireNode(ctx, node.ID)
			if err != nil {
				return nil, upstream(err, "could not expire the device")
			}

			finish(ctx, deps, p, "device.expire", "device", int64(node.ID), node.GivenName, nil, nil)

			return &deviceOutput{Body: toDevice(updated, p)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "deleteDevice",
			Method:      http.MethodDelete,
			Path:        "/api/devices/{id}",
			Summary:     "Remove a device from the tailnet",
			Tags:        []string{"devices"},
		}, func(ctx context.Context, in *deviceInput) (*struct{}, error) {
			// Before the lookup: a refusal must not depend on the device existing.
			if _, err := requireSudo(ctx, auth.CapViewSelf); err != nil {
				return nil, err
			}

			p, node, err := deviceForWrite(ctx, deps, in.ID)
			if err != nil {
				return nil, err
			}

			// The whole record goes in the audit entry: after a delete
			// there is nothing left to look the device up in.
			before := toDevice(node, p)

			if err := deps.Mutator.DeleteNode(ctx, node.ID); err != nil {
				return nil, upstream(err, "could not delete the device")
			}

			// The mark belongs to the node that is gone. Best effort: a row
			// left behind names no device and raises nothing.
			if deps.Store != nil {
				_ = deps.Store.SetDeviceImportant(ctx, uint64(node.ID), false, time.Now())
			}

			finish(ctx, deps, p, "device.delete", "device", int64(node.ID), node.GivenName, before, nil)

			return nil, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "setDeviceImportant",
			Method:      http.MethodPut,
			Path:        "/api/devices/{id}/important",
			Summary:     "Mark a device important, or clear the mark",
			Description: "Only an important device is reported when it stays offline. " +
				"The mark is Headboard's own and changes nothing in Headscale. Needs sudo.",
			Tags: []string{"devices"},
		}, func(ctx context.Context, in *importantInput) (*deviceOutput, error) {
			// Sudo, like the other device changes: clearing a mark silences
			// the offline alert for that device, which is what someone with a
			// borrowed session would do before taking it off the tailnet.
			p, err := requireSudo(ctx, auth.CapManageDevices)
			if err != nil {
				return nil, err
			}

			node, err := nodeByID(deps, in.ID)
			if err != nil {
				return nil, err
			}

			was := importantDevices(ctx, deps)[uint64(node.ID)]
			if err := deps.Store.SetDeviceImportant(ctx, uint64(node.ID), in.Body.Important, time.Now()); err != nil {
				return nil, statusFor(err, "could not save the mark")
			}

			if was != in.Body.Important {
				audit(ctx, deps, p, "device.important", "device", int64(node.ID), node.GivenName,
					map[string]bool{"important": was}, map[string]bool{"important": in.Body.Important})
			}

			d := toDevice(node, p)
			d.Important = in.Body.Important

			return &deviceOutput{Body: d}, nil
		})
	})
}

type importantInput struct {
	ID   uint64 `path:"id"`
	Body struct {
		Important bool `json:"important"`
	}
}

// deviceForWrite allows a member to act on their own device and an admin to act
// on any. It is used for the two genuinely self-service actions.
func deviceForWrite(ctx context.Context, deps Deps, id uint64) (auth.Principal, types.Node, error) {
	p, node, _, err := deviceFor(ctx, deps, id, auth.CapViewSelf)
	if err != nil {
		return auth.Principal{}, types.Node{}, err
	}

	if p.Can(auth.CapManageDevices) || p.OwnsHeadscaleUser(node.UserID) {
		return p, node, nil
	}

	return auth.Principal{}, types.Node{}, huma.Error403Forbidden(
		"you can only change your own devices")
}

func nodeByID(deps Deps, id uint64) (types.Node, error) {
	snap, err := currentSnapshot(deps)
	if err != nil {
		return types.Node{}, err
	}

	for _, n := range snap.Nodes {
		if uint64(n.ID) == id {
			return n, nil
		}
	}

	return types.Node{}, huma.Error404NotFound("no such device")
}

// finish records the change and refreshes the snapshot before the response, so
// the result is visible immediately rather than at the next poll, and the next
// write reads the right "before" for its audit entry.
func finish(ctx context.Context, deps Deps, p auth.Principal, action, targetType string, targetID int64, label string, before, after any) {
	audit(ctx, deps, p, action, targetType, targetID, label, before, after)

	if deps.Tailnet != nil {
		deps.Tailnet.Refresh(ctx)
	}
}

func validateDeviceName(name string) error {
	if strings.Contains(name, ".") {
		return huma.Error422UnprocessableEntity("device names cannot contain a period")
	}

	return nil
}

// upstream turns a Headscale error into something a browser can show without
// leaking the admin API key or the internal URL.
func upstream(err error, msg string) error {
	var apiErr *hs.APIError
	if errors.As(err, &apiErr) && apiErr.Status >= http.StatusBadRequest && apiErr.Status < http.StatusInternalServerError {
		return huma.NewError(apiErr.Status, upstreamDetail(apiErr.Body, msg))
	}

	return huma.Error502BadGateway(msg, err)
}

// upstreamDetail keeps Headscale's validation reason useful without exposing
// an upstream URL or returning an HTML proxy error page to the browser.
func upstreamDetail(body, fallback string) string {
	body = strings.TrimSpace(body)
	if body == "" || strings.HasPrefix(body, "<") {
		return fallback
	}

	var problem struct {
		Detail  string `json:"detail"`
		Message string `json:"message"`
		Error   string `json:"error"`
	}

	if json.Unmarshal([]byte(body), &problem) == nil {
		for _, detail := range []string{problem.Detail, problem.Message, problem.Error} {
			if strings.TrimSpace(detail) != "" {
				return detail
			}
		}
	}

	return fallback
}
