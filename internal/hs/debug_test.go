package hs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/juanfont/headscale/hscontrol/types"
	"tailscale.com/tailcfg"
)

func TestDebugClientVersions(t *testing.T) {
	// Marshal Headscale's own type, exactly as its debug handler does, so a
	// renamed field upstream fails here rather than blanking the column.
	nodes := map[types.NodeID]types.Node{
		1: {ID: 1, Hostinfo: &tailcfg.Hostinfo{IPNVersion: "1.106.4-t88274021a-g0d21e28df"}},
		2: {ID: 2, Hostinfo: &tailcfg.Hostinfo{IPNVersion: "1.98.0"}},
		3: {ID: 3},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/debug/nodestore" {
			http.NotFound(w, r)
			return
		}

		if r.Header.Get("Accept") != "application/json" {
			_, _ = w.Write([]byte("plain text dump"))
			return
		}

		_ = json.NewEncoder(w).Encode(nodes)
	}))
	defer srv.Close()

	got, err := NewDebug(srv.URL+"/", "", time.Second).ClientVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := map[types.NodeID]string{1: "1.106.4-t88274021a-g0d21e28df", 2: "1.98.0"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	for id, v := range want {
		if got[id] != v {
			t.Errorf("node %d: got %q, want %q", id, got[id], v)
		}
	}
}

func TestDebugClientVersionsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	if _, err := NewDebug(srv.URL, "", time.Second).ClientVersions(context.Background()); err == nil {
		t.Fatal("want an error for 403")
	}
}

func TestDebugSendsKeyButNeverLogsIt(t *testing.T) {
	var gotKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("debugkey")
		_, _ = w.Write([]byte("{}"))
	}))

	d := NewDebug(srv.URL, "s3cret+key", time.Second)

	if _, err := d.ClientVersions(context.Background()); err != nil {
		t.Fatal(err)
	}

	if gotKey != "s3cret+key" {
		t.Fatalf("debugkey = %q", gotKey)
	}

	// A transport error must not quote the URL, which carries the key.
	srv.Close()

	_, err := d.ClientVersions(context.Background())
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("err = %v", err)
	}
}

func TestDebugDoesNotFollowRedirects(t *testing.T) {
	var leaked bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer elsewhere.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/steal?"+r.URL.RawQuery, http.StatusFound)
	}))
	defer srv.Close()

	if _, err := NewDebug(srv.URL, "s3cret", time.Second).ClientVersions(context.Background()); err == nil {
		t.Error("a redirect was treated as an answer")
	}
	if leaked {
		t.Error("the redirect was followed, carrying the debug key")
	}
}
