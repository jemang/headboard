package agent

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jemang/headboard/internal/sshsync"
)

// Host is where targets live: a Proxmox host's containers, or this machine.
type Host interface {
	Mode() string
	Discover(ctx context.Context) ([]sshsync.Discovered, error)
	// Exec runs argv inside target ref with stdin, returning stdout.
	Exec(ctx context.Context, ref, stdin string, argv ...string) (string, error)
}

type Result struct {
	Applied    []sshsync.Pair
	Cleared    []sshsync.Pair
	Mismatched []string
	Warnings   []sshsync.Warning
	Unmanaged  []sshsync.Unmanaged
	// Refused counts the warnings that are this host's own decision. Asking
	// again will not change them, so they are not retried.
	Refused int
}

type Applier func(ctx context.Context, h Host, discovered []sshsync.Discovered, targets []sshsync.Target) Result

type Loop struct {
	Client  *Client
	Host    Host
	Apply   Applier
	Version string
	Log     *slog.Logger
	// Interval spaces polls of a Headboard that answers at once, and retries
	// of work that was skipped.
	Interval time.Duration
	// Wait is how long Headboard may hold a sync while nothing changed.
	Wait time.Duration
	// FullEvery is how often everything is checked again without being asked.
	FullEvery time.Duration
	// MinGap spaces polls of a Headboard that holds each one open, so a burst
	// of changes cannot turn into a busy loop. Zero means a second.
	MinGap time.Duration
	// Record, when set, is given the state after every cycle.
	Record func(Status)
	// SelfUpdate, when set, is run when Headboard asks the agent to update.
	// It replaces the binary and restarts the service, so it may not return.
	SelfUpdate func(context.Context) error
}

// Outcome is what one cycle left for the next.
type Outcome struct {
	// ETag to send next time. It stays the old one when the report failed
	// after files were written or work was skipped, so the next cycle syncs
	// and reports again instead of getting a 304 and never recording it.
	ETag string
	// Waits is set when Headboard held, or would hold, the sync open.
	Waits bool
	// Retry is set when a target was skipped. No change on the server will
	// wake that up, so the agent asks again after Interval.
	Retry bool
	// Applied is set when the host was looked at and keys were applied.
	Applied bool
	Targets int
	Skipped int
	// Update is set when Headboard asked the agent to update itself.
	Update bool
}

// Once runs one cycle. While nothing changed it touches nothing on the host:
// no discovery, no report. Discovery runs only right before keys are applied.
func (l *Loop) Once(ctx context.Context, etag string, force bool) (Outcome, error) {
	ask, wait := etag, l.Wait
	if force {
		ask, wait = "", 0
	}

	res, err := l.Client.Sync(ctx, ask, wait)
	out := Outcome{ETag: etag, Waits: res.Waits}
	if err != nil || !res.Changed {
		return out, err
	}

	out.Update = res.Response.Update

	discovered, err := l.Host.Discover(ctx)
	if err != nil {
		return out, err
	}

	r := l.Apply(ctx, l.Host, discovered, res.Response.Targets)
	out.Applied, out.Targets, out.Skipped = true, len(res.Response.Targets), len(r.Warnings)
	rep := sshsync.Report{
		Mode: l.Host.Mode(), Version: l.Version, Protocol: sshsync.Protocol, Discovered: discovered,
		Applied: r.Applied, Cleared: r.Cleared, Mismatched: r.Mismatched, Warnings: r.Warnings, Unmanaged: r.Unmanaged,
	}
	if l.SelfUpdate != nil {
		rep.Features = []string{sshsync.FeatureUpdate}
	}
	for _, w := range r.Warnings {
		l.Log.Warn("target skipped", "ref", w.Ref, "unix_user", w.UnixUser, "reason", w.Message)
	}

	if err := l.Client.Report(ctx, rep); err != nil {
		return out, err
	}

	if len(rep.Warnings) > r.Refused {
		out.Retry = true

		return out, nil
	}

	out.ETag = res.ETag

	return out, nil
}

// Run syncs until ctx ends or the token is rejected.
func (l *Loop) Run(ctx context.Context) error {
	etag := ""
	var lastFull time.Time
	backoff := l.Interval
	// Skipped work is asked for again further and further apart: a container
	// that stays down, or a unix user that never existed, must not cost a
	// round of host commands every 30 s for ever.
	retryGap := l.Interval
	st := Status{Version: l.Version, Mode: l.Host.Mode(), Headboard: l.Client.base, Started: time.Now()}

	for {
		force := time.Since(lastFull) >= l.FullEvery
		started := time.Now()
		out, err := l.Once(ctx, etag, force)

		if l.Record != nil && ctx.Err() == nil {
			now := time.Now()
			if err != nil {
				st.LastError, st.ErrorAt = err.Error(), now
			} else {
				st.LastAnswer, st.Waits = now, out.Waits
			}
			if out.Applied {
				st.LastApply, st.Targets, st.Skipped = now, out.Targets, out.Skipped
			}
			l.Record(st)
		}

		// Keys first, then the update: a request to update must never hold
		// back a removal that came with it.
		if out.Update && l.SelfUpdate != nil && ctx.Err() == nil {
			l.Log.Info("Headboard asked this agent to update")

			if uerr := l.SelfUpdate(ctx); uerr != nil {
				l.Log.Warn("update failed; still running the old version", "err", uerr)

				if l.Record != nil {
					st.LastError, st.ErrorAt = "update: "+uerr.Error(), time.Now()
					l.Record(st)
				}
			}
		}

		var pause time.Duration

		switch {
		case errors.Is(err, ErrUnauthorized):
			l.Log.Error("agent token rejected; stopping. Keys already written stay in place.")

			return nil
		case err != nil:
			backoff = min(backoff*2, 5*time.Minute)
			pause = backoff
			l.Log.Warn("sync failed; files left as they are", "err", err, "retry_in", backoff)
		default:
			etag = out.ETag
			backoff = l.Interval
			if force {
				lastFull = time.Now()
			}

			// Spaced start to start: on a Proxmox host a cycle of pct calls
			// can itself take half the interval, and waiting a full interval
			// after it would double the time a revocation takes to land.
			gap := l.Interval

			switch {
			case out.Retry:
				gap = retryGap
				retryGap = min(retryGap*2, 5*time.Minute)
			case out.Waits:
				retryGap = l.Interval
				gap = l.MinGap
				if gap <= 0 {
					gap = time.Second
				}
			default:
				retryGap = l.Interval
			}
			pause = max(0, gap-time.Since(started))
		}

		jitter := time.Duration(rand.Int64N(int64(l.Interval/5) + 1))
		if err == nil && out.Waits && !out.Retry {
			jitter = 0
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause + jitter):
		}
	}
}
