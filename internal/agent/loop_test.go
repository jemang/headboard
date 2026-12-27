package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/sshsync"
)

type nopHost struct{}

func (nopHost) Mode() string { return "local" }
func (nopHost) Discover(context.Context) ([]sshsync.Discovered, error) {
	return []sshsync.Discovered{{Ref: "self"}}, nil
}
func (nopHost) Exec(context.Context, string, string, ...string) (string, error) { return "", nil }

func TestOnceKeepsOldETagWhenReportFails(t *testing.T) {
	var reports atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			reports.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("ETag", `"2.1"`)
		json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
	}))
	defer srv.Close()

	applied := 0
	l := &Loop{
		Client: NewClient(srv.URL, "hbk_ok", srv.Client()),
		Host:   nopHost{},
		Apply: func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
			applied++
			return Result{}
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	out, err := l.Once(t.Context(), `"1.1"`, false)
	if err == nil || out.ETag != `"1.1"` || applied != 1 || reports.Load() != 1 {
		t.Fatalf("tag %q err %v applied %d reports %d", out.ETag, err, applied, reports.Load())
	}
}

type countingHost struct {
	nopHost
	discovered *atomic.Int32
}

func (h countingHost) Discover(ctx context.Context) ([]sshsync.Discovered, error) {
	h.discovered.Add(1)

	return h.nopHost.Discover(ctx)
}

// An idle agent must cost its host nothing: on a Proxmox host discovery is a
// pct call per container, and keys change rarely.
func TestOnceTouchesNothingWhenNothingChanged(t *testing.T) {
	var reports, discovered atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			reports.Add(1)

			return
		}
		if r.URL.Query().Get("wait") != "25" {
			t.Errorf("wait = %q, want the sync to ask Headboard to hold it", r.URL.Query().Get("wait"))
		}
		w.Header().Set("X-Headboard-Wait", "1")
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	applied := 0
	l := &Loop{
		Client: NewClient(srv.URL, "hbk_ok", srv.Client()),
		Host:   countingHost{discovered: &discovered},
		Apply: func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
			applied++
			return Result{}
		},
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wait: 25 * time.Second,
	}

	out, err := l.Once(t.Context(), `"1.1"`, false)
	if err != nil || out.ETag != `"1.1"` || !out.Waits {
		t.Fatalf("outcome %+v err %v", out, err)
	}
	if applied != 0 || discovered.Load() != 0 || reports.Load() != 0 {
		t.Fatalf("applied %d, discoveries %d, reports %d on a 304; want none", applied, discovered.Load(), reports.Load())
	}
}

// A skipped target (stopped LXC, missing user, failed exec) gets no retry from
// the server, so the agent must ask again rather than sit on a 304.
func TestOnceKeepsOldETagWhenApplySkipsWork(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("ETag", `"3.1"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
		}
	}))
	defer srv.Close()

	l := &Loop{
		Client: NewClient(srv.URL, "hbk_ok", srv.Client()),
		Host:   nopHost{},
		Apply: func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
			return Result{Warnings: []sshsync.Warning{{Ref: "105", Message: "target is not running"}}}
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	out, err := l.Once(t.Context(), `"1.1"`, false)
	if err != nil || out.ETag != `"1.1"` || !out.Retry {
		t.Fatalf("outcome %+v err %v, want the old ETag kept for a retry", out, err)
	}
}

type slowHost struct{ nopHost }

func (slowHost) Discover(context.Context) ([]sshsync.Discovered, error) {
	time.Sleep(80 * time.Millisecond)
	return []sshsync.Discovered{{Ref: "self"}}, nil
}

func quietLoop(srv *httptest.Server, h Host, apply Applier) *Loop {
	return &Loop{
		Client:    NewClient(srv.URL, "hbk_ok", srv.Client()),
		Host:      h,
		Apply:     apply,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Interval:  100 * time.Millisecond,
		FullEvery: time.Hour,
		MinGap:    time.Millisecond,
	}
}

func noWork(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result { return Result{} }

// The interval is measured start to start: a slow cycle must not add its own
// duration to the wait, or a 30 s interval becomes 60 s on a busy host. The
// server here answers at once, as a Headboard from before held syncs does.
func TestRunPollsStartToStart(t *testing.T) {
	var syncs atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			// A new ETag each time, so every cycle discovers and applies.
			w.Header().Set("ETag", fmt.Sprintf(`"%d"`, syncs.Add(1)))
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 620*time.Millisecond)
	defer cancel()
	quietLoop(srv, slowHost{}, noWork).Run(ctx)

	if n := syncs.Load(); n < 5 {
		t.Fatalf("%d polls in 620 ms with a 100 ms interval and 80 ms cycles; the wait is not subtracting the cycle time", n)
	}
}

// A Headboard that answers 304 at once must be polled at the interval, never
// in a loop: that is every Headboard older than held syncs.
func TestRunKeepsTheIntervalWhenHeadboardDoesNotWait(t *testing.T) {
	var syncs atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if syncs.Add(1) == 1 {
				w.Header().Set("ETag", `"1"`)
				json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})

				return
			}
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 450*time.Millisecond)
	defer cancel()
	quietLoop(srv, nopHost{}, noWork).Run(ctx)

	if n := syncs.Load(); n > 6 {
		t.Fatalf("%d polls in 450 ms with a 100 ms interval; an instant 304 was asked again at once", n)
	}
}

// A Headboard that holds the sync is asked again as soon as it answers: the
// waiting happens in the request, so a pause on top would only delay a
// revocation.
func TestRunAsksAgainAtOnceWhenHeadboardWaits(t *testing.T) {
	var syncs atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("X-Headboard-Wait", "1")
			if syncs.Add(1) == 1 {
				w.Header().Set("ETag", `"1"`)
				json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})

				return
			}
			time.Sleep(20 * time.Millisecond)
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer srv.Close()

	l := quietLoop(srv, nopHost{}, noWork)
	l.Interval = 10 * time.Second
	l.Wait = 25 * time.Second

	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	l.Run(ctx)

	if n := syncs.Load(); n < 8 {
		t.Fatalf("%d polls in 400 ms against 20 ms held syncs; the agent paused between them", n)
	}
}

// Skipped work is retried at the interval even when Headboard waits: with the
// old ETag kept, the sync answers at once, and that must not become a loop of
// pct calls against a container that is down.
func TestRunSpacesRetriesOfSkippedWork(t *testing.T) {
	var applies atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("X-Headboard-Wait", "1")
			w.Header().Set("ETag", `"2"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
		}
	}))
	defer srv.Close()

	skipping := func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
		applies.Add(1)

		return Result{Warnings: []sshsync.Warning{{Ref: "105", Message: "target is not running"}}}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 450*time.Millisecond)
	defer cancel()
	quietLoop(srv, nopHost{}, skipping).Run(ctx)

	if n := applies.Load(); n > 6 {
		t.Fatalf("%d applies in 450 ms with a 100 ms interval; skipped work was retried in a loop", n)
	}
}

