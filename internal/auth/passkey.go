package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/jemang/headboard/internal/store"
)

// Passkeys are a full sign-in method beside the password and the identity
// provider: a discoverable credential with user verification (a fingerprint,
// a face or the device PIN) is already two factors and cannot be phished.
// Dangerous actions still ask for the sudo PIN, as after any other sign-in.
//
// The ceremony state (the challenge and its expiry) lives in the server-side
// session under its own key, is single use, and expires after
// passkeyCeremony. Nothing about it is stored in the browser.
const (
	sessionKeyPasskeyLogin    = "webauthn_login"
	sessionKeyPasskeyRegister = "webauthn_reg"

	passkeyCeremony = 5 * time.Minute

	// A failed sign-in finish counts strictly against the address. A begin
	// counts only against a loose cap: the sign-in page starts one on every
	// load for autofill, and several people can share one address, so the
	// begin cap is sized for scripts, not for reloads.
	//
	// Adding a passkey counts against the account the same way: a failed
	// finish strictly, a begin loosely, because closing the browser's prompt
	// and pressing "Add a passkey" again is normal.
	passkeyLoginsPerMinute        = 10
	passkeyLoginStarts            = 300
	passkeyRegistrationsPerMinute = 5
	passkeyRegistrationStarts     = 30
)

// PasskeyConfig is the relying party, derived from HEADBOARD_PUBLIC_URL.
type PasskeyConfig struct {
	// RPID is the host of the public URL.
	RPID string
	// Origin is scheme://host[:port] of the public URL.
	Origin string
}

var (
	// ErrPasskeysOff is returned by every passkey call when they are off.
	ErrPasskeysOff = errors.New("passkeys are off")
	// ErrNoCeremony is a finish without a live begin: expired, already used,
	// or begun in another session.
	ErrNoCeremony = errors.New("the passkey request expired; try again")
	// ErrPasskeyRejected is a response that did not verify.
	ErrPasskeyRejected = errors.New("the passkey could not be verified")
	// ErrPasskeyClone is an assertion whose signature counter went backwards,
	// the mark of a copied authenticator.
	ErrPasskeyClone = errors.New("possible cloned key")
	// ErrPasskeyUnknown is an assertion from a credential Headboard does not
	// know, or one whose account was deleted.
	ErrPasskeyUnknown = errors.New("unknown credential")
)

type passkeys struct {
	wa            *webauthn.WebAuthn
	logins        *limiter
	loginStarts   *limiter
	registrations *limiter
	starts        *limiter
}

// EnablePasskeys turns on passkey sign-in. An error leaves passkeys off; the
// caller logs it and carries on, because a bad passkey setting must never stop
// password or identity-provider sign-in.
func (a *Auth) EnablePasskeys(cfg PasskeyConfig) error {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          cfg.RPID,
		RPDisplayName: "Headboard",
		RPOrigins:     []string{cfg.Origin},
		// Headboard has no use for the authenticator's make and model, and
		// asking for it shows people a privacy prompt.
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyCeremony, TimeoutUVD: passkeyCeremony},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyCeremony, TimeoutUVD: passkeyCeremony},
		},
	})
	if err != nil {
		return fmt.Errorf("passkey settings: %w", err)
	}

	a.passkeys = &passkeys{
		wa:            wa,
		logins:        newLimiter(passkeyLoginsPerMinute, time.Minute),
		loginStarts:   newWindowLimiter(passkeyLoginStarts, time.Minute),
		registrations: newLimiter(passkeyRegistrationsPerMinute, time.Minute),
		starts:        newLimiter(passkeyRegistrationStarts, time.Minute),
	}

	return nil
}

// PasskeysEnabled reports whether passkey sign-in is on: the public URL can
// carry passkeys and the passkeys setting has not turned them off.
func (a *Auth) PasskeysEnabled() bool { return a.passkeys != nil && !a.passkeysOff.Load() }

// PasskeysAvailable reports whether the public URL lets passkeys be turned on.
func (a *Auth) PasskeysAvailable() bool { return a.passkeys != nil }

// SetPasskeysOn applies the passkeys setting. It cannot turn on passkeys the
// public URL does not allow.
func (a *Auth) SetPasskeysOn(on bool) { a.passkeysOff.Store(!on) }

// passkeyUser adapts an account and its passkeys to the library.
type passkeyUser struct {
	user   store.User
	handle []byte
	keys   []store.Passkey
}

