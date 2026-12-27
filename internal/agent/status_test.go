package agent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatusSurvivesAWriteAndARead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	if _, ok, err := ReadStatus(path); ok || err != nil {
		t.Fatalf("missing file: ok %v, err %v; want no state and no error", ok, err)
	}

	want := Status{Version: "1.2.3", Mode: "proxmox", Headboard: "https://headboard.example", Waits: true, Targets: 4, LastError: "sync: 502 Bad Gateway"}
	if err := WriteStatus(path, want); err != nil {
		t.Fatal(err)
	}

	got, ok, err := ReadStatus(path)
	if err != nil || !ok || got != want {
		t.Fatalf("got %+v, ok %v, err %v", got, ok, err)
	}

	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".state-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}

func TestRenderStatusSaysWhatTheAgentLastDid(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	st := Status{
		Version: "1.2.3", Mode: "proxmox", Headboard: "https://headboard.example",
		Started: now.Add(-50 * time.Hour), Waits: true,
		LastAnswer: now.Add(-12 * time.Second), LastApply: now.Add(-3 * time.Hour),
		Targets: 4, Skipped: 1, LastError: "sync: 502 Bad Gateway", ErrorAt: now.Add(-90 * time.Minute),
	}

	var out strings.Builder
	RenderStatus(&out, st, "active", now)

	for _, want := range []string{
		"Version:      1.2.3",
		"Headboard:    https://headboard.example",
		"Service:      active, started 2 days ago",
		"Last answer:  12 s ago (sleeps until a key changes)",
		"Keys checked: 3 h ago, 4 server(s), 1 skipped and retried",
		"Last error:   sync: 502 Bad Gateway (1 h ago)",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestRenderStatusOfAnAgentThatHasDoneNothingYet(t *testing.T) {
	var out strings.Builder
	RenderStatus(&out, Status{Version: "1.2.3"}, "active", time.Now())

	for _, want := range []string{"Last answer:  never (asks every 30 s)", "Keys checked: never", "Last error:   none since it started"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}
