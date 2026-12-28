package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

func member(t *testing.T, st *store.Store, email, username string) store.User {
	t.Helper()

	u, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: email, DisplayName: username, Username: username})
	if err != nil {
		t.Fatalf("CreateLocalMember(%s): %v", email, err)
	}

	return u
}

func TestCreateLocalMember(t *testing.T) {
	st := openStore(t)

	u := member(t, st, "Alice@Example.com", "alice")

	if u.Role != store.RoleMember || u.Admission != store.AdmissionActive {
		t.Errorf("role=%s admission=%s, want member and active", u.Role, u.Admission)
	}
	if !u.Local() || u.PasswordHash != "" {
		t.Errorf("local=%v hash=%q, want a local account with no password yet", u.Local(), u.PasswordHash)
	}
	if u.Username != "alice" || u.Email != "Alice@Example.com" {
		t.Errorf("username=%q email=%q", u.Username, u.Email)
	}

	if !u.PasswordAccount || u.PasswordSet {
		t.Errorf("local=%v passwordSet=%v, want a password account whose password is not set", u.PasswordAccount, u.PasswordSet)
	}

	found, err := st.UserByLocalEmail(t.Context(), " alice@example.COM ")
	if err != nil || found.ID != u.ID {
		t.Errorf("UserByLocalEmail = %d, %v, want account %d", found.ID, err, u.ID)
	}
}

func TestCreateLocalMemberRefusesDuplicates(t *testing.T) {
	st := openStore(t)
	hsUser := int64(12)

	if _, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice", HeadscaleUserID: &hsUser}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		m    store.NewMember
		want error
	}{
		{"same e-mail", store.NewMember{Email: "ALICE@example.com", Username: "alice2"}, store.ErrEmailTaken},
		{"same username, other case", store.NewMember{Email: "bob@example.com", Username: "ALICE"}, store.ErrUsernameTaken},
		{"same headscale user", store.NewMember{Email: "carol@example.com", Username: "carol", HeadscaleUserID: &hsUser}, store.ErrLinkTaken},
	}
	for _, c := range cases {
		if _, err := st.CreateLocalMember(t.Context(), c.m); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}

	if n, _ := st.CountUsers(t.Context()); n != 1 {
		t.Errorf("accounts = %d, want 1: a refused member must leave nothing behind", n)
	}
}

func TestSetUsername(t *testing.T) {
	st := openStore(t)
	alice := member(t, st, "alice@example.com", "alice")
	bob := member(t, st, "bob@example.com", "bob")

	got, err := st.SetUsername(t.Context(), bob.ID, "robert")
	if err != nil || got.Username != "robert" {
		t.Fatalf("SetUsername = %q, %v", got.Username, err)
	}

	if _, err := st.SetUsername(t.Context(), bob.ID, "Alice"); !errors.Is(err, store.ErrUsernameTaken) {
		t.Errorf("taken name: err = %v, want ErrUsernameTaken", err)
	}
	if _, err := st.SetUsername(t.Context(), 999, "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown account: err = %v, want ErrNotFound", err)
	}
	// Saving the name an account already has is not a collision with itself.
	if _, err := st.SetUsername(t.Context(), alice.ID, "alice"); err != nil {
		t.Errorf("same name again: %v", err)
	}
}

func TestSetupTokenIsReplacedAndSingleUse(t *testing.T) {
	st := openStore(t)
	u := member(t, st, "alice@example.com", "alice")
	now := time.Now()

	for _, hash := range []string{"hash-a", "hash-b"} {
		if err := st.IssueSetupToken(t.Context(), u.ID, hash, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := st.SetupTokenUser(t.Context(), "hash-a", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the replaced link: err = %v, want ErrNotFound", err)
	}
	if got, err := st.SetupTokenUser(t.Context(), "hash-b", now); err != nil || got.ID != u.ID {
		t.Fatalf("the live link = %d, %v, want account %d", got.ID, err, u.ID)
	}

	got, err := st.CompleteSetup(t.Context(), "hash-b", "new-hash", now)
	if err != nil {
		t.Fatal(err)
	}
	if !got.PasswordSet {
		t.Error("after setup the account does not report its password as set")
	}
	if got.PasswordHash != "new-hash" || got.CredVersion != u.CredVersion+1 {
		t.Errorf("after setup: hash=%q version=%d, want new-hash and %d", got.PasswordHash, got.CredVersion, u.CredVersion+1)
	}

	if _, err := st.CompleteSetup(t.Context(), "hash-b", "again", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second use: err = %v, want ErrNotFound", err)
	}
	if again, _ := st.UserByID(t.Context(), u.ID); again.PasswordHash != "new-hash" {
		t.Errorf("a spent link changed the password to %q", again.PasswordHash)
	}
}

func TestSetupTokenExpires(t *testing.T) {
	st := openStore(t)
	u := member(t, st, "alice@example.com", "alice")
	now := time.Now()

	if err := st.IssueSetupToken(t.Context(), u.ID, "hash-a", now); err != nil {
		t.Fatal(err)
	}

	later := now.Add(time.Second)
	if _, err := st.SetupTokenUser(t.Context(), "hash-a", later); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("lookup after expiry: err = %v, want ErrNotFound", err)
	}
	if _, err := st.CompleteSetup(t.Context(), "hash-a", "new-hash", later); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("use after expiry: err = %v, want ErrNotFound", err)
	}
	if got, _ := st.UserByID(t.Context(), u.ID); got.PasswordHash != "" {
		t.Errorf("an expired link set the password to %q", got.PasswordHash)
	}
}