func (u passkeyUser) WebAuthnID() []byte { return u.handle }
func (u passkeyUser) WebAuthnName() string {
	return u.user.Email
}

func (u passkeyUser) WebAuthnDisplayName() string {
	if u.user.DisplayName != "" {
		return u.user.DisplayName
	}

	return u.user.Email
}

func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(u.keys))
	for _, k := range u.keys {
		transports := make([]protocol.AuthenticatorTransport, 0, len(k.Transports))
		for _, t := range k.Transports {
			transports = append(transports, protocol.AuthenticatorTransport(t))
		}
		out = append(out, webauthn.Credential{
			ID:        k.CredentialID,
			PublicKey: k.PublicKey,
			Transport: transports,
			Flags: webauthn.CredentialFlags{
				UserPresent: true, UserVerified: true,
				BackupEligible: k.BackupEligible, BackupState: k.BackupState,
			},
			Authenticator: webauthn.Authenticator{AAGUID: k.AAGUID, SignCount: k.SignCount},
		})
	}

	return out
}

func (a *Auth) loadPasskeyUser(ctx context.Context, u store.User, create bool) (passkeyUser, error) {
	var (
		handle []byte
		err    error
	)
	if create {
		handle, err = a.store.EnsureWebAuthnHandle(ctx, u.ID)
	} else {
		handle, err = a.store.WebAuthnHandle(ctx, u.ID)
	}
	if err != nil {
		return passkeyUser{}, err
	}

	keys, err := a.store.ListPasskeys(ctx, u.ID)
	if err != nil {
		return passkeyUser{}, err
	}

	return passkeyUser{user: u, handle: handle, keys: keys}, nil
}

// putCeremony keeps the ceremony state in the session as JSON.
func (a *Auth) putCeremony(ctx context.Context, key string, s *webauthn.SessionData) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	a.sessions.Put(ctx, key, raw)

	return nil
}

// popCeremony takes the ceremony state out of the session: one finish per
// begin, whatever its outcome.
func (a *Auth) popCeremony(ctx context.Context, key string) (webauthn.SessionData, error) {
	raw, ok := a.sessions.Pop(ctx, key).([]byte)
	if !ok || len(raw) == 0 {
		return webauthn.SessionData{}, ErrNoCeremony
	}

	var s webauthn.SessionData
	if err := json.Unmarshal(raw, &s); err != nil {
		return webauthn.SessionData{}, ErrNoCeremony
	}
	if !s.Expires.IsZero() && time.Now().After(s.Expires) {
		return webauthn.SessionData{}, ErrNoCeremony
	}

	return s, nil
}

// BeginPasskeyRegistration returns the options the browser passes to
// navigator.credentials.create. The caller has already checked step-up.
func (a *Auth) BeginPasskeyRegistration(ctx context.Context, u store.User) (json.RawMessage, error) {
	if !a.PasskeysEnabled() {
		return nil, ErrPasskeysOff
	}

	// Pressing "Add a passkey" again after closing the prompt is normal, so
	// a begin counts only against the loose starts cap. Failed finishes
	// (below) count against the strict one, which also stops begins.
	bucket := fmt.Sprintf("user:%d", u.ID)
	if wait, blocked := a.passkeys.registrations.blocked(bucket); blocked {
		return nil, tooManyPasskeyAdds(wait)
	}
	if wait, blocked := a.passkeys.starts.blocked(bucket); blocked {
		return nil, tooManyPasskeyAdds(wait)
	}
	a.passkeys.starts.fail(bucket)

	pu, err := a.loadPasskeyUser(ctx, u, true)
	if err != nil {
		return nil, err
	}

	options, session, err := a.passkeys.wa.BeginRegistration(pu,
		webauthn.WithExclusions(webauthn.Credentials(pu.WebAuthnCredentials()).CredentialDescriptors()),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
	)
	if err != nil {
		return nil, fmt.Errorf("starting passkey registration: %w", err)
	}

	if err := a.putCeremony(ctx, sessionKeyPasskeyRegister, session); err != nil {
		return nil, err
	}

	return json.Marshal(options)
}

