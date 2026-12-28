package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"

	"github.com/juanfont/headscale/hscontrol/types"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

// autoLinker connects an account to the Headscale user that Headscale made for
// it at a sign-in through Headboard.
//
// Headscale creates that user at the first device sign-in, with the identifier
// issuer/subject. Headboard is the issuer and the subject is the account id,
// so the match is exact: nothing here compares names or e-mail addresses.
type autoLinker struct {
	store  *store.Store
	issuer string
	log    *slog.Logger
}

// link links every unlinked account whose own identifier a Headscale user
// carries, and reports how many it linked.
func (l *autoLinker) link(ctx context.Context, users []types.User) int {
	byIdentifier := make(map[string]types.User, len(users))
	for _, u := range users {
		if u.ProviderIdentifier.Valid && u.ProviderIdentifier.String != "" {
			byIdentifier[u.ProviderIdentifier.String] = u
		}
	}

	if len(byIdentifier) == 0 {
		return 0
	}

	accounts, err := l.store.ListUsers(ctx)
	if err != nil {
		l.log.Warn("linking accounts to headscale users: could not list accounts", "err", err)

		return 0
	}

	linked := 0

	for _, a := range accounts {
		// An account without a username never signed in to Headscale through
		// Headboard, so no user can be its own.
		if a.Linked() || a.Username == "" {
			continue
		}

		u, ok := byIdentifier[auth.ProviderIdentifier(l.issuer, strconv.FormatInt(a.ID, 10))]
		if !ok {
			continue
		}

		id := int64(u.ID)

		updated, err := l.store.LinkHeadscaleUser(ctx, a.ID, &id)
		if errors.Is(err, store.ErrLinkTaken) {
			l.log.Warn("linking accounts to headscale users: that headscale user is linked to another account",
				"account", a.Email, "headscaleUser", u.Name)

			continue
		}
		if err != nil {
			l.log.Warn("linking accounts to headscale users: could not link", "account", a.Email, "err", err)

			continue
		}

		linked++
		l.log.Info("account linked to its headscale user", "account", a.Email, "headscaleUser", u.Name)

		before, _ := json.Marshal(a)
		after, _ := json.Marshal(updated)
		if err := l.store.Audit(ctx, store.AuditEntry{
			ActorLabel: "system", Action: "account.link", TargetType: "account",
			TargetID: strconv.FormatInt(a.ID, 10), TargetLabel: a.Email, Before: before, After: after,
		}); err != nil {
			l.log.Warn("linking accounts to headscale users: audit not written", "account", a.Email, "err", err)
		}
	}

	return linked
}
