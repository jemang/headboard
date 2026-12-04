package hs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// VersionWatch keeps the version probe current.
//
// The probe used to run once at startup, so a banner raised while Headscale
// was being upgraded (or while its /version failed) stayed on every page until
// Headboard restarted. The watch re-runs it on an interval; the banner and the
// version notification follow the latest answer.
type VersionWatch struct {
	client          Client
	compiledAgainst string
	log             *slog.Logger
	timeout         time.Duration

	mu    sync.RWMutex
	probe Probe
	known bool
}

// NewVersionWatch returns a watch with no answer yet. Call Check once before
// serving so the first page already has the version.
func NewVersionWatch(c Client, compiledAgainst string, timeout time.Duration, log *slog.Logger) *VersionWatch {
	return &VersionWatch{client: c, compiledAgainst: compiledAgainst, timeout: timeout, log: log}
}

// Current is the latest successful probe. known is false until Headscale has
// answered /version at least once.
func (w *VersionWatch) Current() (p Probe, known bool) {
	if w == nil {
		return Probe{}, false
	}

	w.mu.RLock()
	defer w.mu.RUnlock()

	return w.probe, w.known
}

// Check asks Headscale for its version once.
//
// A failed probe keeps the last good answer: one timeout should not flip a
// verified server to "version unknown". It logs only when the answer changes,
// so the interval does not repeat the same line every few minutes.
func (w *VersionWatch) Check(ctx context.Context) error {
	if w.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, w.timeout)
		defer cancel()
	}

	v, err := w.client.Version(ctx)
	if err != nil {
		return err
	}

	p := Probe{Server: v.Version, CompiledAgainst: w.compiledAgainst, Match: sameMinor(v.Version, w.compiledAgainst)}

	w.mu.Lock()
	changed := !w.known || w.probe != p
	w.probe, w.known = p, true
	w.mu.Unlock()

	if changed {
		logProbe(w.log, p)
	}

	return nil
}

// Run re-checks every interval until ctx ends.
func (w *VersionWatch) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := w.Check(ctx); err != nil {
				w.log.Debug("headscale version probe failed; keeping the last answer", "err", err)
			}
		}
	}
}
