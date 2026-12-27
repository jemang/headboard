package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnitLimitsWhatTheAgentMayUse(t *testing.T) {
	for _, want := range []string{"Nice=10", "CPUQuota=50%", "MemoryMax=512M", "TasksMax=256", "IOSchedulingClass=best-effort", "RuntimeDirectory=headboard-agent"} {
		if !strings.Contains(Unit, want) {
			t.Errorf("unit has no %s", want)
		}
	}
}

// pct exec changes cgroup, namespaces and AppArmor profile. Each of these
// options stops that on a Proxmox host, where it cannot be tested from here.
func TestUnitHasNoSandboxingThatBreaksPct(t *testing.T) {
	for _, bad := range []string{"NoNewPrivileges", "ProtectControlGroups", "ProtectKernelTunables", "ProtectSystem", "PrivateDevices", "RestrictNamespaces", "IOSchedulingClass=idle"} {
		if strings.Contains(Unit, bad) {
			t.Errorf("unit sets %s", bad)
		}
	}
}

func TestRefreshUnitWritesOnlyWhenTheFileDiffers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "headboard-agent.service")

	changed, err := RefreshUnit(path, Unit)
	if err != nil || !changed {
		t.Fatalf("first write: changed %v, err %v", changed, err)
	}

	changed, err = RefreshUnit(path, Unit)
	if err != nil || changed {
		t.Fatalf("second write: changed %v, err %v; want the current file left alone", changed, err)
	}

	if err := os.WriteFile(path, []byte("[Service]\nExecStart=/usr/local/bin/headboard-agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err = RefreshUnit(path, Unit)
	got, _ := os.ReadFile(path)
	if err != nil || !changed || string(got) != Unit {
		t.Fatalf("older unit: changed %v, err %v", changed, err)
	}

	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".headboard-agent-unit-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}
