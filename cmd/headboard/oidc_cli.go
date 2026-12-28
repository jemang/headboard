package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/config"
	"github.com/jemang/headboard/internal/oidcop"
	"github.com/jemang/headboard/internal/store"
)

// Commands for the built-in sign-in for Headscale, run inside the container
// like the recovery commands:
//
//	docker exec <container> headboard oidc-identifiers
//	docker exec <container> headboard oidc-rotate-key
var oidcCommands = map[string]string{
	"oidc-identifiers": "print the SQL that moves existing Headscale users to sign-in through Headboard",
	"oidc-rotate-key":  "replace the key that signs ID tokens; the previous one stays published",
}

// keptSigningKeys is how many keys stay after a rotation: the new one and the
// one before it, for tokens issued just before.
const keptSigningKeys = 2

// runOIDC opens the server's database without migrating it and runs one
// command. It never starts the server.
func runOIDC(name string, stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	if !cfg.OIDCProvider.Enabled {
		problem := cfg.OIDCProvider.Problem
		if problem == "" {
			problem = "HEADBOARD_OIDC_PROVIDER_SECRET is not set"
		}
		fmt.Fprintln(stderr, "the built-in sign-in for Headscale is off:", problem)

		return 1
	}

	ctx := context.Background()

	st, err := store.OpenExisting(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}
	defer st.Close()

	switch name {
	case "oidc-identifiers":
		err = oidcIdentifiers(ctx, st, cfg.OIDCProvider.Issuer, stdout)
	case "oidc-rotate-key":
		err = oidcRotateKey(ctx, st, cfg.OIDCProvider.Secret, time.Now(), stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	return 0
}

// oidcIdentifiers prints one UPDATE per account that is linked to a Headscale
// user and has a username. Run against Headscale's database, each statement
// gives that user the identifier Headscale will look for when the person next
// signs in through Headboard, so they keep their user, devices and addresses.
//
// Headboard never opens Headscale's database. This only prints.
func oidcIdentifiers(ctx context.Context, st *store.Store, issuer string, out io.Writer) error {
	accounts, err := st.ListUsers(ctx)
	if err != nil {
		return err
	}

	var statements, skipped []string

	for _, a := range accounts {
		switch {
		case !a.Linked() && a.Username == "":
			// Not part of the tailnet through Headboard at all.
		case !a.Linked():
			skipped = append(skipped, fmt.Sprintf("-- %s (%s): not linked to a Headscale user. Nothing to move: Headscale makes the user at the first sign-in.", oneLine(a.Email), a.Username))
		case a.Username == "":
			skipped = append(skipped, fmt.Sprintf("-- %s: linked to Headscale user %d but has no username. Set one under People, then run this again.", oneLine(a.Email), *a.HeadscaleUserID))
		default:
			identifier := auth.ProviderIdentifier(issuer, strconv.FormatInt(a.ID, 10))
			statements = append(statements, fmt.Sprintf(
				"UPDATE users SET provider_identifier = %s, provider = 'oidc' WHERE id = %d; -- %s",
				sqlString(identifier), *a.HeadscaleUserID, a.Username))
		}
	}

	fmt.Fprint(out, `-- Moves existing Headscale users to sign-in through Headboard.
-- 1. Stop Headscale.
-- 2. Back up Headscale's database file.
-- 3. Run the statements below against it (for SQLite: sqlite3 db.sqlite < this-file).
-- 4. Point Headscale's oidc settings at Headboard and start it.
-- Each user takes its account's username at the next sign-in.
`)

	if len(statements) == 0 {
		fmt.Fprintln(out, "-- No account is linked to a Headscale user and has a username, so there is nothing to move.")
	}
	for _, s := range statements {
		fmt.Fprintln(out, s)
	}
	for _, s := range skipped {
		fmt.Fprintln(out, s)
	}

	return nil
}

// oneLine drops everything that could end a line. An e-mail from an outside
// identity provider is stored as that provider sent it, and this output is run
// against Headscale's database: a line break inside a comment would start a
// statement.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return -1
		}

		return r
	}, s)
}

// sqlString quotes a value as an SQL string literal.
func sqlString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// oidcRotateKey adds a new signing key and removes all but the newest two.
// The running server reads keys from the database on use, so it signs with the
// new one from its next sign-in on, with no restart.
func oidcRotateKey(ctx context.Context, st *store.Store, secret string, now time.Time, out io.Writer) error {
	key, err := oidcop.NewSigningKey(secret, now)
	if err != nil {
		return err
	}

	if err := st.AddOIDCKey(ctx, key); err != nil {
		return err
	}

	removed, err := st.PruneOIDCKeys(ctx, keptSigningKeys)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "New signing key %s is in use. Removed %d older key(s); the previous key stays published for tokens already issued.\n", key.KID, removed)

	return nil
}