// FinishPasskeyRegistration verifies the browser's answer and stores the
// passkey under name, or a name made from the user agent when name is empty.
func (a *Auth) FinishPasskeyRegistration(ctx context.Context, u store.User, name, userAgent string, response []byte) (store.Passkey, error) {
	if !a.PasskeysEnabled() {
		return store.Passkey{}, ErrPasskeysOff
	}

	bucket := fmt.Sprintf("user:%d", u.ID)
	if wait, blocked := a.passkeys.registrations.blocked(bucket); blocked {
		return store.Passkey{}, tooManyPasskeyAdds(wait)
	}

	session, err := a.popCeremony(ctx, sessionKeyPasskeyRegister)
	if err != nil {
		a.passkeys.registrations.fail(bucket)

		return store.Passkey{}, err
	}

	pu, err := a.loadPasskeyUser(ctx, u, false)
	if err != nil {
		return store.Passkey{}, err
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		a.passkeys.registrations.fail(bucket)

		return store.Passkey{}, fmt.Errorf("%w: %v", ErrPasskeyRejected, err)
	}

	cred, err := a.passkeys.wa.CreateCredential(pu, session, parsed)
	if err != nil {
		a.passkeys.registrations.fail(bucket)

		return store.Passkey{}, fmt.Errorf("%w: %v", ErrPasskeyRejected, err)
	}

	if strings.TrimSpace(name) == "" {
		name = DefaultPasskeyName(userAgent)
	}

	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}

	pk, err := a.store.AddPasskey(ctx, store.Passkey{
		UserID: u.ID, CredentialID: cred.ID, PublicKey: cred.PublicKey, AAGUID: cred.Authenticator.AAGUID,
		SignCount: cred.Authenticator.SignCount, Transports: transports,
		BackupEligible: cred.Flags.BackupEligible, BackupState: cred.Flags.BackupState, Name: name,
	})
	if err != nil {
		return store.Passkey{}, err
	}

	a.passkeys.registrations.succeed(bucket)
	a.passkeys.starts.succeed(bucket)

	return pk, nil
}

// passkeyAddsLimited is the refusal once someone has tried to add a passkey
// too often. It reads as a plain sentence because the Security tab shows it
// as is, and it still matches ErrTooManyAttempts for the API's 429.
type passkeyAddsLimited struct{ wait time.Duration }

func tooManyPasskeyAdds(wait time.Duration) error { return passkeyAddsLimited{wait} }

func (e passkeyAddsLimited) Error() string {
	secs := int((e.wait + time.Second - 1) / time.Second)
	if secs <= 1 {
		return "You tried to add a passkey several times. Wait 1 second and try again."
	}

	return fmt.Sprintf("You tried to add a passkey several times. Wait %d seconds and try again.", secs)
}

func (e passkeyAddsLimited) Unwrap() error { return ErrTooManyAttempts }

// beginPasskeyLogin starts a username-less sign-in: no allowCredentials, so
// the browser offers every passkey it holds for this site. The same options
// serve the button and the autofill (conditional) request.
func (a *Auth) beginPasskeyLogin(ctx context.Context, key string) (json.RawMessage, error) {
	if !a.PasskeysEnabled() {
		return nil, ErrPasskeysOff
	}

	// A begin is not a failure: the sign-in page starts one on each load.
	// Failed finishes (below) count against the strict limit, which also
	// stops begins; the loose cap stops a script that loops on begin.
	if wait, blocked := a.passkeys.logins.blocked(key); blocked {
		return nil, fmt.Errorf("%w: try again in %s", ErrTooManyAttempts, wait.Round(time.Second))
	}
	if wait, blocked := a.passkeys.loginStarts.blocked(key); blocked {
		return nil, fmt.Errorf("%w: try again in %s", ErrTooManyAttempts, wait.Round(time.Second))
	}
	a.passkeys.loginStarts.fail(key)

	options, session, err := a.passkeys.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, fmt.Errorf("starting passkey sign-in: %w", err)
	}

	if err := a.putCeremony(ctx, sessionKeyPasskeyLogin, session); err != nil {
		return nil, err
	}

	return json.Marshal(options)
}

