package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

// PasskeyService runs the WebAuthn registration ceremony on the caller's
// session. *auth.Auth implements it; the ceremony state never leaves the
// server-side session.
type PasskeyService interface {
	PasskeysEnabled() bool
	BeginPasskeyRegistration(ctx context.Context, u store.User) (json.RawMessage, error)
	FinishPasskeyRegistration(ctx context.Context, u store.User, name, userAgent string, response []byte) (store.Passkey, error)
	// KeepSignedIn keeps this session after a change that signs the
	// account out everywhere else.
	KeepSignedIn(ctx context.Context, userID int64) error
}

func passkeysOn(deps Deps) bool { return deps.Passkeys != nil && deps.Passkeys.PasskeysEnabled() }

// PasskeyView is what the browser sees of a passkey: never the key or the
// credential id.
type PasskeyView struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	// Synced is a passkey kept by a password manager or a platform keychain,
	// usable on the person's other devices.
	Synced bool `json:"synced"`
}

func viewPasskey(p store.Passkey) PasskeyView {
	return PasskeyView{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt, Synced: p.BackupState}
}

// secretCheck is sudo.go's password check: counted on the account and the
// address, so a borrowed session cannot guess the password through here.
type secretCheck func(ctx context.Context, p auth.Principal, kind string, ok func(store.User) bool) (auth.Principal, error)

// requireStepUp is the proof asked before adding or removing a passkey.
//
// Roles with a sudo PIN use it, like every dangerous action. Members have no
// PIN, and their sudo check always passes, so they prove themselves the way
// they set up their account: a local account with its password, an
// identity-provider account by signing in there again.
func requireStepUp(ctx context.Context, p auth.Principal, password string, check secretCheck) error {
	switch {
	case auth.NeedsPin(p.User.Role):
		return checkSudo(p)
	case p.User.Local():
		if password == "" {
			return coded(http.StatusForbidden, "password_required", "confirm with your password to do this")
		}
		_, err := check(ctx, p, "password", func(u store.User) bool {
			return auth.VerifyPassword(u.PasswordHash, password)
		})

		return err
	case !reauthFresh(p):
		return coded(http.StatusForbidden, "reauth_required", "sign in again at your identity provider first")
	}

	return nil
}

type stepUpBody struct {
	// Password is the step-up for a member with a local account. Roles with
	// a sudo PIN and identity-provider accounts leave it empty.
	Password string `json:"password,omitempty"`
}

type passkeyListOutput struct {
	Body struct {
		Passkeys []PasskeyView `json:"passkeys"`
	}
}

type passkeyOutput struct {
	Body PasskeyView
}

type registerBeginOutput struct {
	// Body is the PublicKeyCredentialCreationOptions, under "publicKey".
	Body json.RawMessage
}

type registerFinishInput struct {
	UserAgent string `header:"User-Agent"`
	Body      struct {
		// Name is the label; empty names it after the browser and system.
		Name string `json:"name,omitempty" maxLength:"64"`
		// Credential is the PublicKeyCredential the browser returned, as JSON.
		Credential json.RawMessage `json:"credential"`
	}
}

type passkeyRenameInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"64"`
	}
}

type passkeyDeleteInput struct {
	ID   int64       `path:"id"`
	Body *stepUpBody `required:"false"`
}

type removeAllOutput struct {
	Body struct {
		Removed int `json:"removed"`
	}
}

func registerPasskeys(api huma.API, deps Deps, check secretCheck) {
	off := func() error { return huma.Error404NotFound("passkeys are off on this Headboard") }

	huma.Register(api, huma.Operation{
		OperationID: "listPasskeys",
		Method:      http.MethodGet,
		Path:        "/api/me/passkeys",
		Summary:     "Your passkeys",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, _ *struct{}) (*passkeyListOutput, error) {
		if !passkeysOn(deps) {
			return nil, off()
		}
		p, err := require(ctx, auth.CapViewSelf)
		if err != nil {
			return nil, err
		}

		keys, err := deps.Store.ListPasskeys(ctx, p.User.ID)
		if err != nil {
			return nil, statusFor(err, "could not list your passkeys")
		}

		out := &passkeyListOutput{}
		out.Body.Passkeys = make([]PasskeyView, 0, len(keys))
		for _, k := range keys {
			out.Body.Passkeys = append(out.Body.Passkeys, viewPasskey(k))
		}

		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "beginPasskeyRegistration",
		Method:      http.MethodPost,
		Path:        "/api/me/passkeys/register/begin",
		Summary:     "Start adding a passkey",
		Description: "Needs sudo for roles with a PIN, the password for a local member, or a fresh " +
			"identity-provider sign-in for other members. The finish step only accepts a ceremony begun here.",
		Tags: []string{"auth"},
	}, func(ctx context.Context, in *struct{ Body stepUpBody }) (*registerBeginOutput, error) {
		if !passkeysOn(deps) {
			return nil, off()
		}
		p, err := require(ctx, auth.CapViewSelf)
		if err != nil {
			return nil, err
		}
		if err := requireStepUp(ctx, p, in.Body.Password, check); err != nil {
			return nil, err
		}

		options, err := deps.Passkeys.BeginPasskeyRegistration(ctx, p.User)
		if err != nil {
			return nil, passkeyError(err, "could not start adding a passkey")
		}

		return &registerBeginOutput{Body: options}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "finishPasskeyRegistration",
		Method:      http.MethodPost,
		Path:        "/api/me/passkeys/register/finish",
		Summary:     "Finish adding a passkey",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *registerFinishInput) (*passkeyOutput, error) {
		if !passkeysOn(deps) {
			return nil, off()
		}
		p, err := require(ctx, auth.CapViewSelf)
		if err != nil {
			return nil, err
		}

		pk, err := deps.Passkeys.FinishPasskeyRegistration(ctx, p.User, in.Body.Name, in.UserAgent, in.Body.Credential)
		if err != nil {
			return nil, passkeyError(err, "could not add the passkey")
		}

		audit(ctx, deps, p, "passkey.add", "account", p.User.ID, p.User.Email, nil, map[string]any{"passkey_id": pk.ID, "name": pk.Name})

		return &passkeyOutput{Body: viewPasskey(pk)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "renamePasskey",
		Method:      http.MethodPatch,
		Path:        "/api/me/passkeys/{id}",
		Summary:     "Rename one of your passkeys",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *passkeyRenameInput) (*passkeyOutput, error) {
		if !passkeysOn(deps) {
			return nil, off()
		}
		p, err := require(ctx, auth.CapViewSelf)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(in.Body.Name)
		if name == "" {
			return nil, huma.Error422UnprocessableEntity("a passkey needs a name")
		}

		before, err := passkeyOf(ctx, deps, p.User.ID, in.ID)
		if err != nil {
			return nil, err
		}
		pk, err := deps.Store.RenamePasskey(ctx, p.User.ID, in.ID, name)
		if err != nil {
			return nil, statusFor(err, "no such passkey")
		}

		audit(ctx, deps, p, "passkey.rename", "account", p.User.ID, p.User.Email,
			map[string]any{"passkey_id": pk.ID, "name": before.Name}, map[string]any{"passkey_id": pk.ID, "name": pk.Name})

		return &passkeyOutput{Body: viewPasskey(pk)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deletePasskey",
		Method:      http.MethodDelete,
		Path:        "/api/me/passkeys/{id}",
		Summary:     "Remove one of your passkeys",
		Description: "Signs your account out of every other session; this one stays signed in.",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *passkeyDeleteInput) (*struct{}, error) {
		if !passkeysOn(deps) {
			return nil, off()
		}
		p, err := require(ctx, auth.CapViewSelf)
		if err != nil {
			return nil, err
		}
		password := ""
		if in.Body != nil {
			password = in.Body.Password
		}
		if err := requireStepUp(ctx, p, password, check); err != nil {
			return nil, err
		}

		pk, err := deps.Store.DeletePasskey(ctx, p.User.ID, in.ID)
		if err != nil {
			return nil, statusFor(err, "no such passkey")
		}
		if err := deps.Passkeys.KeepSignedIn(ctx, p.User.ID); err != nil {
			deps.Log.Warn("passkey removed; this session could not stay signed in", "err", err)
		}

		audit(ctx, deps, p, "passkey.remove", "account", p.User.ID, p.User.Email, map[string]any{"passkey_id": pk.ID, "name": pk.Name}, nil)

		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "removeAccountPasskeys",
		Method:      http.MethodDelete,
		Path:        "/api/accounts/{id}/passkeys",
		Summary:     "Remove every passkey of an account",
		Description: "For a lost device, or a person their identity provider has disabled. Signs the " +
			"account out everywhere; its password or identity provider still works.",
		Tags: []string{"accounts"},
	}, func(ctx context.Context, in *struct {
		ID int64 `path:"id"`
	},
	) (*removeAllOutput, error) {
		p, err := requireSudo(ctx, auth.CapManageUsers)
		if err != nil {
			return nil, err
		}

		target, err := deps.Store.UserByID(ctx, in.ID)
		if err != nil {
			return nil, huma.Error404NotFound("no such account")
		}
		if target.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
			return nil, huma.Error403Forbidden("only an owner can change owners")
		}

		n, err := deps.Store.DeleteAllPasskeys(ctx, target.ID)
		if err != nil {
			return nil, statusFor(err, "no such account")
		}
		if target.ID == p.User.ID && deps.Passkeys != nil {
			if err := deps.Passkeys.KeepSignedIn(ctx, p.User.ID); err != nil {
				deps.Log.Warn("passkeys removed; this session could not stay signed in", "err", err)
			}
		}

		audit(ctx, deps, p, "passkey.remove_all", "account", target.ID, target.Email, nil, map[string]any{"removed": n})

		out := &removeAllOutput{}
		out.Body.Removed = n

		return out, nil
	})
}

// passkeyOf is one of the account's own passkeys, 404 for anyone else's.
func passkeyOf(ctx context.Context, deps Deps, userID, id int64) (store.Passkey, error) {
	keys, err := deps.Store.ListPasskeys(ctx, userID)
	if err != nil {
		return store.Passkey{}, statusFor(err, "could not read your passkeys")
	}
	for _, k := range keys {
		if k.ID == id {
			return k, nil
		}
	}

	return store.Passkey{}, huma.Error404NotFound("no such passkey")
}

func passkeyError(err error, msg string) error {
	switch {
	case errors.Is(err, auth.ErrTooManyAttempts):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, auth.ErrNoCeremony):
		return huma.Error400BadRequest("the passkey request expired; start again")
	case errors.Is(err, auth.ErrPasskeyRejected):
		return huma.Error400BadRequest("the passkey could not be verified; try again")
	case errors.Is(err, store.ErrPasskeyExists):
		return huma.Error409Conflict("that passkey is already on your account")
	case errors.Is(err, auth.ErrPasskeysOff):
		return huma.Error404NotFound("passkeys are off on this Headboard")
	}

	return huma.Error500InternalServerError(msg, err)
}
