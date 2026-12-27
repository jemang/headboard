package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// StatePath is where the running service leaves what `headboard-agent status`
// prints. /run is memory: nothing is written to the host's disk for it.
const StatePath = "/run/headboard-agent/state.json"

// Status is what the service last did, for someone on the host who wants to
// know why a key has or has not arrived without reading the journal.
type Status struct {
	Version   string    `json:"version"`
	Mode      string    `json:"mode"`
	Headboard string    `json:"headboard"`
	Started   time.Time `json:"started"`
	// Waits is set when Headboard holds each sync open, so the agent sleeps
	// in the request. Otherwise it asks every Interval.
	Waits bool `json:"waits"`
	// LastAnswer is the last time Headboard answered at all.
	LastAnswer time.Time `json:"last_answer"`
	// LastApply is the last time keys were written or checked on the host.
	LastApply time.Time `json:"last_apply"`
	Targets   int       `json:"targets"`
	Skipped   int       `json:"skipped"`
	LastError string    `json:"last_error,omitempty"`
	ErrorAt   time.Time `json:"error_at"`
}

// WriteStatus replaces the state file whole. A missing directory is not an
// error worth stopping for: the agent then runs outside its unit.
func WriteStatus(path string, st Status) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

// ReadStatus returns ok false when the service has left no state yet.
func ReadStatus(path string) (st Status, ok bool, err error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, false, nil
	}
	if err != nil {
		return Status{}, false, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return Status{}, false, fmt.Errorf("%s: %w", path, err)
	}

	return st, true, nil
}

func ago(now, then time.Time) string {
	if then.IsZero() {
		return "never"
	}

	d := now.Sub(then)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}

	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

// RenderStatus prints st as the lines of `headboard-agent status`. service is
// what systemd says about the unit ("active", "inactive", ...).
func RenderStatus(w io.Writer, st Status, service string, now time.Time) {
	line := func(label, value string) { fmt.Fprintf(w, "%-14s%s\n", label, value) }

	line("Version:", st.Version)
	line("Headboard:", st.Headboard)
	line("Mode:", st.Mode)
	line("Service:", service+", started "+ago(now, st.Started))

	how := "asks every 30 s"
	if st.Waits {
		how = "sleeps until a key changes"
	}
	line("Last answer:", ago(now, st.LastAnswer)+" ("+how+")")

	applied := ago(now, st.LastApply)
	if !st.LastApply.IsZero() {
		applied += fmt.Sprintf(", %d server(s)", st.Targets)
		if st.Skipped > 0 {
			applied += fmt.Sprintf(", %d skipped and retried", st.Skipped)
		}
	}
	line("Keys checked:", applied)

	if st.LastError == "" {
		line("Last error:", "none since it started")
	} else {
		line("Last error:", st.LastError+" ("+ago(now, st.ErrorAt)+")")
	}
}
