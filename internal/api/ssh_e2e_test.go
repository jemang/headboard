package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/jemang/headboard/internal/agent"
	"github.com/jemang/headboard/internal/sshsync"
)

type oneTarget struct{}

func (oneTarget) Mode() string { return "proxmox" }
func (oneTarget) Discover(context.Context) ([]sshsync.Discovered, error) {
	return []sshsync.Discovered{{Ref: "105", Hostname: "app-1", IPs: []string{"192.0.2.10"}}}, nil
}
func (oneTarget) Exec(context.Context, string, string, ...string) (string, error) { return "", nil }

func TestAgentRoundTripRecordsWriteThenClear(t *testing.T) {
	h, raw, st := agentFixture(t)

	router := chi.NewRouter()
	h.register(humachi.New(router, Config("test")))
	srv := httptest.NewTLSServer(router)
	defer srv.Close()

	var sent []sshsync.Target
	l := &agent.Loop{
		Client: agent.NewClient(srv.URL, raw, srv.Client()),
		Host:   oneTarget{},
		Apply: func(_ context.Context, _ agent.Host, _ []sshsync.Discovered, ts []sshsync.Target) agent.Result {
			sent = ts
			r := agent.Result{}
			for _, tg := range ts {
				for u := range tg.Users {
					r.Applied = append(r.Applied, sshsync.Pair{Ref: tg.Ref, UnixUser: u})
				}
				for _, u := range tg.Clear {
					r.Cleared = append(r.Cleared, sshsync.Pair{Ref: tg.Ref, UnixUser: u})
				}
			}
			return r
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	first, err := l.Once(t.Context(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(sent[0].Users["sysadmin"]) != 1 {
		t.Fatalf("first sync sent %+v", sent)
	}

	if err := st.SetSSHRow(t.Context(), "app", "sysadmin", nil); err != nil {
		t.Fatal(err)
	}

	if _, err := l.Once(t.Context(), first.ETag, false); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(sent[0].Clear) != 1 || sent[0].Clear[0] != "sysadmin" {
		t.Fatalf("second sync sent %+v", sent)
	}

	if m, _ := st.ListSSHManaged(t.Context()); len(m) != 0 {
		t.Fatalf("clear not acknowledged: %+v", m)
	}
}

// The whole path over HTTP: an idle agent sleeps inside one held sync, learns
// from the answer that Headboard waits, and is woken by a key change.
func TestIdleAgentSleepsInTheSyncAndWakesOnAKeyChange(t *testing.T) {
	h, raw, st := agentFixture(t)
	h.tick = 10 * time.Millisecond

	router := chi.NewRouter()
	h.register(humachi.New(router, Config("test")))
	srv := httptest.NewTLSServer(router)
	defer srv.Close()

	applies := 0
	var sent []sshsync.Target
	l := &agent.Loop{
		Client: agent.NewClient(srv.URL, raw, srv.Client()),
		Host:   oneTarget{},
		Apply: func(_ context.Context, _ agent.Host, _ []sshsync.Discovered, ts []sshsync.Target) agent.Result {
			applies++
			sent = ts

			return agent.Result{}
		},
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Wait: time.Second,
	}

	first, err := l.Once(t.Context(), "", true)
	if err != nil || !first.Waits {
		t.Fatalf("first cycle: %+v, %v; want Headboard to say it holds syncs", first, err)
	}

	started := time.Now()
	idle, err := l.Once(t.Context(), first.ETag, false)
	if err != nil || applies != 1 || !idle.Waits || idle.ETag != first.ETag {
		t.Fatalf("idle cycle: %+v, %v, %d applies", idle, err, applies)
	}
	if took := time.Since(started); took < 900*time.Millisecond {
		t.Fatalf("the idle sync came back after %s; it was not held", took)
	}

	go func() {
		time.Sleep(60 * time.Millisecond)
		addKey(t, st)
	}()

	l.Wait = 20 * time.Second
	started = time.Now()
	woken, err := l.Once(t.Context(), first.ETag, false)
	if err != nil || applies != 2 || woken.ETag == first.ETag {
		t.Fatalf("woken cycle: %+v, %v, %d applies", woken, err, applies)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("a new key took %s to reach the agent", took)
	}
	if len(sent) != 1 || len(sent[0].Users["sysadmin"]) != 2 {
		t.Fatalf("the agent was sent %+v", sent)
	}
}
