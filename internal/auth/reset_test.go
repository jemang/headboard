package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/store"
)

type sentMail struct {
	to            []string
	subject, body string
}

type fakeMailer struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *fakeMailer) Send(_ context.Context, to []string, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to: to, subject: subject, body: body})

	return nil
}

func (m *fakeMailer) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]sentMail(nil), m.sent...)
}

// newResetRig is the setup rig with password reset on, a mail sender that
// keeps what it is given, and the member already holding a password.
func newResetRig(t *testing.T) (*setupRig, *fakeMailer) {
	t.Helper()

	r := newSetupRig(t)
	// The member used their setup link long ago: a link given a moment ago
	// would hold a reset back, like any other recent link.
	if _, err := r.st.CompleteSetup(t.Context(), SetupTokenHash(r.token), "an-old-hash", time.Now()); err != nil {
		t.Fatal(err)
	}

	m := &fakeMailer{}
	r.a.EnablePasswordReset(m, "https://h.example.com/manage")
	// Inline, so a test sees the mail as soon as the request returns.
	r.a.resetRun = func(f func()) { f() }

	return r, m
}

func forgot(r *setupRig, email, addr string) int {
	return r.post("/auth/password/forgot", map[string]string{"email": email}, addr).Code
}

// resetToken reads the token out of the link in a reset mail.
func resetToken(t *testing.T, body string) string {
	t.Helper()

	const prefix = "https://h.example.com/manage/setup#"
	i := strings.Index(body, prefix)
	if i < 0 {
		t.Fatalf("no link in the mail:\n%s", body)
	}

	return strings.Fields(body[i+len(prefix):])[0]
}

func TestForgotPasswordIsOffWithoutAMailServer(t *testing.T) {
	r := newSetupRig(t)

	if r.a.PasswordResetEnabled() {
		t.Error("password reset is on without a mail sender")
	}
	if code := forgot(r, "alice@example.com", "192.0.2.1"); code != http.StatusNotFound {
		t.Errorf("status %d, want 404", code)
	}
}

func TestForgotPasswordMailsAShortLivedLink(t *testing.T) {
	r, m := newResetRig(t)

	if code := forgot(r, " ALICE@example.com ", "192.0.2.1"); code != http.StatusAccepted {
		t.Fatalf("status %d, want 202", code)
	}

	sent := m.all()
	if len(sent) != 1 || len(sent[0].to) != 1 || sent[0].to[0] != "alice@example.com" {
		t.Fatalf("mail: %+v, want one to alice@example.com", sent)
	}
	if !strings.Contains(sent[0].body, "30 minutes") {
		t.Errorf("the mail does not say how long the link works:\n%s", sent[0].body)
	}

	token := resetToken(t, sent[0].body)

	// Only the hash is stored, and the link is good for 30 minutes.
	now := time.Now()
	if _, err := r.st.SetupTokenUser(t.Context(), SetupTokenHash(token), now.Add(29*time.Minute)); err != nil {
		t.Errorf("the link 29 minutes later: %v, want it to work", err)
	}
	if _, err := r.st.SetupTokenUser(t.Context(), SetupTokenHash(token), now.Add(31*time.Minute)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the link 31 minutes later: %v, want ErrNotFound", err)
	}
	if _, err := r.st.SetupTokenUser(t.Context(), token, now); !errors.Is(err, store.ErrNotFound) {
		t.Error("the token itself is stored, not its hash")
	}

	done := r.post("/auth/setup/complete", map[string]string{"token": token, "password": "a new long password"}, "192.0.2.1")
	if done.Code != http.StatusNoContent {
		t.Fatalf("choosing the new password: %d %s", done.Code, done.Body)
	}

	in := r.post("/auth/login", map[string]string{"email": "alice@example.com", "password": "a new long password"}, "192.0.2.9")
	if in.Code != http.StatusNoContent {
		t.Errorf("signing in with the new password: %d %s", in.Code, in.Body)
	}

	again := r.post("/auth/setup/complete", map[string]string{"token": token, "password": "another long password"}, "192.0.2.1")
	if again.Code != http.StatusNotFound {
		t.Errorf("the same link a second time: %d, want 404", again.Code)
	}
}

func TestForgotPasswordAnswersTheSameForAnyAddress(t *testing.T) {
	r, m := newResetRig(t)

	// An account from an identity provider has no password here.
	if _, err := r.st.UpsertLogin(t.Context(), store.User{OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc", Email: "carol@example.com"}); err != nil {
		t.Fatal(err)
	}

	// A member who has not chosen a password yet keeps the link they were given.
	fresh, err := r.st.CreateLocalMember(t.Context(), store.NewMember{Email: "dave@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.IssueSetupToken(t.Context(), fresh.ID, "the-admins-link", time.Now().Add(SetupLinkTTL)); err != nil {
		t.Fatal(err)
	}

	// Someone who was shut out does not get back in by e-mail.
	out, err := r.st.CreateLocalMember(t.Context(), store.NewMember{Email: "eve@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetPassword(t.Context(), out.ID, "a-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.SetAdmission(t.Context(), out.ID, store.AdmissionRejected); err != nil {
		t.Fatal(err)
	}

	known := r.post("/auth/password/forgot", map[string]string{"email": "alice@example.com"}, "192.0.2.1")

	for i, email := range []string{"nobody@example.com", "carol@example.com", "dave@example.com", "eve@example.com", "not an address"} {
		w := r.post("/auth/password/forgot", map[string]string{"email": email}, "192.0.2.1"+string(rune('0'+i)))
		if w.Code != known.Code || w.Body.String() != known.Body.String() {
			t.Errorf("%q: %d %q, want the same answer as for an account: %d %q", email, w.Code, w.Body, known.Code, known.Body)
		}
	}

	if sent := m.all(); len(sent) != 1 || sent[0].to[0] != "alice@example.com" {
		t.Errorf("mail: %+v, want only the one to alice@example.com", sent)
	}
	if _, err := r.st.SetupTokenUser(t.Context(), "the-admins-link", time.Now()); err != nil {
		t.Errorf("the link an administrator gave was replaced: %v", err)
	}
}

func TestForgotPasswordMailsOneAccountOnceInAWhile(t *testing.T) {
	r, m := newResetRig(t)

	for _, addr := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		if code := forgot(r, "alice@example.com", addr); code != http.StatusAccepted {
			t.Fatalf("from %s: %d, want 202", addr, code)
		}
	}

	if n := len(m.all()); n != 1 {
		t.Errorf("%d mails for one account, want 1", n)
	}
}

func TestForgotPasswordLimitsOneAddress(t *testing.T) {
	r, _ := newResetRig(t)

	for i := range resetRequestsPerWindow {
		if code := forgot(r, "nobody@example.com", "192.0.2.1"); code != http.StatusAccepted {
			t.Fatalf("request %d: %d, want 202", i+1, code)
		}
	}

	if code := forgot(r, "nobody@example.com", "192.0.2.1"); code != http.StatusTooManyRequests {
		t.Errorf("one more from the same address: %d, want 429", code)
	}
	if code := forgot(r, "nobody@example.com", "192.0.2.2"); code != http.StatusAccepted {
		t.Errorf("from another address: %d, want 202", code)
	}
}
