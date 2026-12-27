package agent

import (
	"strings"
	"testing"

	"github.com/jemang/headboard/internal/sshsync"
)

func TestRestrictWritesOnlyForAllowedUsers(t *testing.T) {
	h := &fakeHost{files: map[string]string{}}

	r := Restrict([]string{"deploy"}, Apply)(t.Context(), h, running, []sshsync.Target{{
		Ref: "105", ExpectIP: "192.0.2.10",
		Users: map[string][]string{
			"deploy": {"ssh-ed25519 AAAA1 alice"},
			"root":   {"ssh-ed25519 AAAA1 alice"},
		},
	}})

	if _, wrote := h.files["root"]; wrote {
		t.Fatal("wrote a key for root, which the host does not allow")
	}
	if !strings.Contains(h.files["deploy"], "AAAA1") {
		t.Fatalf("deploy = %q, want the key written", h.files["deploy"])
	}
	if len(r.Applied) != 1 || r.Applied[0].UnixUser != "deploy" {
		t.Fatalf("Applied = %+v", r.Applied)
	}
	if r.Refused != 1 || len(r.Warnings) != 1 || r.Warnings[0].UnixUser != "root" || !strings.Contains(r.Warnings[0].Message, "manage only: deploy") {
		t.Fatalf("Refused %d, Warnings %+v", r.Refused, r.Warnings)
	}
}

// Narrowing the list later must not strand keys already written: a clear is
// a removal, and that is always allowed.
func TestRestrictStillClearsUsersItNoLongerAllows(t *testing.T) {
	h := &fakeHost{files: map[string]string{
		"root": sshsync.BeginMarker + "\nssh-ed25519 AAAA1 alice\n" + sshsync.EndMarker + "\n",
	}}

	r := Restrict([]string{"deploy"}, Apply)(t.Context(), h, running, []sshsync.Target{{
		Ref: "105", ExpectIP: "192.0.2.10", Users: map[string][]string{}, Clear: []string{"root"},
	}})

	if strings.Contains(h.files["root"], "AAAA1") || len(r.Cleared) != 1 || r.Refused != 0 {
		t.Fatalf("root = %q, Cleared %+v, Refused %d", h.files["root"], r.Cleared, r.Refused)
	}
}

func TestRestrictWithNoListChangesNothing(t *testing.T) {
	h := &fakeHost{files: map[string]string{}}

	r := Restrict(nil, Apply)(t.Context(), h, running, []sshsync.Target{{
		Ref: "105", ExpectIP: "192.0.2.10", Users: map[string][]string{"root": {"ssh-ed25519 AAAA1 alice"}},
	}})

	if len(r.Applied) != 1 || r.Refused != 0 || len(r.Warnings) != 0 {
		t.Fatalf("result = %+v", r)
	}
}
