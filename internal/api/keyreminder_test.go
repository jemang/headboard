package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

type fakeReminder struct {
	calls      int
	err        error
	recipients int
}

func (f *fakeReminder) SendTest(context.Context) (int, error) {
	f.calls++
	if f.err != nil {
		return 0, f.err
	}
	return 2, nil
}

func (f *fakeReminder) Recipients(context.Context) (int, error) { return f.recipients, nil }

func reminderAPI(t *testing.T, r KeyReminderSender) (humatest.TestAPI, *store.Store) {
	t.Helper()
	st := openAccountStore(t)
	_, api := humatest.New(t)
	for _, fn := range registrations {
		fn(api, Deps{Store: st, Log: slog.Default(), Sessions: &fakeSessions{}, KeyReminder: r})
	}
	return api, st
}

func TestKeyReminderStatusAndTestMail(t *testing.T) {
	r := &fakeReminder{recipients: 2}
	api, st := reminderAPI(t, r)
	u := localAdmin(t, st, "246813")
	on := auth.WithPrincipal(t.Context(), auth.Principal{User: u, SudoUntil: time.Now().Add(time.Minute)})

	resp := api.DoCtx(on, http.MethodGet, "/api/key-reminders")
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"enabled":true`) ||
		!strings.Contains(resp.Body.String(), `"recipients":2`) {
		t.Fatalf("status: %d %s", resp.Code, resp.Body)
	}

	resp = api.DoCtx(on, http.MethodPost, "/api/key-reminders/test")
	var body struct{ Recipients int }
	_ = json.Unmarshal(resp.Body.Bytes(), &body)
	if resp.Code != http.StatusOK || body.Recipients != 2 || r.calls != 1 {
		t.Fatalf("test mail: %d %s", resp.Code, resp.Body)
	}

	entries, _ := st.ListAudit(t.Context(), store.AuditFilter{Action: "apikey.reminder_test"})
	if len(entries) != 1 || entries[0].ActorLabel != u.Email {
		t.Errorf("audit = %+v", entries)
	}

	r.err = errors.New("connection refused")
	if resp = api.DoCtx(on, http.MethodPost, "/api/key-reminders/test"); resp.Code != http.StatusBadGateway {
		t.Errorf("failed send: %d %s, want 502", resp.Code, resp.Body)
	}
}

func TestKeyReminderNotConfigured(t *testing.T) {
	api, st := reminderAPI(t, nil)
	u := localAdmin(t, st, "246813")
	on := auth.WithPrincipal(t.Context(), auth.Principal{User: u, SudoUntil: time.Now().Add(time.Minute)})

	if resp := api.DoCtx(on, http.MethodGet, "/api/key-reminders"); !strings.Contains(resp.Body.String(), `"enabled":false`) {
		t.Errorf("status: %d %s", resp.Code, resp.Body)
	}
	if resp := api.DoCtx(on, http.MethodPost, "/api/key-reminders/test"); resp.Code != http.StatusConflict {
		t.Errorf("test mail unconfigured: %d %s, want 409", resp.Code, resp.Body)
	}
}

func TestKeyReminderStatusSaysNoRecipients(t *testing.T) {
	r := &fakeReminder{recipients: 0, err: notify.ErrNoRecipients}
	api, st := reminderAPI(t, r)
	u := localAdmin(t, st, "246813")
	on := auth.WithPrincipal(t.Context(), auth.Principal{User: u, SudoUntil: time.Now().Add(time.Minute)})

	if resp := api.DoCtx(on, http.MethodGet, "/api/key-reminders"); !strings.Contains(resp.Body.String(), `"recipients":0`) {
		t.Errorf("status: %d %s", resp.Code, resp.Body)
	}
	if resp := api.DoCtx(on, http.MethodPost, "/api/key-reminders/test"); resp.Code != http.StatusConflict ||
		!strings.Contains(resp.Body.String(), "no recipients") {
		t.Errorf("test mail without recipients: %d %s, want 409", resp.Code, resp.Body)
	}
}
