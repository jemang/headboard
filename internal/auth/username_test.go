package auth

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/juanfont/headscale/hscontrol/types"
	"gorm.io/gorm"
)

func TestCheckUsername(t *testing.T) {
	five := int64(5)
	own := "https://headboard.example.com/oidc/7"

	alice := types.User{Model: gorm.Model{ID: 5}, Name: "alice"}
	mine := types.User{Model: gorm.Model{ID: 9}, Name: "alice", ProviderIdentifier: sql.NullString{String: own, Valid: true}}

	tests := []struct {
		label string
		name  string
		users []types.User
		ownID *int64
		ident string
		want  error
	}{
		{"too short", "a", nil, nil, "", ErrUsernameInvalid},
		{"starts with a digit", "1abc", nil, nil, "", ErrUsernameInvalid},
		{"has a space", "al ice", nil, nil, "", ErrUsernameInvalid},
		{"looks like an address", "alice@example.com", nil, nil, "", ErrUsernameInvalid},
		{"free name", "alice", nil, nil, "", nil},
		{"taken in headscale", "alice", []types.User{alice}, nil, "", ErrUsernameInUse},
		{"taken, other case", "Alice", []types.User{alice}, nil, "", ErrUsernameInUse},
		{"the linked user itself", "alice", []types.User{alice}, &five, "", nil},
		{"the user headscale made for this account", "alice", []types.User{mine}, nil, own, nil},
		{"someone else's user from this provider", "alice", []types.User{mine}, nil, "https://headboard.example.com/oidc/8", ErrUsernameInUse},
	}

	for _, tt := range tests {
		err := CheckUsername(tt.name, tt.users, tt.ownID, tt.ident)
		if tt.want == nil && err != nil {
			t.Errorf("%s: err = %v, want none", tt.label, err)
		}
		if tt.want != nil && !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.label, err, tt.want)
		}
	}
}
