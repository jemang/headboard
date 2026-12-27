package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestImportantDevicesAreMarkedAndCleared(t *testing.T) {
	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "headboard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx, now := t.Context(), time.Now()

	if got, err := st.ImportantDevices(ctx); err != nil || len(got) != 0 {
		t.Fatalf("fresh store: %v %v", got, err)
	}

	// Marking twice is one mark, not an error.
	for range 2 {
		if err := st.SetDeviceImportant(ctx, 7, true, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetDeviceImportant(ctx, 9, true, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ImportantDevices(ctx); len(got) != 2 || !got[7] || !got[9] {
		t.Errorf("after marking 7 and 9: %v", got)
	}

	// Clearing one leaves the other; clearing an unmarked device is a no-op.
	if err := st.SetDeviceImportant(ctx, 7, false, now); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeviceImportant(ctx, 123, false, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ImportantDevices(ctx); len(got) != 1 || !got[9] {
		t.Errorf("after clearing 7: %v", got)
	}
}
