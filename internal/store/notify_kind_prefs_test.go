package store_test

import (
	"testing"
)

func TestKindEmailOverridesAreSetClearedAndPerAccount(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	alice, _ := st.UpsertLogin(ctx, identity("https://idp.example", "alice", "alice@example.com"))
	bob, _ := st.UpsertLogin(ctx, identity("https://idp.example", "bob", "bob@example.com"))

	if got, err := st.KindEmailOverrides(ctx, alice.ID); err != nil || len(got) != 0 {
		t.Fatalf("fresh: %v %v", got, err)
	}
	if got, err := st.KindEmailOverride(ctx, alice.ID, "node.offline"); err != nil || got != nil {
		t.Fatalf("fresh one: %v %v", got, err)
	}

	if err := st.SetKindEmailOverrides(ctx, alice.ID, map[string]bool{"node.offline": false, "device.changed": true}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := st.KindEmailOverrides(ctx, alice.ID)
	if len(got) != 2 || got["node.offline"] || !got["device.changed"] {
		t.Fatalf("after set: %v", got)
	}
	if one, _ := st.KindEmailOverride(ctx, alice.ID, "node.offline"); one == nil || *one {
		t.Errorf("one: %v", one)
	}

	// flip one, clear the other, in one call
	if err := st.SetKindEmailOverrides(ctx, alice.ID, map[string]bool{"node.offline": true}, []string{"device.changed"}); err != nil {
		t.Fatal(err)
	}
	got, _ = st.KindEmailOverrides(ctx, alice.ID)
	if len(got) != 1 || !got["node.offline"] {
		t.Fatalf("after flip and clear: %v", got)
	}

	// another account is untouched
	if other, _ := st.KindEmailOverrides(ctx, bob.ID); len(other) != 0 {
		t.Errorf("bob: %v", other)
	}

	// deleting the account deletes its choices
	if err := st.DeleteUser(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT count(*) FROM notify_kind_prefs WHERE user_id = ?`, alice.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows left after delete: %d %v", n, err)
	}
}
