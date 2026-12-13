package store_test

import "testing"

func TestSettingsSaveOverwriteAndReset(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()

	if err := st.PutSetting(ctx, "session_lifetime", "8h"); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSetting(ctx, "session_lifetime", "24h"); err != nil {
		t.Fatal(err)
	}

	got, err := st.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := got["session_lifetime"]; s.Value != "24h" || s.UpdatedAt.IsZero() {
		t.Fatalf("after overwrite: %+v", s)
	}

	if err := st.DeleteSetting(ctx, "session_lifetime"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Settings(ctx)
	if _, ok := got["session_lifetime"]; ok {
		t.Fatal("reset left the setting saved")
	}
}
