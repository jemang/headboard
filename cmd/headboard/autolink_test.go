package main

import (
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/juanfont/headscale/hscontrol/types"
	"gorm.io/gorm"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

const linkIssuer = "https://headboard.example.com/manage/oidc"

func linkStore(t *testing.T) *store.Store {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	return st
}

func hsUserWith(id uint, name, identifier string) types.User {
	u := types.User{Model: gorm.Model{ID: id}, Name: name}
	if identifier != "" {
		u.ProviderIdentifier = sql.NullString{String: identifier, Valid: true}
	}

	return u
}

func TestAutoLinkLinksByOwnIdentifier(t *testing.T) {
	st := linkStore(t)
	alice, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	l := &autoLinker{store: st, issuer: linkIssuer, log: slog.Default()}
	own := auth.ProviderIdentifier(linkIssuer, "1")

	if n := l.link(t.Context(), []types.User{hsUserWith(12, "alice", own)}); n != 1 {
		t.Fatalf("linked = %d, want 1", n)
	}

	got, _ := st.UserByID(t.Context(), alice.ID)
	if got.HeadscaleUserID == nil || *got.HeadscaleUserID != 12 {
		t.Errorf("link = %v, want headscale user 12", got.HeadscaleUserID)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"account."}})
	if len(entries) != 1 || entries[0].Action != "account.link" || entries[0].ActorLabel != "system" {
		t.Errorf("audit = %+v, want one account.link by system", entries)
	}

	// A second pass over the same users changes nothing more.
	if n := l.link(t.Context(), []types.User{hsUserWith(12, "alice", own)}); n != 0 {
		t.Errorf("second pass linked %d, want 0", n)
	}
}

func TestAutoLinkLeavesOthersAlone(t *testing.T) {
	st := linkStore(t)
	linkedTo := int64(3)
	linked, _ := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice", HeadscaleUserID: &linkedTo})
	nameless, _ := st.CreateLocalMember(t.Context(), store.NewMember{Email: "bob@example.com"})
	carol, _ := st.CreateLocalMember(t.Context(), store.NewMember{Email: "carol@example.com", Username: "carol"})

	l := &autoLinker{store: st, issuer: linkIssuer, log: slog.Default()}

	users := []types.User{
		// The linked account's own identifier, on another user: its link stays.
		hsUserWith(20, "alice", auth.ProviderIdentifier(linkIssuer, "1")),
		// An account without a username is never matched.
		hsUserWith(21, "bob", auth.ProviderIdentifier(linkIssuer, "2")),
		// Same subject, another provider: not Headboard's user.
		hsUserWith(22, "carol", auth.ProviderIdentifier("https://idp.example.com", "3")),
		// Same name, no identifier: a hand-made user is never claimed by name.
		hsUserWith(23, "carol", ""),
	}

	if n := l.link(t.Context(), users); n != 0 {
		t.Fatalf("linked = %d, want 0", n)
	}

	for _, want := range []struct {
		id   int64
		link *int64
	}{{linked.ID, &linkedTo}, {nameless.ID, nil}, {carol.ID, nil}} {
		got, _ := st.UserByID(t.Context(), want.id)
		switch {
		case want.link == nil && got.HeadscaleUserID != nil:
			t.Errorf("account %d was linked to %d", want.id, *got.HeadscaleUserID)
		case want.link != nil && (got.HeadscaleUserID == nil || *got.HeadscaleUserID != *want.link):
			t.Errorf("account %d link = %v, want %d", want.id, got.HeadscaleUserID, *want.link)
		}
	}
}

func TestAutoLinkSurvivesATakenLink(t *testing.T) {
	st := linkStore(t)
	taken := int64(12)
	_, _ = st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice", HeadscaleUserID: &taken})
	bob, _ := st.CreateLocalMember(t.Context(), store.NewMember{Email: "bob@example.com", Username: "bob"})

	l := &autoLinker{store: st, issuer: linkIssuer, log: slog.Default()}

	if n := l.link(t.Context(), []types.User{hsUserWith(12, "bob", auth.ProviderIdentifier(linkIssuer, "2"))}); n != 0 {
		t.Fatalf("linked = %d, want 0", n)
	}
	if got, _ := st.UserByID(t.Context(), bob.ID); got.HeadscaleUserID != nil {
		t.Errorf("bob was linked to %d", *got.HeadscaleUserID)
	}
}

// Headscale matches a policy name against a user's e-mail, so the provider
// states an e-mail only when an administrator entered it. An e-mail that an
// outside identity provider sent was never checked by anyone here.
func TestProviderStatesOnlyAnEmailAnAdministratorEntered(t *testing.T) {
	st := linkStore(t)

	member, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	outside, err := st.UpsertLogin(t.Context(), store.User{
		OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "boss@example.com", DisplayName: "Mallory",
	})
	if err != nil {
		t.Fatal(err)
	}

	accounts := providerAccounts{store: st}

	got, err := accounts.Account(t.Context(), member.ID)
	if err != nil || got.Email != "alice@example.com" {
		t.Errorf("password account: e-mail %q, err %v; want alice@example.com", got.Email, err)
	}

	got, err = accounts.Account(t.Context(), outside.ID)
	if err != nil || got.Email != "" {
		t.Errorf("outside account: e-mail %q, err %v; want none", got.Email, err)
	}
	if got.Name != "Mallory" {
		t.Errorf("outside account: name %q, want it kept", got.Name)
	}
}

func TestHeadscaleSignInReadsTheCallback(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   string
	}{{404, "callback-missing"}, {400, "active"}, {403, "active"}} {
		srv := newStatusServer(t, "/oidc/callback", tt.status)
		if got := headscaleSignIn(srv)(t.Context()); got != tt.want {
			t.Errorf("status %d: %q, want %q", tt.status, got, tt.want)
		}
	}

	if got := headscaleSignIn("http://127.0.0.1:1")(t.Context()); got != "unknown" {
		t.Errorf("unreachable: %q, want unknown", got)
	}
}

func newStatusServer(t *testing.T, path string, status int) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			t.Errorf("asked %s, want %s", r.URL.Path, path)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}
