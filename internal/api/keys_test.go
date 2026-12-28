package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/store"
)

func TestActivePreAuthKeysSkipsExpiredAndUsedSingleUseKeys(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Minute)

	got := activePreAuthKeys([]hs.PreAuthKey{
		{ID: "expired", Expiry: &past},
		{ID: "without-expiry"},
		{ID: "used-single-use", Expiry: &future, Used: true},
		{ID: "used-reusable", Expiry: &future, Used: true, Reusable: true},
		{ID: "future", Expiry: &future},
	}, now)

	ids := make([]string, 0, len(got))
	for _, k := range got {
		ids = append(ids, k.ID)
	}
	if want := []string{"without-expiry", "used-reusable", "future"}; !slices.Equal(ids, want) {
		t.Errorf("activePreAuthKeys = %v, want %v", ids, want)
	}
}

func TestExpireActivePreAuthKeysReportsPartialFailure(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	keys := []hs.PreAuthKey{{ID: "first"}, {ID: "failed", Expiry: &future}}

	expired, failed := expireActivePreAuthKeys(t.Context(), keys, now, func(_ context.Context, id string) error {
		if id == "failed" {
			return errors.New("upstream refused")
		}
		return nil
	})

	if len(expired) != 1 || expired[0] != "first" {
		t.Errorf("expired = %v, want first", expired)
	}
	if len(failed) != 1 || failed[0] != "failed" {
		t.Errorf("failed = %v, want failed", failed)
	}
}

func TestIsProtectedAPIKey(t *testing.T) {
	const prefix = "abcdefghijkl"

	if !isProtectedAPIKey("hskey-api-"+prefix+"secret", prefix) {
		t.Fatal("configured service key was not protected")
	}
	if isProtectedAPIKey("hskey-api-zyxwvutsrqpoother", prefix) {
		t.Fatal("different API key was protected")
	}
}

// keyMutator is a Headscale that holds pre-auth keys and remembers deletions.
type keyMutator struct {
	hs.Mutator
	keys    []hs.PreAuthKey
	deleted []string
}

func (m *keyMutator) ListPreAuthKeys(context.Context, uint) ([]hs.PreAuthKey, error) {
	return m.keys, nil
}

func (m *keyMutator) DeletePreAuthKey(_ context.Context, id string) error {
	m.deleted = append(m.deleted, id)

	return nil
}

func TestDeletePreAuthKey(t *testing.T) {
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	m := &keyMutator{keys: []hs.PreAuthKey{
		{ID: "1", Expiry: &past},
		{ID: "2", Used: true, Expiry: &future},
		{ID: "3", Expiry: &future},
		{ID: "4", Reusable: true, Used: true, Expiry: &future},
	}}

	st := openAccountStore(t)
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, Mutator: m})
	}

	owner := localAdmin(t, st, "246813")
	del := func(ctx context.Context, id string) *httptest.ResponseRecorder {
		return api.DoCtx(ctx, http.MethodDelete, "/api/preauth-keys/"+id)
	}

	if resp := del(as(t, owner, false, false), "1"); resp.Code != http.StatusForbidden || code(t, resp.Body.Bytes()) != "sudo_required" {
		t.Errorf("without sudo: %d %s, want 403 sudo_required", resp.Code, resp.Body)
	}

	ctx := as(t, owner, true, false)

	// A key that can still enrol a device is revoked first, on purpose.
	for _, id := range []string{"3", "4"} {
		if resp := del(ctx, id); resp.Code != http.StatusConflict {
			t.Errorf("key %s can still enrol a device: %d, want 409", id, resp.Code)
		}
	}
	if resp := del(ctx, "99"); resp.Code != http.StatusNotFound {
		t.Errorf("no such key: %d, want 404", resp.Code)
	}
	if len(m.deleted) != 0 {
		t.Fatalf("refused requests deleted keys: %v", m.deleted)
	}

	for _, id := range []string{"1", "2"} {
		if resp := del(ctx, id); resp.Code != http.StatusNoContent {
			t.Errorf("key %s is expired or used: %d %s, want 204", id, resp.Code, resp.Body)
		}
	}
	if len(m.deleted) != 2 || m.deleted[0] != "1" || m.deleted[1] != "2" {
		t.Errorf("deleted = %v, want [1 2]", m.deleted)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Prefixes: []string{"preauthkey."}})
	if len(entries) != 2 || entries[0].Action != "preauthkey.delete" {
		t.Errorf("audit holds %d preauthkey entries, want the 2 deletions", len(entries))
	}
}
