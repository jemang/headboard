package api

import (
	"net/http"
	"strings"
	"testing"
)

// QA findings 2 and 3: a bad name came back as a generic 502 "could not
// create the user". It is now refused first, with Headscale's own reason.
func TestUserNamesAreCheckedWithHeadscalesRule(t *testing.T) {
	r := newNoteRig(t)
	on := r.as(t, r.me, true).Context()

	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/users"},
		{http.MethodPost, "/api/users/1/rename"},
	} {
		for bad, why := range map[string]string{
			"Bad Name!": "invalid character: ' '",
			"x":         "at least 2 characters",
			"1ops":      "must start with a letter",
			"a@b@c":     "more than one '@'",
		} {
			resp := r.api.DoCtx(on, c.method, c.path, map[string]any{"name": bad})
			if resp.Code != http.StatusUnprocessableEntity || !strings.Contains(resp.Body.String(), why) || !strings.Contains(resp.Body.String(), "starts with a letter") {
				t.Errorf("%s %q: %d %s", c.path, bad, resp.Code, resp.Body)
			}
		}
	}

	for _, good := range []string{"ops", "alice.smith", "ci_bot-2", "bob@example.com"} {
		if p := userNameProblem(good); p != "" {
			t.Errorf("%q refused: %s", good, p)
		}
	}
}
