package api

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

// Members are people an administrator adds by hand. They choose their own
// password through a one-time setup link, and with the built-in sign-in for
// Headscale they then register their own devices.

// OIDCProviderInfo describes the built-in sign-in for Headscale. It holds what
// Headscale must be configured with, and never the client secret.
type OIDCProviderInfo struct {
	Enabled bool
	// Problem says why it is off although a secret was given.
	Problem     string
	Issuer      string
	ClientID    string
	RedirectURI string
}

type addMemberInput struct {
	Body struct {
		Email       string `json:"email" maxLength:"254"`
		DisplayName string `json:"displayName,omitempty" maxLength:"120"`
		Username    string `json:"username" maxLength:"63"`
		// HeadscaleUserID links the account to a Headscale user that already
		// exists, so that person keeps their devices.
		HeadscaleUserID *int64 `json:"headscaleUserId,omitempty"`
	}
}

type setupLinkBody struct {
	Account store.User `json:"account"`
	// SetupURL is shown once. Only its hash is stored.
	SetupURL  string    `json:"setupUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
	// CanEmail is whether this server can mail the link to the account.
	CanEmail bool `json:"canEmail"`
}

// SetupMailer sends a setup link to the person it is for. Nil when no mail
// server is configured.
type SetupMailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

type mailSetupLinkInput struct {
	ID   int64 `path:"id"`
	Body struct {
		// Token is the part of the link after "#". The server keeps only its
		// hash, so the link can be mailed only by someone who was shown it.
		Token string `json:"token" maxLength:"128"`
	}
}

type setupLinkOutput struct {
	Body setupLinkBody
}

type usernameInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Username string `json:"username" maxLength:"63"`
	}
}

type profileInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Email       string `json:"email" maxLength:"254"`
		DisplayName string `json:"displayName,omitempty" maxLength:"120"`
	}
}

type accountIDInput struct {
	ID int64 `path:"id"`
}

type oidcProviderBody struct {
	Enabled     bool   `json:"enabled"`
	Problem     string `json:"problem,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
	RedirectURI string `json:"redirectUri,omitempty"`
	// Headscale is whether Headscale answers its sign-in callback: active,
	// callback-missing or unknown.
	Headscale string `json:"headscale"`
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "addMember",
			Method:      http.MethodPost,
			Path:        "/api/accounts",
			Summary:     "Add a person who signs in with a password",
			Description: "Creates the account without a password and returns a one-time setup link " +
				"for the person to choose one. The link is shown once.",
			Tags: []string{"accounts"},
		}, func(ctx context.Context, in *addMemberInput) (*setupLinkOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			email, err := plainAddress(in.Body.Email)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}

			users, err := headscaleUsers(ctx, deps)
			if err != nil {
				return nil, err
			}

			if id := in.Body.HeadscaleUserID; id != nil && !hasHeadscaleUser(users, *id) {
				return nil, huma.Error422UnprocessableEntity("there is no headscale user with that id")
			}

			if err := usernameProblem(auth.CheckUsername(in.Body.Username, users, in.Body.HeadscaleUserID, "")); err != nil {
				return nil, err
			}

			name := strings.TrimSpace(in.Body.DisplayName)
			if name == "" {
				name = email
			}

			created, err := deps.Store.CreateLocalMember(ctx, store.NewMember{
				Email: email, DisplayName: name, Username: in.Body.Username, HeadscaleUserID: in.Body.HeadscaleUserID,
			})
			switch {
			case errors.Is(err, store.ErrEmailTaken), errors.Is(err, store.ErrUsernameTaken), errors.Is(err, store.ErrLinkTaken):
				return nil, huma.Error409Conflict(err.Error())
			case err != nil:
				return nil, statusFor(err, "could not add the member")
			}

			audit(ctx, deps, p, "account.create", "account", created.ID, created.Email, nil, created)

			out, err := issueSetupLink(ctx, deps, created)
			if err != nil {
				return nil, err
			}

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "newSetupLink",
			Method:      http.MethodPost,
			Path:        "/api/accounts/{id}/setup-link",
			Summary:     "Issue a new setup link for a password account",
			Description: "For a person who has not set a password yet or has lost it. The earlier " +
				"link stops working. Using the link signs the account out everywhere else.",
			Tags: []string{"accounts"},
		}, func(ctx context.Context, in *struct {
			ID int64 `path:"id"`
		},
		) (*setupLinkOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			target, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}

			// A setup link is a way into the account, so it follows the rules
			// for the other ways in: owners are an owner's business.
			if target.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}
			if target.ID == p.User.ID {
				return nil, huma.Error409Conflict("change your own password from your account page")
			}
			if !target.Local() {
				return nil, huma.Error409Conflict("this account signs in through an identity provider, so it has no password here")
			}

			out, err := issueSetupLink(ctx, deps, target)
			if err != nil {
				return nil, err
			}

			audit(ctx, deps, p, "account.setup_link", "account", target.ID, target.Email, nil,
				map[string]any{"expiresAt": out.Body.ExpiresAt})

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "mailSetupLink",
			Method:      http.MethodPost,
			Path:        "/api/accounts/{id}/setup-link/email",
			Summary:     "Send an account's setup link to its own e-mail address",
			Description: "Mails the link that was just shown, to the address the account signs in with and nowhere " +
				"else. The link is not changed or spent by this.",
			Tags:          []string{"accounts"},
			DefaultStatus: http.StatusNoContent,
		}, func(ctx context.Context, in *mailSetupLinkInput) (*struct{}, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			target, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}
			// A setup link is a way into the account: owners are an owner's business.
			if target.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}
			if deps.SetupMailer == nil {
				return nil, huma.Error409Conflict("no mail server is configured; copy the link and send it yourself")
			}
			if _, err := mail.ParseAddress(target.Email); err != nil {
				return nil, huma.Error422UnprocessableEntity("this account's e-mail is not an address that can receive mail")
			}

			// Only the account's own live link is mailed: not one that was
			// replaced, used or has run out, and not another account's.
			owner, expires, err := deps.Store.SetupTokenFor(ctx, auth.SetupTokenHash(in.Body.Token), time.Now())
			if err != nil || owner != target.ID {
				return nil, huma.Error409Conflict("that link was replaced, used or has run out; make a new one")
			}

			body := "An administrator of Headboard made a link for you to choose the password of the account " + target.Email + ".\n\n" +
				"Open this link to choose your password. It works once, until " + expires.UTC().Format("2 January 2006 15:04 UTC") + ":\n\n" +
				deps.PublicURL + "/setup#" + in.Body.Token + "\n\n" +
				"If you did not expect this, ignore this e-mail.\n"

			if err := deps.SetupMailer.Send(ctx, []string{target.Email}, "Choose your Headboard password", body); err != nil {
				return nil, huma.NewError(http.StatusBadGateway, "the mail server did not accept the message; copy the link and send it yourself", err)
			}

			audit(ctx, deps, p, "account.setup_link_mailed", "account", target.ID, target.Email, nil,
				map[string]any{"to": target.Email, "expiresAt": expires})

			return nil, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "setAccountUsername",
			Method:      http.MethodPut,
			Path:        "/api/accounts/{id}/username",
			Summary:     "Set the name Headscale gives an account's user",
			Tags:        []string{"accounts"},
		}, func(ctx context.Context, in *usernameInput) (*accountOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			before, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}
			if before.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}

			users, err := headscaleUsers(ctx, deps)
			if err != nil {
				return nil, err
			}

			own := ""
			if deps.OIDCProvider.Issuer != "" {
				own = auth.ProviderIdentifier(deps.OIDCProvider.Issuer, strconv.FormatInt(before.ID, 10))
			}

			if err := usernameProblem(auth.CheckUsername(in.Body.Username, users, before.HeadscaleUserID, own)); err != nil {
				return nil, err
			}

			updated, err := deps.Store.SetUsername(ctx, in.ID, in.Body.Username)
			if errors.Is(err, store.ErrUsernameTaken) {
				return nil, huma.Error409Conflict(err.Error())
			}
			if err != nil {
				return nil, statusFor(err, "no such account")
			}

			audit(ctx, deps, p, "account.username", "account", in.ID, before.Email,
				map[string]string{"username": before.Username}, map[string]string{"username": updated.Username})

			return &accountOutput{Body: updated}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "setAccountProfile",
			Method:      http.MethodPut,
			Path:        "/api/accounts/{id}/profile",
			Summary:     "Change the e-mail and name of an account that signs in with a password",
			Tags:        []string{"accounts"},
		}, func(ctx context.Context, in *profileInput) (*accountOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			before, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}
			if before.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}
			if !before.Local() {
				return nil, huma.Error409Conflict("this account's e-mail and name come from the identity provider; change them there")
			}

			email, err := plainAddress(in.Body.Email)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}

			name := strings.TrimSpace(in.Body.DisplayName)
			if name == "" {
				name = email
			}

			updated, err := deps.Store.SetLocalProfile(ctx, in.ID, email, name)
			if errors.Is(err, store.ErrEmailTaken) {
				return nil, huma.Error409Conflict(err.Error())
			}
			if err != nil {
				return nil, statusFor(err, "no such account")
			}

			audit(ctx, deps, p, "account.profile", "account", in.ID, updated.Email,
				map[string]string{"email": before.Email, "displayName": before.DisplayName},
				map[string]string{"email": updated.Email, "displayName": updated.DisplayName})

			return &accountOutput{Body: updated}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "convertAccountToPassword",
			Method:      http.MethodPost,
			Path:        "/api/accounts/{id}/convert",
			Summary:     "Turn an identity-provider account into a password account",
			Description: "The account keeps its id, role, sudo PIN, passkeys and Headscale link. Its e-mail becomes " +
				"what the person signs in with, and a one-time setup link is returned for them to choose a password. " +
				"The link is shown once.",
			Tags: []string{"accounts"},
		}, func(ctx context.Context, in *accountIDInput) (*setupLinkOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			before, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}
			// Converting changes how the account is signed in to, so it follows
			// the rule for the other ways in: owners are an owner's business.
			if before.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}
			if before.Local() {
				return nil, huma.Error409Conflict("this account already signs in with a password")
			}
			if _, err := plainAddress(before.Email); err != nil {
				return nil, huma.Error422UnprocessableEntity("this account has no e-mail address a person could sign in with")
			}

			converted, err := deps.Store.ConvertToLocal(ctx, in.ID)
			switch {
			case errors.Is(err, store.ErrEmailTaken):
				return nil, huma.Error409Conflict("a password account already signs in with that e-mail")
			case err != nil:
				return nil, statusFor(err, "no such account")
			}

			audit(ctx, deps, p, "account.convert", "account", in.ID, converted.Email,
				map[string]string{"signIn": before.OIDCIssuer}, map[string]string{"signIn": "password"})

			return issueSetupLink(ctx, deps, converted)
		})

		huma.Register(api, huma.Operation{
			OperationID: "deleteAccount",
			Method:      http.MethodDelete,
			Path:        "/api/accounts/{id}",
			Summary:     "Delete a Headboard account",
			Description: "Removes the account and its sign-in. The Headscale user it was linked to, and that user's devices, stay.",
			Tags:        []string{"accounts"},
		}, func(ctx context.Context, in *accountIDInput) (*struct{}, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			before, err := deps.Store.UserByID(ctx, in.ID)
			if err != nil {
				return nil, huma.Error404NotFound("no such account")
			}
			if before.ID == p.User.ID {
				return nil, huma.Error409Conflict("you cannot delete the account you are signed in with")
			}
			if before.Role == store.RoleOwner && !p.Can(auth.CapManageOwners) {
				return nil, huma.Error403Forbidden("only an owner can change owners")
			}

			switch err := deps.Store.DeleteAccountKeepingOwner(ctx, in.ID); {
			case errors.Is(err, store.ErrLastOwner):
				return nil, huma.Error409Conflict("this is the only owner who can sign in; promote someone else first")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("no such account")
			case err != nil:
				return nil, statusFor(err, "could not delete the account")
			}

			audit(ctx, deps, p, "account.delete", "account", in.ID, before.Email, before, nil)

			return nil, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "oidcProviderStatus",
			Method:      http.MethodGet,
			Path:        "/api/oidc-provider",
			Summary:     "The built-in sign-in for Headscale and what Headscale must be configured with",
			Tags:        []string{"settings"},
		}, func(ctx context.Context, _ *struct{}) (*struct{ Body oidcProviderBody }, error) {
			if _, err := require(ctx, auth.CapManageSettings); err != nil {
				return nil, err
			}

			info := deps.OIDCProvider
			body := oidcProviderBody{Enabled: info.Enabled, Problem: info.Problem, Headscale: "unknown"}

			if info.Enabled {
				body.Issuer, body.ClientID, body.RedirectURI = info.Issuer, info.ClientID, info.RedirectURI
				if deps.HeadscaleSignIn != nil {
					body.Headscale = deps.HeadscaleSignIn(ctx)
				}
			}

			return &struct{ Body oidcProviderBody }{Body: body}, nil
		})
	})
}

