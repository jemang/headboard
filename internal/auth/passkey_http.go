package auth

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
)

// passkeyFailed is the one message a failed passkey sign-in shows. The reason
// goes to the audit log; the browser learns nothing about which check failed.
const passkeyFailed = "Passkey sign-in failed. Try again or use your password."

// passkeyRoutes mounts the passkey sign-in endpoints. They are plain handlers
// under /auth/ like the password sign-in, so the service worker never caches
// them and the session cookie path covers them. Both answer 404 while
// passkeys are off.
func (a *Auth) passkeyRoutes(mux *http.ServeMux, log *slog.Logger) {
	mux.HandleFunc("POST /auth/passkey/login/begin", func(w http.ResponseWriter, r *http.Request) {
		if !a.PasskeysEnabled() {
			http.NotFound(w, r)

			return
		}

		options, err := a.beginPasskeyLogin(r.Context(), passkeyLimitKey(r))
		if err != nil {
			if errors.Is(err, ErrTooManyAttempts) {
				writeError(w, http.StatusTooManyRequests, sentence(err.Error()))

				return
			}
			log.Error("starting passkey sign-in", "err", err)
			writeError(w, http.StatusInternalServerError, passkeyFailed)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(options)
	})

	mux.HandleFunc("POST /auth/passkey/login/finish", func(w http.ResponseWriter, r *http.Request) {
		if !a.PasskeysEnabled() {
			http.NotFound(w, r)

			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			writeError(w, http.StatusBadRequest, "Could not read the request.")

			return
		}

		user, pk, err := a.finishPasskeyLogin(r.Context(), passkeyLimitKey(r), clientKey(r), body)
		if err != nil {
			status, reason := http.StatusUnauthorized, "verification failed"
			switch {
			case errors.Is(err, ErrTooManyAttempts):
				status, reason = http.StatusTooManyRequests, "too many attempts"
			case errors.Is(err, ErrNoCeremony):
				reason = "expired or reused challenge"
			case errors.Is(err, ErrPasskeyUnknown):
				reason = "unknown credential"
			case errors.Is(err, ErrPasskeyClone):
				reason = "possible cloned key"
			}

			log.Info("passkey login failed", "user", user.Email, "reason", reason, "err", err)
			var id *int64
			detail := map[string]string{"method": "passkey", "reason": reason}
			if pk.ID != 0 {
				detail["passkey_id"] = strconv.FormatInt(pk.ID, 10)
			}
			if reason == "possible cloned key" && user.ID != 0 {
				// Who it was matters for the alert: the key of a known account.
				id = &user.ID
			}
			a.record(r, id, user.Email, "auth.login_failed", detail, log)

			message := passkeyFailed
			if status == http.StatusTooManyRequests {
				message = sentence(err.Error())
			}
			writeError(w, status, message)

			return
		}

		log.Info("login", "user", user.Email, "role", user.Role, "method", "passkey")
		a.record(r, &user.ID, user.Email, "auth.login", map[string]string{
			"method": "passkey", "passkey_id": strconv.FormatInt(pk.ID, 10), "passkey": pk.Name,
		}, log)
		w.WriteHeader(http.StatusNoContent)
	})
}

func passkeyLimitKey(r *http.Request) string { return clientKey(r) + "|passkey" }