// finishPasskeyLogin verifies a sign-in assertion and signs the account in.
// The returned account is set whenever the passkey named one, even on
// failure, so a failed attempt can be audited against it.
func (a *Auth) finishPasskeyLogin(ctx context.Context, key, ip string, response []byte) (store.User, store.Passkey, error) {
	if !a.PasskeysEnabled() {
		return store.User{}, store.Passkey{}, ErrPasskeysOff
	}

	if wait, blocked := a.passkeys.logins.blocked(key); blocked {
		return store.User{}, store.Passkey{}, fmt.Errorf("%w: try again in %s", ErrTooManyAttempts, wait.Round(time.Second))
	}

	u, pk, err := a.verifyPasskeyLogin(ctx, ip, response)
	if err != nil {
		a.passkeys.logins.fail(key)

		return u, pk, err
	}

	a.passkeys.logins.succeed(key)

	if err := a.login(ctx, u); err != nil {
		return u, pk, err
	}
	if err := a.store.TouchLogin(ctx, u.ID); err != nil {
		// The sign-in worked; failing to stamp it is not worth refusing.
		_ = err
	}

	return u, pk, nil
}

func (a *Auth) verifyPasskeyLogin(ctx context.Context, ip string, response []byte) (store.User, store.Passkey, error) {
	session, err := a.popCeremony(ctx, sessionKeyPasskeyLogin)
	if err != nil {
		return store.User{}, store.Passkey{}, err
	}

	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return store.User{}, store.Passkey{}, fmt.Errorf("%w: %v", ErrPasskeyRejected, err)
	}

	var found passkeyUser

	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := a.store.UserByWebAuthnHandle(ctx, userHandle)
		if err != nil {
			return nil, ErrPasskeyUnknown
		}
		pu, err := a.loadPasskeyUser(ctx, u, false)
		if err != nil {
			return nil, err
		}
		found = pu

		return pu, nil
	}

	_, cred, err := a.passkeys.wa.ValidatePasskeyLogin(handler, session, parsed)
	if err != nil {
		if found.handle == nil || !ownsCredential(found, parsed.RawID) {
			return found.user, store.Passkey{}, fmt.Errorf("%w: %v", ErrPasskeyUnknown, err)
		}

		return found.user, store.Passkey{}, fmt.Errorf("%w: %v", ErrPasskeyRejected, err)
	}

	var pk store.Passkey
	for _, k := range found.keys {
		if bytes.Equal(k.CredentialID, cred.ID) {
			pk = k
		}
	}

	// The counter must go up, except for synced passkeys, which always
	// report zero. Going backwards means two authenticators hold the key.
	if cred.Authenticator.CloneWarning {
		return found.user, pk, ErrPasskeyClone
	}

	if err := a.store.TouchPasskey(ctx, pk.ID, cred.Authenticator.SignCount, cred.Flags.BackupState, ip, time.Now()); err != nil {
		return found.user, pk, err
	}

	return found.user, pk, nil
}

func ownsCredential(u passkeyUser, id []byte) bool {
	for _, k := range u.keys {
		if bytes.Equal(k.CredentialID, id) {
			return true
		}
	}

	return false
}

// KeepSignedIn moves this session to the account's current credential
// version. Removing a passkey bumps the version to end every other session;
// the one that asked for it stays signed in.
func (a *Auth) KeepSignedIn(ctx context.Context, userID int64) error {
	if id, _ := a.sessions.Get(ctx, sessionKeyUserID).(int64); id != userID {
		return errors.New("this session is not signed in as that account")
	}

	u, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	a.sessions.Put(ctx, sessionKeyCredVersion, u.CredVersion)

	return nil
}

// DefaultPasskeyName labels a new passkey after the browser and system it was
// made on, for example "Passkey on Chrome, macOS". People can rename it.
func DefaultPasskeyName(userAgent string) string {
	ua := strings.ToLower(userAgent)

	var browser string
	switch {
	case strings.Contains(ua, "edg/"):
		browser = "Edge"
	case strings.Contains(ua, "firefox/"), strings.Contains(ua, "fxios/"):
		browser = "Firefox"
	case strings.Contains(ua, "chrome/"), strings.Contains(ua, "crios/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	}

	var system string
	switch {
	case strings.Contains(ua, "iphone"), strings.Contains(ua, "ipad"):
		system = "iOS"
	case strings.Contains(ua, "android"):
		system = "Android"
	case strings.Contains(ua, "mac os x"), strings.Contains(ua, "macintosh"):
		system = "macOS"
	case strings.Contains(ua, "windows"):
		system = "Windows"
	case strings.Contains(ua, "cros"):
		system = "ChromeOS"
	case strings.Contains(ua, "linux"):
		system = "Linux"
	}

	switch {
	case browser != "" && system != "":
		return "Passkey on " + browser + ", " + system
	case browser != "":
		return "Passkey on " + browser
	case system != "":
		return "Passkey on " + system
	}

	return "Passkey"
}
