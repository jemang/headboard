package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/usermerge"
)

// autoMerger is the conservative automatic merge run by the maintenance
// pass: it only sees pairs that usermerge.Duplicate.AutoCandidate accepts
// (same name, exactly one from the identity provider, same non-empty
// e-mail). A refused pair is tried again only once the tailnet changes,
// and each refusal is logged once.
type autoMerger struct {
	headscale usermerge.Headscale
	store     *store.Store
	log       *slog.Logger
	refresh   func(context.Context)

	mu     sync.Mutex
	tried  map[string]uint64
	logged map[string]string
}

func (a *autoMerger) merge(ctx context.Context, d usermerge.Duplicate, revision uint64) bool {
	name := strings.ToLower(d.Name)

	a.mu.Lock()
	if a.tried == nil {
		a.tried, a.logged = map[string]uint64{}, map[string]string{}
	}
	if rev, ok := a.tried[name]; ok && rev == revision {
		a.mu.Unlock()
		return false
	}
	a.tried[name] = revision
	a.mu.Unlock()

	keep, remove, ok := d.Pair()
	if !ok {
		return false
	}

	// No one sees a dialog here; the file-mode note goes into the result's
	// warning, and so into the "Users merged" notification.
	res, err := usermerge.Merge(ctx, a.headscale, a.store, keep.ID, remove.ID, time.Now(), true)
	if res.RefreshErr != nil {
		a.log.Warn("automatic user merge: peer lists not refreshed", "name", d.Name, "err", res.RefreshErr)
	}
	if usermerge.Changed(res) {
		entry := usermerge.AuditEntry(res, err)
		entry.ActorLabel = "system"
		if aerr := a.store.Audit(ctx, entry); aerr != nil {
			a.log.Warn("automatic user merge: audit not written", "name", d.Name, "err", aerr)
		}
		if a.refresh != nil {
			a.refresh(ctx)
		}
	}
	if err != nil {
		a.mu.Lock()
		first := a.logged[name] != err.Error()
		a.logged[name] = err.Error()
		a.mu.Unlock()
		if first {
			a.log.Info("automatic user merge not done", "name", d.Name, "reason", err.Error())
		}
	} else {
		a.log.Info("automatic user merge done", "name", d.Name, "kept", keep.ID, "removed", remove.ID)
	}

	return res.Done
}
