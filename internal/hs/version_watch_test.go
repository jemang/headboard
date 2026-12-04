package hs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/juanfont/headscale/hscontrol/types"
)

// switchable answers /version with whatever the test sets.
type switchable struct {
	version string
	err     error
}

func (s *switchable) Version(context.Context) (Version, error) {
	return Version{Version: s.version}, s.err
}
func (*switchable) ListNodes(context.Context) ([]types.Node, error) { return nil, nil }
func (*switchable) ListUsers(context.Context) ([]types.User, error) { return nil, nil }
func (*switchable) Policy(context.Context) (Policy, error)          { return Policy{}, nil }

// Retest 2 item 29: the probe ran at startup only, so the banner stayed after
// the version was restored.
func TestVersionWatchFollowsTheServer(t *testing.T) {
	c := &switchable{err: errors.New("version endpoint failing")}
	w := NewVersionWatch(c, "v0.29.3", 0, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := w.Check(t.Context()); err == nil {
		t.Fatal("want the failure reported")
	}
	if _, known := w.Current(); known {
		t.Fatal("known before any answer")
	}

	c.version, c.err = "v0.28.0", nil
	_ = w.Check(t.Context())
	if p, known := w.Current(); !known || p.Match || p.Server != "v0.28.0" {
		t.Fatalf("mismatch: %+v %v", p, known)
	}

	// A failed re-check keeps the last answer instead of flipping to unknown.
	c.err = errors.New("timeout")
	_ = w.Check(t.Context())
	if p, known := w.Current(); !known || p.Server != "v0.28.0" {
		t.Fatalf("after failure: %+v %v", p, known)
	}

	c.version, c.err = "v0.29.3", nil
	_ = w.Check(t.Context())
	if p, known := w.Current(); !known || !p.Match {
		t.Fatalf("restored: %+v %v", p, known)
	}
}

func TestNilVersionWatchIsUnknown(t *testing.T) {
	var w *VersionWatch
	if _, known := w.Current(); known {
		t.Fatal("nil watch reported a version")
	}
}
