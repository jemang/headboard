// Package api exposes Headboard's own HTTP API.
//
// It is deliberately separate from the Headscale API: the browser talks only to
// these routes, and the Headscale admin key never leaves the server. Handlers
// are declared with Huma so the OpenAPI document at /api/openapi is generated
// from the same types the handlers use, rather than maintained by hand.
package api

import (
	"context"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/settings"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
)

// Deps is the dependency surface the API needs. It grows as milestones land
// (T3 adds the policy manager, T4 auth and store).
type Deps struct {
	// Version is Headboard's build version, reported by /api/health.
	Version string

	// HeadscaleVersion is the version Headboard was compiled against. The
	// policy engine is imported from Headscale as a library, so a server
	// running a different version is a real correctness risk, not a
	// cosmetic mismatch.
	HeadscaleVersion string

	// Headscale is the read client for the server this process drives.
	Headscale hs.Client

	// HeadscaleURL is how this process reaches Headscale.
	HeadscaleURL string

	// HeadscaleAPIKeyPrefix identifies the API key Headboard uses. It is public
	// metadata only; the configured credential never leaves the process.
	HeadscaleAPIKeyPrefix string

	// HeadscalePublicURL is how *devices* reach it, which is not always the
	// same address. It is what goes into the generated tailscale up command;
	// never the API key.
	HeadscalePublicURL string

	// Mutator is the write client. Separate from Headscale so a handler
	// that only reads cannot accidentally write.
	Mutator hs.Mutator

	// Versions is the Headscale version probe, re-run on an interval so the
	// banner clears after an upgrade without a restart. Nil reads as unknown.
	Versions VersionSource

	// Store is Headboard's own database.
	Store *store.Store

	// Tailnet is the polled view of Headscale. Handlers read from its
	// current snapshot rather than calling Headscale per request, so a
	// device list and the rules beside it describe the same instant.
	Tailnet *tailnet.Watcher

	// OIDCEnabled reports whether login is configured, so the login screen
	// can say what is wrong instead of failing at the redirect.
	OIDCEnabled bool

	// OIDCIssuer is shown on the login screen to confirm which identity
	// provider a person is about to be sent to.
	OIDCIssuer string

	// PublicURL is where browsers reach Headboard, without a trailing slash.
	// Links handed to a person outside the app (a setup link) start with it.
	PublicURL string

	// OIDCProvider describes the built-in sign-in for Headscale: whether it is
	// on and what Headscale must be configured with. Never the client secret.
	OIDCProvider OIDCProviderInfo

	// SetupMailer mails a setup link to the account it is for. Nil when no
	// mail server is configured.
	SetupMailer SetupMailer

	// PasswordReset is whether a person can ask for a password reset link on
	// the sign-in page.
	PasswordReset bool

	// HeadscaleSignIn reports whether Headscale answers its sign-in callback:
	// "active", "callback-missing" or "unknown". Nil reads as unknown.
	HeadscaleSignIn func(context.Context) string

	// BasePath is the path Headboard is served under, empty at a site root.
	// Handlers see stripped paths, so any URL handed to the *browser* has to
	// put it back — the login URL below being the only one.
	BasePath string

	// AgentDir holds the bundled headboard-agent binaries served to the
	// installer. Empty or missing means this build has none.
	AgentDir string

	// Sessions opens and closes sudo on the caller's session. Nil in tests
	// that never reach a sudo grant.
	Sessions SudoSessions

	// Passkeys registers passkeys on the caller's session. Nil, or one that
	// reports them off, hides every passkey endpoint behind a 404.
	Passkeys PasskeyService

	// Settings are the owner-editable settings. Nil hides the endpoints.
	Settings *settings.Service

	// PasskeysUnavailable is why passkeys cannot be on whatever the setting
	// says (the public URL cannot carry them); empty when they can.
	PasskeysUnavailable string

	// KeyReminder sends the test e-mail and counts e-mail recipients for the
	// Keys page. Nil when SMTP is not configured.
	KeyReminder KeyReminderSender

	// Notify is the notification system. Nil in tests that do not use it.
	Notify *notify.Service

	Log *slog.Logger
}

// VersionSource is the latest Headscale version probe.
type VersionSource interface {
	Current() (p hs.Probe, known bool)
}

// KeyReminderSender is the part of the notification e-mail the API uses.
type KeyReminderSender interface {
	SendTest(ctx context.Context) (int, error)
	// Recipients is how many addresses the e-mails would go to now.
	Recipients(ctx context.Context) (int, error)
}

// registrations is populated by each resource file's init, so adding a resource
// means adding a file rather than editing a shared list.
var registrations []func(huma.API, Deps)

// register is called from each resource file's init.
func register(fn func(huma.API, Deps)) {
	registrations = append(registrations, fn)
}

// Config returns the Huma configuration shared by the server and tests.
func Config(version string) huma.Config {
	cfg := huma.DefaultConfig("Headboard API", version)
	cfg.Info.Description = "Headboard's own API. The browser talks to this; " +
		"Headscale is reached server-side only."
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"

	// Keep "$schema" out of response bodies: the UI is the only consumer and
	// the OpenAPI document already describes every shape.
	cfg.SchemasPath = ""
	cfg.CreateHooks = nil

	return cfg
}

// Mount builds the Huma API on router and registers every operation.
func Mount(router chi.Router, deps Deps) huma.API {
	if deps.Log != nil {
		errorLog.Store(deps.Log)
	}

	api := humachi.New(router, Config(deps.Version))

	for _, fn := range registrations {
		fn(api, deps)
	}

	// SSE is mounted directly rather than through Huma: the response is an
	// open stream, not a body, and OpenAPI has nothing useful to say about
	// it. The chi timeout middleware is skipped for the same reason.
	if deps.Tailnet != nil {
		router.Get("/api/events", EventsHandler(deps.Tailnet, deps.Notify))
	}

	// The installer and agent binary are files, not JSON, and must be
	// fetchable before the agent has a token.
	router.Get("/api/ssh/agent/install.sh", installScriptHandler())
	router.Get("/api/ssh/agent/bin/{arch}", agentBinaryHandler(deps.AgentDir))

	return api
}
