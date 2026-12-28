package auth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/juanfont/headscale/hscontrol/types"
	"github.com/juanfont/headscale/hscontrol/util"
)

var (
	// ErrUsernameInvalid is returned for a name Headscale would not accept.
	ErrUsernameInvalid = errors.New("that username is not valid")
	// ErrUsernameInUse is returned when another Headscale user has the name.
	ErrUsernameInUse = errors.New("another Headscale user already has that name")
)

// CheckUsername reports whether an account may take name as the name of its
// Headscale user.
//
// The rules are Headscale's own (util.ValidateUsername): a name it rejects is
// silently not applied at sign-in, which would leave the user nameless.
//
// A name another Headscale user already has is refused, whatever its case.
// Headscale allows two users with one name when they come from different
// providers, and then a policy token like "alice@" matches both, so the whole
// policy stops compiling. The account's own user is not a collision: the one it
// is linked to (ownHeadscaleUserID), or the one Headscale made for it at a
// sign-in through Headboard (ownIdentifier).
func CheckUsername(name string, headscaleUsers []types.User, ownHeadscaleUserID *int64, ownIdentifier string) error {
	if err := util.ValidateUsername(name); err != nil {
		return fmt.Errorf("%w: %s", ErrUsernameInvalid, err.Error())
	}

	// Headscale also allows one "@", for names that are e-mail addresses. A
	// name from Headboard is a plain name: the "@" would read as a second
	// address in the policy.
	if strings.Contains(name, "@") {
		return fmt.Errorf("%w: it must not contain @", ErrUsernameInvalid)
	}

	for _, u := range headscaleUsers {
		if !strings.EqualFold(u.Name, name) {
			continue
		}

		if ownHeadscaleUserID != nil && int64(u.ID) == *ownHeadscaleUserID {
			continue
		}

		if ownIdentifier != "" && u.ProviderIdentifier.Valid && u.ProviderIdentifier.String == ownIdentifier {
			continue
		}

		return ErrUsernameInUse
	}

	return nil
}
