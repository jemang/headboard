package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/hs"
)

// body is what the browser receives for err.
func body(t *testing.T, err error) string {
	t.Helper()

	b, mErr := json.Marshal(err)
	if mErr != nil {
		t.Fatal(mErr)
	}

	return string(b)
}

// Retest 2 item 27: a cold-start 503 carried "Get \"http://<host>:<port>/…\":
// dial tcp …" to the browser.
func TestServerErrorsKeepUpstreamAddressOutOfResponses(t *testing.T) {
	dial := &url.Error{Op: "Get", URL: "http://headscale.internal:8080/api/v1/node", Err: errors.New("dial tcp 10.9.9.9:8080: connect: connection refused")}

	for _, err := range []error{
		huma.Error503ServiceUnavailable("Headscale has not answered yet. The list will appear after the first successful check.", dial),
		huma.Error502BadGateway("could not list pre-auth keys", &hs.APIError{Method: "GET", Path: "/api/v1/preauthkey", Status: 500, Body: "internal"}),
		huma.Error500InternalServerError("could not read bindings", errors.New("sqlite: /var/lib/headboard/hb.db: locked")),
		huma.Error422UnprocessableEntity("the policy is not valid", dial),
	} {
		got := body(t, err)
		for _, leak := range []string{"headscale.internal", "8080", "10.9.9.9", "/api/v1", "/var/lib", "dial tcp"} {
			if strings.Contains(got, leak) {
				t.Errorf("response %s contains %q", got, leak)
			}
		}
	}

	cold := huma.Error503ServiceUnavailable("Headscale has not answered yet. The list will appear after the first successful check.", dial)
	if cold.GetStatus() != http.StatusServiceUnavailable || !strings.Contains(body(t, cold), "Headscale has not answered yet") {
		t.Errorf("cold start = %s", body(t, cold))
	}
}

func TestServerErrorsKeepReasonsAPersonCanActOn(t *testing.T) {
	refused := huma.Error422UnprocessableEntity("the policy is not valid",
		&hs.APIError{Method: "POST", Path: "/api/v1/policy/check", Status: 400, Body: `{"message":"group:eng is not defined"}`})
	if got := body(t, refused); !strings.Contains(got, "group:eng is not defined") || strings.Contains(got, "/api/v1") {
		t.Errorf("refusal = %s, want the reason without the upstream path", got)
	}

	validation := huma.Error422UnprocessableEntity("validation failed", &huma.ErrorDetail{Message: "expected length <= 63", Location: "body.name"})
	if got := body(t, validation); !strings.Contains(got, "expected length") || !strings.Contains(got, "body.name") {
		t.Errorf("validation = %s, want the field detail kept", got)
	}
}
