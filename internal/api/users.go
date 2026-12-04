package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/juanfont/headscale/hscontrol/types"
	"github.com/juanfont/headscale/hscontrol/util"

	"github.com/jemang/headboard/internal/auth"
)

// TailnetUser is a Headscale user — the owner of devices. Distinct from a
// Headboard account, which is an OIDC identity with a role.
type TailnetUser struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`

	// ProviderID is Headscale's provider_identifier. Empty means the user
	// was created with the CLI and can never be matched to an OIDC login
	// automatically — the admin console has to link it by hand.
	ProviderID string `json:"providerId,omitempty"`

	Devices int `json:"devices"`

	// LinkedAccountID is the Headboard account claiming this user, if any.
	LinkedAccountID *int64 `json:"linkedAccountId,omitempty"`
}

type usersOutput struct {
	Body struct {
		Users []TailnetUser `json:"users"`
	}
}

type createUserInput struct {
	Body struct {
		Name        string `json:"name" minLength:"1" maxLength:"63"`
		DisplayName string `json:"displayName,omitempty"`
		Email       string `json:"email,omitempty"`
	}
}

type userIDInput struct {
	ID uint `path:"id"`
}

type renameUserInput struct {
	ID   uint `path:"id"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"63"`
	}
}

type userOutput struct {
	Body TailnetUser
}

// duplicateUserName reports whether any user already has the given name,
// case-insensitively. Headscale itself permits two users to share a name once
// one has an OIDC provider identifier (the unique index is on Name+
// ProviderIdentifier together, not Name alone) — but a name Headboard's own
// "create user" action introduces has no such identifier, so it can only ever
// collide, leaving an ambiguous "name@" token for policy to resolve.
// userRef names a Headscale user for the audit log, nil when it is not in the
// snapshot. The id alone means nothing once the user is gone.
func userRef(users []types.User, id uint) map[string]string {
	for _, u := range users {
		if u.ID == id {
			return map[string]string{"name": u.Name, "email": u.Email}
		}
	}

	return nil
}

func duplicateUserName(users []types.User, name string) bool {
	for _, u := range users {
		if strings.EqualFold(u.Name, name) {
			return true
		}
	}

	return false
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "listTailnetUsers",
			Method:      http.MethodGet,
			Path:        "/api/users",
			Summary:     "Headscale users, with device counts and account links",
			Tags:        []string{"users"},
		}, func(ctx context.Context, _ *struct{}) (*usersOutput, error) {
			if _, err := require(ctx, auth.CapViewAll); err != nil {
				return nil, err
			}

			snap, err := currentSnapshot(deps)
			if err != nil {
				return nil, err
			}

			// One pass to count devices per owner, rather than a scan
			// per user.
			counts := make(map[uint]int, len(snap.Users))
			for _, n := range snap.Nodes {
				if n.UserID != nil {
					counts[*n.UserID]++
				}
			}

			links := make(map[int64]int64)

			if accounts, err := deps.Store.ListUsers(ctx); err == nil {
				for _, a := range accounts {
					if a.HeadscaleUserID != nil {
						links[*a.HeadscaleUserID] = a.ID
					}
				}
			}

			out := &usersOutput{}
			out.Body.Users = []TailnetUser{}

			for _, u := range snap.Users {
				tu := TailnetUser{
					ID:          u.ID,
					Name:        u.Name,
					DisplayName: u.DisplayName,
					Email:       u.Email,
					Devices:     counts[u.ID],
				}

				if u.ProviderIdentifier.Valid {
					tu.ProviderID = u.ProviderIdentifier.String
				}

				if id, ok := links[int64(u.ID)]; ok {
					tu.LinkedAccountID = &id
				}

				out.Body.Users = append(out.Body.Users, tu)
			}

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "createTailnetUser",
			Method:      http.MethodPost,
			Path:        "/api/users",
			Summary:     "Create a Headscale user",
			Description: "A user created here has no OIDC provider identifier, so it will not " +
				"match a login automatically and must be linked from the accounts page.",
			Tags: []string{"users"},
		}, func(ctx context.Context, in *createUserInput) (*userOutput, error) {
			p, err := require(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			if problem := userNameProblem(in.Body.Name); problem != "" {
				return nil, huma.Error422UnprocessableEntity(problem)
			}

			snap, err := currentSnapshot(deps)
			if err != nil {
				return nil, err
			}

			if duplicateUserName(snap.Users, in.Body.Name) {
				return nil, huma.Error409Conflict(
					"There is already a user named " + in.Body.Name + ". Pick another name, " +
						"or link the existing user to a sign-in under Headboard accounts on this page.")
			}

			user, err := deps.Mutator.CreateUser(ctx, in.Body.Name, in.Body.DisplayName, in.Body.Email)
			if err != nil {
				return nil, upstream(err, "could not create the user")
			}

			finish(ctx, deps, p, "user.create", "user", int64(user.ID), user.Name, nil, in.Body)

			return &userOutput{Body: TailnetUser{
				ID: user.ID, Name: user.Name,
				DisplayName: user.DisplayName, Email: user.Email,
			}}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "renameTailnetUser",
			Method:      http.MethodPost,
			Path:        "/api/users/{id}/rename",
			Summary:     "Rename a Headscale user",
			Tags:        []string{"users"},
		}, func(ctx context.Context, in *renameUserInput) (*userOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			if problem := userNameProblem(in.Body.Name); problem != "" {
				return nil, huma.Error422UnprocessableEntity(problem)
			}

			// Best effort: without a snapshot the rename still happens, the
			// log just lacks the old name.
			var before map[string]string
			if snap, err := currentSnapshot(deps); err == nil {
				before = userRef(snap.Users, in.ID)
			}

			user, err := deps.Mutator.RenameUser(ctx, in.ID, in.Body.Name)
			if err != nil {
				return nil, upstream(err, "could not rename the user")
			}

			finish(ctx, deps, p, "user.rename", "user", int64(in.ID), in.Body.Name, before, in.Body)

			return &userOutput{Body: TailnetUser{
				ID: user.ID, Name: user.Name,
				DisplayName: user.DisplayName, Email: user.Email,
			}}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "deleteTailnetUser",
			Method:      http.MethodDelete,
			Path:        "/api/users/{id}",
			Summary:     "Delete a Headscale user",
			Description: "Refused while the user still owns devices: deleting one upstream " +
				"removes their machines from the tailnet with no way back.",
			Tags: []string{"users"},
		}, func(ctx context.Context, in *userIDInput) (*struct{}, error) {
			p, err := requireSudo(ctx, auth.CapManageUsers)
			if err != nil {
				return nil, err
			}

			snap, err := currentSnapshot(deps)
			if err != nil {
				return nil, err
			}

			var owned int

			for _, n := range snap.Nodes {
				if n.UserID != nil && *n.UserID == in.ID {
					owned++
				}
			}

			// Headscale would cascade the delete. Making that explicit
			// here means nobody removes a person and silently takes
			// their laptops off the network.
			if owned > 0 {
				return nil, huma.Error409Conflict(
					"this user still owns devices; remove or reassign them first")
			}

			if err := deps.Mutator.DeleteUser(ctx, in.ID); err != nil {
				return nil, upstream(err, "could not delete the user")
			}

			// Headscale has already dropped the user, so this cannot roll it
			// back. A failure leaves orphan rows that sync already ignores
			// (their user id no longer resolves) and the SSH page lists.
			if err := deps.Store.DeleteSSHUser(ctx, uint64(in.ID)); err != nil {
				deps.Log.Error("ssh cleanup after user delete failed", "user", in.ID, "err", err)
			}

			finish(ctx, deps, p, "user.delete", "user", int64(in.ID), userRef(snap.Users, in.ID)["name"], userRef(snap.Users, in.ID), nil)

			return nil, nil
		})
	})
}

// userNameRule is Headscale's rule for user names, in words. The UI shows the
// same sentence (ui/src/lib/userName.ts).
const userNameRule = "A user name is 2 to 63 characters, starts with a letter, and has only letters, digits, '-', '.', '_' and at most one '@'."

// userNameProblem checks a name with the function Headscale itself runs on
// create and rename (util.ValidateUsername in the pinned v0.29.3), so a bad
// name gets a reason here instead of a generic upstream failure.
func userNameProblem(name string) string {
	if err := util.ValidateUsername(name); err != nil {
		return "This user name cannot be used (" + err.Error() + "). " + userNameRule
	}

	return ""
}
