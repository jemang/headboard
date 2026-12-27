package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/sshsync"
)

func TestClientSyncHandlesETagAndAuth(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hbk_ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("If-None-Match") == `"1.1"` {
			if r.URL.Query().Get("wait") == "25" {
				w.Header().Set("X-Headboard-Wait", "1")
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if r.URL.RawQuery != "" {
			t.Errorf("a sync without an ETag asked to wait: %q", r.URL.RawQuery)
		}
		w.Header().Set("ETag", `"1.1"`)
		json.NewEncoder(w).Encode(sshsync.SyncResponse{Rev: "1.1", Protocol: sshsync.Protocol, Targets: []sshsync.Target{{Ref: "105"}}})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "hbk_ok", srv.Client())

	// Nothing to compare against yet, so there is nothing to wait for.
	first, err := c.Sync(t.Context(), "", 25*time.Second)
	if err != nil || !first.Changed || first.ETag != `"1.1"` || len(first.Response.Targets) != 1 {
		t.Fatalf("Sync = %+v %v", first, err)
	}

	same, err := c.Sync(t.Context(), first.ETag, 0)
	if err != nil || same.Changed || same.ETag != first.ETag || same.Waits {
		t.Fatalf("304 Sync = %+v %v", same, err)
	}

	held, err := c.Sync(t.Context(), first.ETag, 25*time.Second)
	if err != nil || held.Changed || !held.Waits {
		t.Fatalf("held Sync = %+v %v, want a 304 from a Headboard that waits", held, err)
	}

	bad := NewClient(srv.URL, "hbk_bad", srv.Client())
	if _, err := bad.Sync(t.Context(), "", 0); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("bad token err = %v", err)
	}
}

func TestClientRefusesProtocolMismatch(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol + 1})
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, "hbk_ok", srv.Client()).Sync(t.Context(), "", 0); err == nil {
		t.Fatal("accepted a newer protocol")
	}
}

func TestClientRefusesRedirectToHTTP(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(sshsync.SyncResponse{Protocol: sshsync.Protocol})
	}))
	defer plain.Close()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/api/ssh/agent/sync", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, "hbk_ok", srv.Client()).Sync(t.Context(), "", 0); err == nil {
		t.Fatal("followed a redirect to http")
	}
}

func TestClientRefusesAnOversizedSyncBody(t *testing.T) {
	saved := maxJSON
	maxJSON = 64
	t.Cleanup(func() { maxJSON = saved })

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"rev":"1","protocol":%d,"targets":[],"pad":"%s"}`, sshsync.Protocol, strings.Repeat("x", 500))
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, "hbk_x", srv.Client()).Sync(t.Context(), "", 0); err == nil {
		t.Fatal("an oversized sync body was accepted")
	}
}
