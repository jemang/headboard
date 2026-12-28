package api

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/store"
)

// memberOperations is every operation a member may call, with the reason. An
// operation that is not here must refuse a member, whatever it is asked.
var memberOperations = map[string]string{
	"authStatus":       "how to sign in; public",
	"health":           "whether Headscale is up",
	"me":               "their own account",
	"registrationInfo": "the Headscale address for the command that connects a device",
	"listDevices":      "their own devices and the ones those may reach",
	"getDevice":        "one of those devices; anything else is not found",
	"deviceRules":      "what one of their own devices may reach",
	"renameDevice":     "their own device only (deviceForWrite)",
	"deleteDevice":     "their own device only (deviceForWrite)",
	"changePassword":   "their own password, with the current one",
	"setPin":           "refused for a role that needs no PIN",
	"startSudo":        "refused for a role that needs no PIN",
	"endSudo":          "ends their own sudo window",

	"listPasskeys":              "their own passkeys",
	"beginPasskeyRegistration":  "their own passkeys",
	"finishPasskeyRegistration": "their own passkeys",
	"renamePasskey":             "their own passkeys",
	"deletePasskey":             "their own passkeys",
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// sampleBody builds the smallest body a schema accepts, so that a request gets
// past validation and reaches the handler's own check.
func sampleBody(api huma.API, s *huma.Schema) any {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		return sampleBody(api, api.OpenAPI().Components.Schemas.SchemaFromRef(s.Ref))
	}
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}

	switch s.Type {
	case huma.TypeObject:
		out := map[string]any{}
		for _, name := range s.Required {
			if name == "$schema" {
				continue
			}
			out[name] = sampleBody(api, s.Properties[name])
		}

		return out
	case huma.TypeArray:
		return []any{}
	case huma.TypeInteger, huma.TypeNumber:
		if s.Minimum != nil {
			return *s.Minimum
		}

		return 1
	case huma.TypeBoolean:
		return false
	case huma.TypeString:
		n := 1
		if s.MinLength != nil && *s.MinLength > n {
			n = *s.MinLength
		}

		return strings.Repeat("x", n)
	}

	return map[string]any{}
}

// TestAMemberReachesOnlyTheirOwnOperations calls every operation the API has
// as a member, with a sudo window open so that only the role can refuse. An
// operation added later is caught here: it refuses a member, or it is added to
// the list above with its reason.
func TestAMemberReachesOnlyTheirOwnOperations(t *testing.T) {
	api, st := memberAPI(t, fixedClient{}, "active")

	member, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "member@example.com", Username: "member"})
	if err != nil {
		t.Fatal(err)
	}

	ctx := as(t, member, true, true)
	seen := map[string]bool{}
	checked := 0

	paths := api.OpenAPI().Paths
	names := make([]string, 0, len(paths))
	for p := range paths {
		names = append(names, p)
	}
	sort.Strings(names)

	for _, path := range names {
		item := paths[path]
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put,
			http.MethodDelete: item.Delete, http.MethodPatch: item.Patch,
		} {
			if op == nil {
				continue
			}

			if _, ok := memberOperations[op.OperationID]; ok {
				seen[op.OperationID] = true

				continue
			}

			url := pathParam.ReplaceAllString(path, "999999")
			sep := "?"
			for _, param := range op.Parameters {
				if param.In == "query" && param.Required {
					url += sep + param.Name + "=1"
					sep = "&"
				}
			}

			args := []any{}
			if op.RequestBody != nil {
				if media := op.RequestBody.Content["application/json"]; media != nil {
					args = append(args, sampleBody(api, media.Schema))
				}
			}

			resp := api.DoCtx(ctx, method, url, args...)
			checked++

			if resp.Code != http.StatusForbidden && resp.Code != http.StatusUnauthorized {
				t.Errorf("%s %s (%s) answered a member with %d, want 403 or 401: %s",
					method, path, op.OperationID, resp.Code, strings.TrimSpace(resp.Body.String()))
			}
		}
	}

	for name := range memberOperations {
		if !seen[name] {
			t.Errorf("memberOperations lists %q, which is not an operation of the API", name)
		}
	}

	if checked < 50 {
		t.Errorf("only %d operations were checked; the sweep is not seeing the API", checked)
	}
}
