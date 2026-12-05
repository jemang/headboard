package store_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

func passkeyFor(userID int64, cred string) store.Passkey {
	return store.Passkey{
		UserID: userID, CredentialID: []byte(cred), PublicKey: []byte("cose-" + cred),
		Transports: []string{"internal", "hybrid"}, BackupEligible: true, BackupState: true, Name: "Passkey on Test",
	}
}

func TestPasskeysAreScopedToTheirAccount(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()

	alice, _ := st.UpsertLogin(ctx, identity("https://idp.example", "alice", "alice@example.com"))
	bob, _ := st.UpsertLogin(ctx, identity("https://idp.example", "bob", "bob@example.com"))

	pk, err := st.AddPasskey(ctx, passkeyFor(alice.ID, "cred-a"))
	if err != nil {
		t.Fatal(err)
	}
	if pk.Name != "Passkey on Test" || strings.Join(pk.Transports, ",") != "internal,hybrid" || !pk.BackupState || pk.CreatedAt.IsZero() {
		t.Errorf("stored %+v", pk)
	}

	if _, err := st.AddPasskey(ctx, passkeyFor(bob.ID, "cred-a")); !errors.Is(err, store.ErrPasskeyExists) {
		t.Errorf("same credential twice: %v", err)
	}

	// bob can neither rename nor delete alice's passkey
	if _, err := st.RenamePasskey(ctx, bob.ID, pk.ID, "mine now"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("rename by another account: %v", err)
	}
	if _, err := st.DeletePasskey(ctx, bob.ID, pk.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete by another account: %v", err)
	}
	if list, _ := st.ListPasskeys(ctx, bob.ID); len(list) != 0 {
		t.Errorf("bob sees %d passkeys", len(list))
	}

	renamed, err := st.RenamePasskey(ctx, alice.ID, pk.ID, "  "+strings.Repeat("x", 80)+"  ")
	if err != nil || len(renamed.Name) != store.PasskeyNameMax {
		t.Errorf("rename = %q, %v; want trimmed to %d", renamed.Name, err, store.PasskeyNameMax)
	}

	got, err := st.PasskeyByCredentialID(ctx, []byte("cred-a"))
	if err != nil || got.ID != pk.ID || got.UserID != alice.ID {
		t.Errorf("by credential = %+v, %v", got, err)
	}
}

func TestDeletingAPasskeyEndsTheAccountsSessions(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()

	alice, _ := st.UpsertLogin(ctx, identity("https://idp.example", "alice", "alice@example.com"))
	pk, _ := st.AddPasskey(ctx, passkeyFor(alice.ID, "cred-a"))
	_, _ = st.AddPasskey(ctx, passkeyFor(alice.ID, "cred-b"))

	if _, err := st.DeletePasskey(ctx, alice.ID, pk.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := st.UserByID(ctx, alice.ID)
	if after.CredVersion != alice.CredVersion+1 {
		t.Errorf("cred version %d, want %d", after.CredVersion, alice.CredVersion+1)
	}

	n, err := st.DeleteAllPasskeys(ctx, alice.ID)
	if err != nil || n != 1 {
		t.Errorf("remove all = %d, %v; want 1", n, err)
	}
	if again, _ := st.UserByID(ctx, alice.ID); again.CredVersion != alice.CredVersion+2 {
		t.Errorf("remove all did not end the sessions: %d", again.CredVersion)
	}
	if _, err := st.DeleteAllPasskeys(ctx, 9999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}

func TestWebAuthnHandleIsRandomStableAndUnique(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()

	alice, _ := st.UpsertLogin(ctx, identity("https://idp.example", "alice", "alice@example.com"))
	bob, _ := st.UpsertLogin(ctx, identity("https://idp.example", "bob", "bob@example.com"))

	if h, err := st.WebAuthnHandle(ctx, alice.ID); err != nil || h != nil {
		t.Fatalf("before registration = %x, %v", h, err)
	}

	h1, err := st.EnsureWebAuthnHandle(ctx, alice.ID)
	if err != nil || len(h1) != 64 {
		t.Fatalf("handle = %x, %v", h1, err)
	}
	h2, _ := st.EnsureWebAuthnHandle(ctx, alice.ID)
	if !bytes.Equal(h1, h2) {
		t.Error("the handle changed on the second registration")
	}
	hb, _ := st.EnsureWebAuthnHandle(ctx, bob.ID)
	if bytes.Equal(h1, hb) {
		t.Error("two accounts share a handle")
	}

	u, err := st.UserByWebAuthnHandle(ctx, h1)
	if err != nil || u.ID != alice.ID {
		t.Errorf("by handle = %d, %v", u.ID, err)
	}
	if _, err := st.UserByWebAuthnHandle(ctx, nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("empty handle: %v", err)
	}
}

func TestPasskeysGoWithTheirAccount(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()

	alice, _ := st.UpsertLogin(ctx, identity("https://idp.example", "alice", "alice@example.com"))
	pk, _ := st.AddPasskey(ctx, passkeyFor(alice.ID, "cred-a"))

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := st.TouchPasskey(ctx, pk.ID, 7, false, "203.0.113.9", at); err != nil {
		t.Fatal(err)
	}
	got, _ := st.PasskeyByCredentialID(ctx, []byte("cred-a"))
	if got.SignCount != 7 || got.BackupState || got.LastUsedIP != "203.0.113.9" || got.LastUsedAt == nil || !got.LastUsedAt.Equal(at) {
		t.Errorf("after use %+v", got)
	}

	if err := st.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PasskeyByCredentialID(ctx, []byte("cred-a")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("passkey outlived its account: %v", err)
	}
}
