package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/netip"
	"strings"
	"time"

	"github.com/jemang/headboard/internal/store"
)

const (
	// ResetLinkTTL is how long a password reset link works. Short, because
	// anyone who can read the person's mail in that time can use it.
	ResetLinkTTL = 30 * time.Minute
	// resetWait is how long an account waits for its next reset link, so that
	// asking again and again mails nobody again and again.
	resetWait = 5 * time.Minute
	// resetRequestsPerWindow bounds what one address may ask for.
	resetRequestsPerWindow = 5
	resetWindow            = 15 * time.Minute
	// resetMailsPerAccountPerDay bounds the mail one account can be sent by
	// someone who waits out the pause, from however many addresses.
	resetMailsPerAccountPerDay = 5
	// resetMailsPerHour bounds reset mail as a whole. The mail server is the
	// one that carries the alerts too, and it must not be worn out or get a
	// bad name because of this form.
	resetMailsPerHour = 30
)

// resetAnswer is the one answer to every request. It says nothing about
// whether the address has an account.
const resetAnswer = "If that address has an account with a password, a link is on its way. It works for 30 minutes."

// ResetMailer sends the reset link.
type ResetMailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

// EnablePasswordReset turns on "forgot password": a person asks for a link on
// the sign-in page and it is mailed to the address they sign in with. Without
// a mail sender there is no safe way to hand a link to someone who is not
// signed in, so it stays off and an administrator issues a setup link instead.
func (a *Auth) EnablePasswordReset(m ResetMailer, publicURL string) {
	a.resetMailer = m
	a.resetURL = strings.TrimRight(publicURL, "/")
}

// PasswordResetEnabled reports whether a person can ask for a reset link.
func (a *Auth) PasswordResetEnabled() bool { return a.resetMailer != nil }

func (a *Auth) resetRoutes(mux *http.ServeMux, log *slog.Logger) {
	mux.HandleFunc("POST /auth/password/forgot", func(w http.ResponseWriter, r *http.Request) {
		if !a.PasswordResetEnabled() {
			http.NotFound(w, r)

			return
		}

		// Every request counts, whatever it asks for: the answer never says
		// whether an address exists, so the count cannot either.
		key := clientNetwork(r) + "|forgot"
		if wait, blocked := a.resets.blocked(key); blocked {
			writeError(w, http.StatusTooManyRequests,
				sentence(fmt.Sprintf("%s: try again in %s", ErrTooManyAttempts, wait.Round(time.Second))))

			return
		}
		a.resets.fail(key)

		var body struct {
			Email string `json:"email"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "Could not read the request.")

			return
		}

		// The lookup, the link and the mail all happen after the answer is
		// decided, so how long the request takes says nothing either.
		ctx, ip, agent := context.WithoutCancel(r.Context()), clientKey(r), ClientAgent(r)
		a.resetRun(func() { a.sendReset(ctx, body.Email, ip, agent, log) })

		w.Header().Set("Cache-Control", "no-store")
		writeError(w, http.StatusAccepted, resetAnswer)
	})
}

// sendReset mails a reset link to a password account that may sign in and has
// a password to reset. Anyone else gets nothing:
//
//   - an account from an identity provider has no password here;
//   - a member who has not chosen a password yet keeps the setup link an
//     administrator gave them, which a stranger must not be able to replace;
//   - an account that is pending or was rejected does not get in by mail.
func (a *Auth) sendReset(ctx context.Context, email, ip, agent string, log *slog.Logger) {
	u, err := a.store.UserByLocalEmail(ctx, email)
	if err != nil || !u.Active() || u.PasswordHash == "" {
		return
	}

	if _, err := mail.ParseAddress(u.Email); err != nil {
		return
	}

	account := fmt.Sprintf("account|%d", u.ID)
	if _, capped := a.resetAccounts.blocked(account); capped {
		return
	}
	if _, capped := a.resetAll.blocked("all"); capped {
		log.Warn("password reset mail held back: the hourly limit for the whole server is reached", "limit", resetMailsPerHour)

		return
	}

	token, hash, err := NewSetupToken()
	if err != nil {
		log.Error("making a password reset link", "err", err)

		return
	}

	now := a.resetNow()

	issued, err := a.store.IssueResetToken(ctx, u.ID, hash, now.Add(ResetLinkTTL), resetWait, now)
	if err != nil {
		log.Error("storing a password reset link", "err", err)

		return
	}
	if !issued {
		return
	}

	// Counted once a link exists, whether or not the mail then goes out: a
	// relay that refuses must not be asked again without end.
	a.resetAccounts.fail(account)
	a.resetAll.fail("all")

	// The token goes after "#", like a setup link: a browser keeps that part
	// to itself, so it reaches no proxy or access log.
	body := "Someone asked to reset the password of the Headboard account " + u.Email + ".\n\n" +
		"Open this link to choose a new password. It works once, for 30 minutes:\n\n" +
		a.resetURL + "/setup#" + token + "\n\n" +
		"If you did not ask for this, ignore this e-mail. Your password stays as it is.\n"

	if err := a.resetMailer.Send(ctx, []string{u.Email}, "Reset your Headboard password", body); err != nil {
		log.Error("sending a password reset mail", "user", u.Email, "err", err)

		return
	}

	log.Info("password reset link mailed", "user", u.Email)

	if err := a.store.Audit(ctx, store.AuditEntry{
		ActorUserID: &u.ID, ActorLabel: u.Email, Action: "auth.password_reset_requested",
		TargetType: "account", TargetID: fmt.Sprint(u.ID), TargetLabel: u.Email,
		IP: ip, UserAgent: agent,
	}); err != nil {
		log.Error("audit write failed", "action", "auth.password_reset_requested", "err", err)
	}
}

// clientNetwork is the address a limit counts for a request. For IPv4 it is
// the address. For IPv6 it is the /64 network: one subscriber holds all of
// it, so counting single addresses there would count nothing.
func clientNetwork(r *http.Request) string {
	host := clientKey(r)

	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return host
	}

	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}

	network, err := addr.Prefix(64)
	if err != nil {
		return host
	}

	return network.String()
}
