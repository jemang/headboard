package alerts

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
	"github.com/jemang/headboard/internal/usermerge"
)

func hsUser(id uint, name, email, provider string) types.User {
	u := types.User{Name: name, Email: email}
	u.ID = id
	if provider != "" {
		u.ProviderIdentifier = sql.NullString{String: provider, Valid: true}
	}

	return u
}

func TestDuplicateNameIsRaisedOnceAndSettledWhenFixed(t *testing.T) {
	r := newRig(t)
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Users: []types.User{
		hsUser(1, "alice", "alice@example.com", "https://idp.example.com/a"),
		hsUser(2, "Alice", "alice@other.example", ""),
	}}

	r.src.Check(t.Context())
	r.src.Check(t.Context())
	if len(r.notes.got) != 1 {
		t.Fatalf("got %+v, want one notification", r.notes.got)
	}
	n := r.notes.got[0]
	if n.Kind != KindUserDuplicate || n.Severity != notify.Important || n.Title != "Duplicate user name: alice" || !strings.Contains(n.Body, "merge the hand-made one") {
		t.Errorf("notification %+v", n)
	}

	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Users: []types.User{hsUser(1, "alice", "alice@example.com", "p")}}
	r.src.Check(t.Context())
	if len(r.notes.resolved) != 1 || r.notes.resolved[0] != KindUserDuplicate+":alice" {
		t.Errorf("resolved %v", r.notes.resolved)
	}
}

// Only a pair with the same e-mail is offered to the automatic merge, and a
// pair it merged is not raised. With a different e-mail it only notifies.
func TestAutoMergeIsOfferedOnlyTheSamePerson(t *testing.T) {
	for _, tt := range []struct {
		name       string
		email      string
		merges     bool
		wantOffer  bool
		wantRaised bool
	}{
		{"same e-mail, merged", "alice@example.com", true, true, false},
		{"same e-mail, refused", "ALICE@example.com", false, true, true},
		{"different e-mail", "alice@other.example", true, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Revision: 7, Users: []types.User{
				hsUser(1, "alice", "alice@example.com", "p"),
				hsUser(2, "alice", tt.email, ""),
			}}
			offered := false
			r.src.AutoMerge = func(_ context.Context, d usermerge.Duplicate, rev uint64) bool {
				offered = true
				if rev != 7 || d.Name != "alice" {
					t.Errorf("offered %+v at revision %d", d, rev)
				}

				return tt.merges
			}

			r.src.Check(t.Context())
			if offered != tt.wantOffer {
				t.Errorf("offered %v, want %v", offered, tt.wantOffer)
			}
			if raised := len(r.notes.got) == 1; raised != tt.wantRaised {
				t.Errorf("raised %+v, want %v", r.notes.got, tt.wantRaised)
			}
		})
	}
}

func TestMergeAuditNotifies(t *testing.T) {
	r := newRig(t)
	before, _ := json.Marshal(map[string]any{"remove": map[string]any{"name": "alice"}})

	r.src.HandleAudit(t.Context(), store.AuditEntry{
		ActorLabel: "system", Action: "user.merge", TargetID: "1", TargetLabel: "alice",
		Before: before, After: json.RawMessage(`{"done":true}`),
	})
	r.src.HandleAudit(t.Context(), store.AuditEntry{
		ActorLabel: "ops@example.com", Action: "user.merge", TargetID: "1", TargetLabel: "alice",
		Before: before, After: json.RawMessage(`{"done":false,"message":"Deleting alice failed"}`),
	})

	if len(r.notes.got) != 2 {
		t.Fatalf("got %+v", r.notes.got)
	}
	auto, partial := r.notes.got[0], r.notes.got[1]
	if auto.Kind != KindUserMerged || auto.Severity != notify.Important || !strings.HasPrefix(auto.Title, "Headboard merged") || !strings.Contains(auto.Body, "same name and e-mail") {
		t.Errorf("automatic merge notification %+v", auto)
	}
	if !strings.Contains(partial.Title, "stopped partway") || partial.Body != "Deleting alice failed" {
		t.Errorf("partial merge notification %+v", partial)
	}
}

// A pair the automatic merge leaves alone says why in the notification, and
// the log gets one line per name and reason, with no e-mail address in it.
func TestSkippedAutoMergeSaysWhyOnceAndKeepsAddressesOutOfTheLog(t *testing.T) {
	r := newRig(t)
	var log bytes.Buffer
	r.src.Log = slog.New(slog.NewTextHandler(&log, nil))
	r.src.AutoMerge = func(context.Context, usermerge.Duplicate, uint64) bool { return false }
	r.tn.snap = &tailnet.Snapshot{PolicySHA256: "a", Users: []types.User{
		hsUser(1, "erin", "erin@other.example", "p"),
		hsUser(2, "erin", "erin@example.com", ""),
	}}

	r.src.Check(t.Context())
	r.src.Check(t.Context())

	if len(r.notes.got) != 1 || !strings.Contains(r.notes.got[0].Body, "The e-mails differ (hand-made erin@example.com, identity provider erin@other.example)") {
		t.Errorf("notification %+v", r.notes.got)
	}
	if n := strings.Count(log.String(), "automatic user merge skipped"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, log.String())
	}
	if !strings.Contains(log.String(), `reason="the e-mails differ"`) || strings.Contains(log.String(), "@") {
		t.Errorf("log line %q", log.String())
	}
}

// #70: when the peer refresh after a merge failed, the notification says what
// to do on the devices.
func TestMergeNotificationCarriesThePeerWarning(t *testing.T) {
	r := newRig(t)
	r.src.HandleAudit(t.Context(), store.AuditEntry{
		ActorLabel: "ops@example.com", Action: "user.merge", TargetType: "user", TargetID: "4", TargetLabel: "dave",
		Before: json.RawMessage(`{"remove":{"name":"dave"}}`),
		After:  json.RawMessage(`{"done":true,"warning":"Headboard could not refresh the devices' peer lists (x). If a device cannot reach its peers, run tailscale down and then tailscale up on it, or restart its tailscaled."}`),
	})
	if len(r.notes.got) != 1 || !strings.Contains(r.notes.got[0].Body, "tailscale down") {
		t.Errorf("notifications %+v", r.notes.got)
	}
}