// issueSetupLink replaces the account's setup link and returns the new one.
func issueSetupLink(ctx context.Context, deps Deps, account store.User) (*setupLinkOutput, error) {
	token, hash, err := auth.NewSetupToken()
	if err != nil {
		return nil, huma.NewError(http.StatusInternalServerError, "could not make a setup link", err)
	}

	expires := time.Now().Add(auth.SetupLinkTTL)
	if err := deps.Store.IssueSetupToken(ctx, account.ID, hash, expires); err != nil {
		return nil, statusFor(err, "could not make a setup link")
	}

	// The token goes after "#": a browser keeps that part to itself, so the
	// link's secret reaches no proxy or access log on the way in.
	return &setupLinkOutput{Body: setupLinkBody{
		Account: account, SetupURL: deps.PublicURL + "/setup#" + token, ExpiresAt: expires,
		CanEmail: deps.SetupMailer != nil,
	}}, nil
}

// headscaleUsers reads the live user list. A username cannot be checked
// without it, so an unreachable Headscale refuses the change.
func headscaleUsers(ctx context.Context, deps Deps) ([]types.User, error) {
	if deps.Headscale == nil {
		return nil, huma.Error503ServiceUnavailable("headscale is not reachable, so the username cannot be checked; try again")
	}

	users, err := deps.Headscale.ListUsers(ctx)
	if err != nil {
		return nil, huma.NewError(http.StatusServiceUnavailable,
			"headscale is not reachable, so the username cannot be checked; try again", err)
	}

	return users, nil
}

func hasHeadscaleUser(users []types.User, id int64) bool {
	for _, u := range users {
		if int64(u.ID) == id {
			return true
		}
	}

	return false
}

// usernameProblem maps a refused username onto a status.
func usernameProblem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrUsernameInUse):
		return huma.Error409Conflict(err.Error())
	default:
		return huma.Error422UnprocessableEntity(err.Error())
	}
}

// plainAddress accepts an e-mail address and nothing around it. A display
// name with the address ("Alice <alice@example.com>") parses, but it is the
// sign-in name, so it has to be the bare address.
func plainAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)

	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw || !strings.Contains(raw[strings.LastIndex(raw, "@")+1:], ".") {
		return "", errors.New("enter an e-mail address, like alice@example.com")
	}

	return raw, nil
}