// `headboard-agent status` reads what the loop records, so each cycle has to
// leave what it did: an answer, and an error when there was one.
func TestRunRecordsWhatEachCycleDid(t *testing.T) {
	var syncs atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			return
		}
		switch syncs.Add(1) {
		case 1:
			w.Header().Set("X-Headboard-Wait", "1")
			w.Header().Set("ETag", `"1"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol, Targets: []sshsync.Target{{Ref: "105"}, {Ref: "106"}}})
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	var seen []Status
	l := quietLoop(srv, nopHost{}, noWork)
	l.Version = "1.2.3"
	l.Record = func(st Status) { seen = append(seen, st) }

	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	l.Run(ctx)

	if len(seen) < 2 {
		t.Fatalf("%d states recorded, want one per cycle", len(seen))
	}

	first, last := seen[0], seen[len(seen)-1]
	if first.Version != "1.2.3" || first.Mode != "local" || !first.Waits || first.Targets != 2 || first.LastApply.IsZero() || first.LastError != "" {
		t.Fatalf("first state = %+v", first)
	}
	if last.LastError != "sync: 502 Bad Gateway" || last.ErrorAt.IsZero() || last.Targets != 2 {
		t.Fatalf("last state = %+v, want the error kept beside the last good apply", last)
	}
}

// A target that stays down is asked about less and less often.
func TestRunBacksOffRetriesOfWorkThatStaysSkipped(t *testing.T) {
	var applies atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("X-Headboard-Wait", "1")
			w.Header().Set("ETag", `"2"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
		}
	}))
	defer srv.Close()

	skipping := func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
		applies.Add(1)

		return Result{Warnings: []sshsync.Warning{{Ref: "105", Message: "target is not running"}}}
	}

	l := quietLoop(srv, nopHost{}, skipping)
	l.Interval = 40 * time.Millisecond

	ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
	defer cancel()
	l.Run(ctx)

	// Gaps of 40, 80, 160, 320 ms: five applies, not the seventeen a fixed
	// 40 ms gap would make.
	if n := applies.Load(); n < 3 || n > 7 {
		t.Fatalf("%d applies in 700 ms; want the retries to spread out", n)
	}
}

// A user this host refuses is the host's decision. Asking again cannot change
// it, so it must not keep the agent busy the way a stopped container does.
func TestOnceDoesNotRetryWhatTheHostRefuses(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("ETag", `"3"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
		}
	}))
	defer srv.Close()

	refusing := func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
		return Result{Warnings: []sshsync.Warning{{Ref: "105", UnixUser: "root", Message: "refused"}}, Refused: 1}
	}

	out, err := quietLoop(srv, nopHost{}, refusing).Once(t.Context(), `"1"`, false)
	if err != nil || out.Retry || out.ETag != `"3"` {
		t.Fatalf("outcome %+v, err %v; want the new ETag kept and no retry", out, err)
	}
}

// Headboard can ask an agent to update. The agent says it can, applies keys
// first, then updates once.
func TestRunUpdatesItselfWhenHeadboardAsks(t *testing.T) {
	var syncs, updates atomic.Int32

	var features atomic.Value

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var rep sshsync.Report
			json.NewDecoder(r.Body).Decode(&rep)
			features.Store(rep.Features)

			return
		}
		if got := r.Header.Get("User-Agent"); got != "headboard-agent/1.2.3" {
			t.Errorf("User-Agent = %q", got)
		}

		w.Header().Set("X-Headboard-Wait", "1")
		if syncs.Add(1) == 1 {
			w.Header().Set("ETag", `"1"`)
			json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol, Update: true})

			return
		}
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	applied := false
	l := quietLoop(srv, nopHost{}, func(context.Context, Host, []sshsync.Discovered, []sshsync.Target) Result {
		applied = true

		return Result{}
	})
	l.Client.Version = "1.2.3"
	l.Wait = 25 * time.Second
	l.SelfUpdate = func(context.Context) error {
		if !applied {
			t.Error("the update ran before the keys were applied")
		}
		updates.Add(1)

		return nil
	}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	l.Run(ctx)

	if updates.Load() != 1 {
		t.Fatalf("%d updates, want exactly one for one request", updates.Load())
	}
	if got, _ := features.Load().([]string); len(got) != 1 || got[0] != sshsync.FeatureUpdate {
		t.Fatalf("features = %v, want the agent to say it can update", got)
	}
}
