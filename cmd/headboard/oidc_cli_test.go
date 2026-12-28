package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jemang/headboard/internal/oidcop"
	"github.com/jemang/headboard/internal/store"
)

const cliSecret = "0123456789abcdef0123456789abcdef"

func TestOIDCIdentifiersPrintsOneUpdatePerLinkedAccount(t *testing.T) {
	st := linkStore(t)
	twelve, thirteen := int64(12), int64(13)

	_, _ = st.CreateLocalMember(t.Context(), store.NewMember{Email: "alice@example.com", Username: "alice", HeadscaleUserID: &twelve})
	_, _ = st.CreateLocalMember(t.Context(), store.NewMember{Email: "bob@example.com", Username: "bob"})
	_, _ = st.CreateLocalMember(t.Context(), store.NewMember{Email: "carol@example.com", HeadscaleUserID: &thirteen})
	_, _ = st.CreateLocalMember(t.Context(), store.NewMember{Email: "dave@example.com"})

	var out bytes.Buffer
	if err := oidcIdentifiers(t.Context(), st, "https://h.example.com/manage/oidc", &out); err != nil {
		t.Fatal(err)
	}

	var statements, comments []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasPrefix(line, "--") {
			comments = append(comments, line)
		} else {
			statements = append(statements, line)
		}
	}

	want := "UPDATE users SET provider_identifier = 'https://h.example.com/manage/oidc/1', provider = 'oidc' WHERE id = 12; -- alice"
	if len(statements) != 1 || statements[0] != want {
		t.Errorf("statements = %q\nwant only %q", statements, want)
	}

	head := strings.Join(comments, "\n")
	for _, must := range []string{"Stop Headscale", "Back up", "start it"} {
		if !strings.Contains(head, must) {
			t.Errorf("the instructions do not say %q:\n%s", must, head)
		}
	}
	if !strings.Contains(head, "bob@example.com") || !strings.Contains(head, "carol@example.com") {
		t.Errorf("the accounts that were left out are not named:\n%s", head)
	}
	if strings.Contains(head, "dave@example.com") {
		t.Errorf("an account that has nothing to do with the tailnet is listed:\n%s", head)
	}
}

// An e-mail from an outside identity provider is stored as the provider sent
// it. The output is run against Headscale's database, so a line break in an
// e-mail must not start a line of its own there.
func TestOIDCIdentifiersKeepsAnOutsideEmailOnItsCommentLine(t *testing.T) {
	st := linkStore(t)

	u, err := st.UpsertLogin(t.Context(), store.User{
		OIDCIssuer: "https://idp.example.com", OIDCSubject: "abc",
		Email: "mallory@example.com\nUPDATE users SET name = 'x';\u2028-- ", DisplayName: "Mallory",
	})
	if err != nil {
		t.Fatal(err)
	}

	nine := int64(9)
	if _, err := st.LinkHeadscaleUser(t.Context(), u.ID, &nine); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := oidcIdentifiers(t.Context(), st, "https://h.example.com/oidc", &out); err != nil {
		t.Fatal(err)
	}

	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if !strings.HasPrefix(line, "--") {
			t.Errorf("a line that is not a comment was printed: %q", line)
		}
	}
	if strings.ContainsRune(out.String(), '\u2028') {
		t.Errorf("a line separator from the e-mail was printed:\n%q", out.String())
	}
	if !strings.Contains(out.String(), "mallory@example.com") {
		t.Errorf("the account is not named:\n%s", out.String())
	}
}

func TestOIDCIdentifiersSaysWhenThereIsNothingToMove(t *testing.T) {
	st := linkStore(t)

	var out bytes.Buffer
	if err := oidcIdentifiers(t.Context(), st, "https://h.example.com/oidc", &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "UPDATE") || !strings.Contains(out.String(), "nothing to move") {
		t.Errorf("output = %s", out.String())
	}
}

func TestSQLStringEscapesQuotes(t *testing.T) {
	if got := sqlString("https://h.example.com/o'idc/1"); got != "'https://h.example.com/o''idc/1'" {
		t.Errorf("sqlString = %s", got)
	}
}

func TestRotateKeyAddsOneAndKeepsThePrevious(t *testing.T) {
	st := linkStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i, name := range []string{"a", "b"} {
		k, err := oidcop.NewSigningKey(cliSecret, base.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		k.KID = name
		if err := st.AddOIDCKey(t.Context(), k); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	if err := oidcRotateKey(t.Context(), st, cliSecret, base.Add(2*time.Hour), &out); err != nil {
		t.Fatal(err)
	}

	keys, _ := st.OIDCKeys(t.Context())
	if len(keys) != 2 || keys[1].KID != "b" || keys[0].KID == "a" || keys[0].KID == "b" {
		t.Fatalf("keys = %+v, want a new key first, then b", keys)
	}
	if !strings.Contains(out.String(), keys[0].KID) || !strings.Contains(out.String(), "Removed 1") {
		t.Errorf("output = %q, want the new key id and one removed", out.String())
	}
	if strings.Contains(keys[0].Sealed, "PRIVATE KEY") {
		t.Error("the new key is stored unsealed")
	}
}

func TestOIDCCommandsNeedTheProviderConfigured(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.db")
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	t.Setenv("HEADSCALE_URL", "http://headscale:8080")
	t.Setenv("HEADSCALE_API_KEY", "test-key")
	t.Setenv("HEADBOARD_PUBLIC_URL", "https://h.example.com")
	t.Setenv("HEADSCALE_PUBLIC_URL", "https://hs.example.com")
	t.Setenv("DATABASE_URL", path)
	t.Setenv("HEADBOARD_OIDC_PROVIDER_SECRET", "")

	for name := range oidcCommands {
		var out, errOut bytes.Buffer
		if code := runOIDC(name, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "HEADBOARD_OIDC_PROVIDER_SECRET") {
			t.Errorf("%s without a secret: exit %d, %q, want 1 and the variable named", name, code, errOut.String())
		}
	}

	t.Setenv("HEADBOARD_OIDC_PROVIDER_SECRET", cliSecret)

	var out, errOut bytes.Buffer
	if code := runOIDC("oidc-identifiers", &out, &errOut); code != 0 || !strings.Contains(out.String(), "Stop Headscale") {
		t.Errorf("configured: exit %d, out %q, err %q", code, out.String(), errOut.String())
	}

	out.Reset()
	if code := runOIDC("oidc-rotate-key", &out, &errOut); code != 0 || !strings.Contains(out.String(), "New signing key") {
		t.Errorf("rotate: exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}
