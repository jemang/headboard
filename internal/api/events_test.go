package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

func principalWith(role store.Role, admission store.AdmissionState) auth.Principal {
	return auth.Principal{User: store.User{ID: 7, Role: role, Admission: admission}}
}

// The stream says that something changed. How big the tailnet is, is told only
// to someone who may see all of it.
func TestEventPayloadHidesTheSizeOfTheTailnetFromMembers(t *testing.T) {
	snap := tailnet.Snapshot{
		Revision:  4,
		Nodes:     make([]types.Node, 10),
		Users:     make([]types.User, 3),
		FetchedAt: time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC),
	}

	member, _ := json.Marshal(eventPayloadFor(snap, principalWith(store.RoleMember, store.AdmissionActive)))
	if strings.Contains(string(member), "nodes") || strings.Contains(string(member), "users") {
		t.Errorf("a member is told the size of the tailnet: %s", member)
	}
	if !strings.Contains(string(member), `"revision":4`) {
		t.Errorf("a member is not told that something changed: %s", member)
	}

	for _, role := range []store.Role{store.RoleOwner, store.RoleAdmin, store.RoleNetworkAdmin, store.RoleAuditor} {
		got, _ := json.Marshal(eventPayloadFor(snap, principalWith(role, store.AdmissionActive)))
		if !strings.Contains(string(got), `"nodes":10`) || !strings.Contains(string(got), `"users":3`) {
			t.Errorf("%s: %s, want the counts", role, got)
		}
	}
}

// A signed-in account that was not approved, or was rejected, gets no stream.
func TestOnlyAnAdmittedAccountMayStream(t *testing.T) {
	for admission, want := range map[store.AdmissionState]bool{
		store.AdmissionActive:   true,
		store.AdmissionPending:  false,
		store.AdmissionRejected: false,
	} {
		if got := mayStream(principalWith(store.RoleMember, admission)); got != want {
			t.Errorf("admission %s: may stream = %v, want %v", admission, got, want)
		}
	}
}