func TestSetupRefusesAnEmptyPassword(t *testing.T) {
	st := openStore(t)
	u := member(t, st, "alice@example.com", "alice")
	now := time.Now()
	_ = st.IssueSetupToken(t.Context(), u.ID, "hash-a", now.Add(time.Hour))

	if _, err := st.CompleteSetup(t.Context(), "hash-a", "", now); err == nil {
		t.Fatal("an empty password hash was accepted")
	}
	if _, err := st.SetupTokenUser(t.Context(), "hash-a", now); err != nil {
		t.Errorf("the link was spent by a refused setup: %v", err)
	}
}

func TestSetupTokenGoesWithTheAccount(t *testing.T) {
	st := openStore(t)
	u := member(t, st, "alice@example.com", "alice")
	now := time.Now()
	_ = st.IssueSetupToken(t.Context(), u.ID, "hash-a", now.Add(time.Hour))

	if err := st.DeleteUser(t.Context(), u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetupTokenUser(t.Context(), "hash-a", now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("link of a deleted account: err = %v, want ErrNotFound", err)
	}
}

func TestOIDCKeys(t *testing.T) {
	st := openStore(t)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i, k := range []store.OIDCKey{
		{KID: "kid-old", Sealed: "sealed-old", CreatedAt: old},
		{KID: "kid-new", Sealed: "sealed-new", CreatedAt: old.Add(time.Hour)},
	} {
		if err := st.AddOIDCKey(t.Context(), k); err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
	}

	keys, err := st.OIDCKeys(t.Context())
	if err != nil || len(keys) != 2 || keys[0].KID != "kid-new" || keys[0].Sealed != "sealed-new" {
		t.Fatalf("keys = %+v, %v, want the newest first", keys, err)
	}
	if !keys[1].CreatedAt.Equal(old) {
		t.Errorf("created at = %v, want %v", keys[1].CreatedAt, old)
	}

	removed, err := st.PruneOIDCKeys(t.Context(), 1)
	if err != nil || removed != 1 {
		t.Fatalf("prune = %d, %v, want 1 removed", removed, err)
	}
	if keys, _ = st.OIDCKeys(t.Context()); len(keys) != 1 || keys[0].KID != "kid-new" {
		t.Errorf("after prune: %+v, want only the newest", keys)
	}
}

func TestSetLocalProfile(t *testing.T) {
	st := openStore(t)
	alice := member(t, st, "alice@example.com", "alice")
	member(t, st, "bob@example.com", "bob")

	updated, err := st.SetLocalProfile(t.Context(), alice.ID, " Alice.Tan@Example.com ", " Alice Tan ")
	if err != nil {
		t.Fatalf("SetLocalProfile: %v", err)
	}
	if updated.Email != "Alice.Tan@Example.com" || updated.DisplayName != "Alice Tan" || updated.Username != "alice" {
		t.Errorf("email=%q name=%q username=%q", updated.Email, updated.DisplayName, updated.Username)
	}

	// The e-mail is what a password account signs in with.
	if found, err := st.UserByLocalEmail(t.Context(), "alice.tan@example.com"); err != nil || found.ID != alice.ID {
		t.Errorf("new e-mail finds %d, %v, want account %d", found.ID, err, alice.ID)
	}
	if _, err := st.UserByLocalEmail(t.Context(), "alice@example.com"); err == nil {
		t.Error("the old e-mail still signs in")
	}

	if _, err := st.SetLocalProfile(t.Context(), alice.ID, "BOB@example.com", "Alice"); !errors.Is(err, store.ErrEmailTaken) {
		t.Errorf("another account's e-mail: %v, want ErrEmailTaken", err)
	}
	if _, err := st.SetLocalProfile(t.Context(), 9999, "x@example.com", "X"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such account: %v, want ErrNotFound", err)
	}
}

// An account from an identity provider gets its e-mail and name from the
// provider at every sign-in, and its subject is not an e-mail.
func TestSetLocalProfileLeavesProviderAccountsAlone(t *testing.T) {
	st := openStore(t)

	u, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "carol@example.com", DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.SetLocalProfile(t.Context(), u.ID, "other@example.com", "Other"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("provider account: %v, want ErrNotFound", err)
	}

	after, _ := st.UserByID(t.Context(), u.ID)
	if after.Email != "carol@example.com" || after.OIDCSubject != "abc" {
		t.Errorf("provider account changed: email=%q sub=%q", after.Email, after.OIDCSubject)
	}
}

func TestDeleteAccountKeepingOwner(t *testing.T) {
	st := openStore(t)

	owner, err := st.CreateLocalOwner(t.Context(), "owner@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	alice := member(t, st, "alice@example.com", "alice")

	if err := st.IssueSetupToken(t.Context(), alice.ID, "hash-a", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteAccountKeepingOwner(t.Context(), alice.ID); err != nil {
		t.Fatalf("delete a member: %v", err)
	}
	if _, err := st.UserByID(t.Context(), alice.ID); err == nil {
		t.Error("the account is still there")
	}
	if _, err := st.SetupTokenUser(t.Context(), "hash-a", time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the setup link outlived the account: %v", err)
	}

	if err := st.DeleteAccountKeepingOwner(t.Context(), owner.ID); !errors.Is(err, store.ErrLastOwner) {
		t.Errorf("delete the only owner: %v, want ErrLastOwner", err)
	}
	if err := st.DeleteAccountKeepingOwner(t.Context(), alice.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete twice: %v, want ErrNotFound", err)
	}
}

// The account id is the subject Headscale knows a person by. If a deleted
// account's id went to the next person added, they would be signed in to
// Headscale as the person who was deleted.
func TestADeletedAccountsIDIsNeverGivenToAnother(t *testing.T) {
	st := openStore(t)
	member(t, st, "alice@example.com", "alice")
	last := member(t, st, "bob@example.com", "bob")

	if err := st.DeleteAccountKeepingOwner(t.Context(), last.ID); err != nil {
		t.Fatal(err)
	}

	next := member(t, st, "carol@example.com", "carol")
	if next.ID <= last.ID {
		t.Errorf("new account got id %d after deleting %d: the id was reused", next.ID, last.ID)
	}
}

func TestConvertToLocalKeepsTheAccount(t *testing.T) {
	st := openStore(t)

	u, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: " Carol@Example.com ", DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}

	seven := int64(7)
	if _, err := st.LinkHeadscaleUser(t.Context(), u.ID, &seven); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetRole(t.Context(), u.ID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetUsername(t.Context(), u.ID, "carol"); err != nil {
		t.Fatal(err)
	}

	got, err := st.ConvertToLocal(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != u.ID || !got.Local() || got.OIDCSubject != "carol@example.com" || got.Email != "Carol@Example.com" {
		t.Errorf("converted: id=%d local=%v sub=%q email=%q", got.ID, got.Local(), got.OIDCSubject, got.Email)
	}
	if got.Role != store.RoleAdmin || got.Username != "carol" || got.HeadscaleUserID == nil || *got.HeadscaleUserID != 7 {
		t.Errorf("converted lost something: role=%s username=%q link=%v", got.Role, got.Username, got.HeadscaleUserID)
	}
	if got.PasswordHash != "" {
		t.Error("a converted account has a password before its owner chose one")
	}

	if byMail, err := st.UserByLocalEmail(t.Context(), "CAROL@example.com"); err != nil || byMail.ID != u.ID {
		t.Errorf("password sign-in does not find it: %v %v", byMail.ID, err)
	}

	if _, err := st.ConvertToLocal(t.Context(), u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("converting a password account: %v, want ErrNotFound", err)
	}
}

func TestConvertToLocalRefusesATakenEmail(t *testing.T) {
	st := openStore(t)

	if _, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "carol@example.com"}); err != nil {
		t.Fatal(err)
	}

	u, err := st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "Carol@example.com"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.ConvertToLocal(t.Context(), u.ID); !errors.Is(err, store.ErrEmailTaken) {
		t.Errorf("a taken e-mail: %v, want ErrEmailTaken", err)
	}

	after, _ := st.UserByID(t.Context(), u.ID)
	if after.Local() {
		t.Error("the account was converted although its e-mail is taken")
	}
}

// A reset link is asked for by anyone who knows an address, so one account
// gets at most one in a while: the rest are not issued and not mailed.
func TestIssueResetTokenWaitsBetweenLinks(t *testing.T) {
	st := openStore(t)

	u, err := st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	expires := now.Add(30 * time.Minute)

	if issued, err := st.IssueResetToken(t.Context(), u.ID, "hash-1", expires, 5*time.Minute, now); err != nil || !issued {
		t.Fatalf("first link: issued=%v err=%v", issued, err)
	}
	if issued, err := st.IssueResetToken(t.Context(), u.ID, "hash-2", expires, 5*time.Minute, now.Add(time.Minute)); err != nil || issued {
		t.Errorf("a second link a minute later: issued=%v err=%v, want it held back", issued, err)
	}
	if _, err := st.SetupTokenUser(t.Context(), "hash-1", now); err != nil {
		t.Errorf("the first link stopped working: %v", err)
	}

	later := now.Add(6 * time.Minute)
	if issued, err := st.IssueResetToken(t.Context(), u.ID, "hash-3", later.Add(30*time.Minute), 5*time.Minute, later); err != nil || !issued {
		t.Errorf("a link after the wait: issued=%v err=%v", issued, err)
	}
	if _, err := st.SetupTokenUser(t.Context(), "hash-1", later); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the replaced link: %v, want ErrNotFound", err)
	}
}
