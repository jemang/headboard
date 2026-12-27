package agent

import (
	"errors"
	"os"
	"path/filepath"
)

// Unit is the systemd unit the agent runs under. It lives in the agent, not
// in the installer, so `headboard-agent update` brings an installed host's
// unit up to date without a reinstall.
//
// Only resource limits. Sandboxing options such as NoNewPrivileges,
// ProtectControlGroups or ProtectKernelTunables are left out on purpose:
// `pct exec` enters a container's namespaces, cgroup and AppArmor profile,
// and those options stop it.
const Unit = `[Unit]
Description=Headboard SSH key agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/headboard-agent
Restart=on-failure
RestartSec=10
RuntimeDirectory=headboard-agent
RuntimeDirectoryMode=0700
# Keys change rarely and nothing the agent does is urgent enough to compete
# with the host's own work. Best-effort I/O at the lowest priority, not the
# idle class: an idle-class write can wait forever on a busy disk, and that
# write may be a revocation.
Nice=10
IOSchedulingClass=best-effort
IOSchedulingPriority=7
CPUQuota=50%
MemoryMax=512M
TasksMax=256

[Install]
WantedBy=multi-user.target
`

// RefreshUnit makes the file at path hold want. changed is false when it
// already did. The file is replaced whole or not at all.
func RefreshUnit(path, want string) (changed bool, err error) {
	have, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err == nil && string(have) == want {
		return false, nil
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".headboard-agent-unit-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.WriteString(want)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}

	return err == nil, err
}
