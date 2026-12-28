package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jemang/headboard/internal/store"
)

// SetupLinkTTL is how long a setup link works.
const SetupLinkTTL = 72 * time.Hour

// MinPasswordLength is the shortest password an account may choose.
const MinPasswordLength = 12

// setupGone is the one answer for a link that cannot be used. Unknown, used
// and expired are not told apart, so the answer says nothing about which
// tokens ever existed.
const setupGone = "This link has expired or was already used. Ask for a new one."

// NewSetupToken makes the secret part of a setup link and the hash that is
// stored for it. The token itself is never written down on the server.
func NewSetupToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generating setup token: %w", err)
	}

	token = base64.RawURLEncoding.EncodeToString(b)

	return token, SetupTokenHash(token), nil
}

// SetupTokenHash is what the store keeps in place of a setup token.
func SetupTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// setupRoutes mounts the two endpoints behind a setup link. The token arrives
// in the request body, never in the address: the link carries it after "#",
// which a browser does not send, so no proxy or access log ever holds it.
func (a *Auth) setupRoutes(mux *http.ServeMux, log *slog.Logger) {
	mux.HandleFunc("POST /auth/setup/lookup", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Token string `json:"token"`
		}

		u, ok := a.setupAccount(w, r, &body, func() string { return body.Token })
		if !ok {
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"email": u.Email, "displayName": u.DisplayName})
	})

	mux.HandleFunc("POST /auth/setup/complete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Token    string `json:"token"`
			Password string `json:"password"`
		}

		if _, ok := a.setupAccount(w, r, &body, func() string { return body.Token }); !ok {
			return
		}

		if len(body.Password) < MinPasswordLength {
			writeError(w, http.StatusUnprocessableEntity,
				fmt.Sprintf("Choose a password of at least %d characters.", MinPasswordLength))

			return
		}

		hash, err := HashPassword(body.Password)
		if err != nil {
			log.Error("hashing a setup password", "err", err)
			writeError(w, http.StatusInternalServerError, "Could not set the password.")

			return
		}

		// The link is spent and the password set in one transaction; of two
		// submissions at once, the second finds no link.
		u, err := a.store.CompleteSetup(r.Context(), SetupTokenHash(body.Token), hash, time.Now())
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, setupGone)

			return
		}
		if err != nil {
			log.Error("completing account setup", "err", err)
			writeError(w, http.StatusInternalServerError, "Could not set the password.")

			return
		}

		a.logins.succeed(setupLimitKey(r))

		if err := a.login(r.Context(), u); err != nil {
			log.Error("signing in after account setup", "err", err)
			writeError(w, http.StatusInternalServerError, "The password is set. Sign in with it.")

			return
		}

		_ = a.store.TouchLogin(r.Context(), u.ID)

		log.Info("account setup complete", "user", u.Email)
		if err := a.store.Audit(r.Context(), store.AuditEntry{
			ActorUserID: &u.ID, ActorLabel: u.Email, Action: "account.setup_complete",
			TargetType: "account", TargetID: fmt.Sprint(u.ID), TargetLabel: u.Email,
			IP: clientKey(r), UserAgent: ClientAgent(r),
		}); err != nil {
			log.Error("audit write failed", "action", "account.setup_complete", "err", err)
		}

		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
}

// setupAccount reads the request and finds the account its token is for. It
// answers the request itself when there is none: too many wrong tokens from
// this address, an unreadable body, or a link that cannot be used.
func (a *Auth) setupAccount(w http.ResponseWriter, r *http.Request, body any, token func() string) (store.User, bool) {
	key := setupLimitKey(r)

	if wait, blocked := a.logins.blocked(key); blocked {
		writeError(w, http.StatusTooManyRequests,
			sentence(fmt.Sprintf("%s: try again in %s", ErrTooManyAttempts, wait.Round(time.Second))))

		return store.User{}, false
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(body); err != nil {
		writeError(w, http.StatusBadRequest, "Could not read the request.")

		return store.User{}, false
	}

	u, err := a.store.SetupTokenUser(r.Context(), SetupTokenHash(token()), time.Now())
	if err != nil {
		a.logins.fail(key)
		writeError(w, http.StatusNotFound, setupGone)

		return store.User{}, false
	}

	return u, true
}

func setupLimitKey(r *http.Request) string { return clientKey(r) + "|setup" }
