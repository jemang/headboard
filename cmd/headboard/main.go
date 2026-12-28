// Command headboard is a web control plane for Headscale.
//
// It drives an existing Headscale over its REST API and, because Headscale's
// policy engine is imported as a library, answers "which rules apply to this
// device" with Headscale's own evaluation rather than a re-implementation.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog"

	"github.com/jemang/headboard/internal/alerts"
	"github.com/jemang/headboard/internal/api"
	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/config"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/keyreminder"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/oidcop"
	"github.com/jemang/headboard/internal/realip"
	"github.com/jemang/headboard/internal/settings"
	"github.com/jemang/headboard/internal/store"
	"github.com/jemang/headboard/internal/tailnet"
	"github.com/jemang/headboard/internal/web"
	"github.com/jemang/headboard/ui"
)

// headscaleTimeout bounds every call to Headscale. The poller runs on a ticker
// shorter than this, so a hung request must not outlive the interval that
// scheduled it.
const headscaleTimeout = 10 * time.Second

// versionProbeEvery is how often the Headscale version is checked again after
// startup. A version changes only on an upgrade, so a minute is quick enough
// for the banner and cheap for Headscale.
const versionProbeEvery = time.Minute

// clientVersionEvery is how often Tailscale client versions are re-read from
// the Headscale debug server. Each read dumps every node, so it runs well
// below the poll rate; an upgraded client shows within this long.
const clientVersionEvery = 30 * time.Second

// version is the Headboard build version, overridden at release time with
// -ldflags "-X main.version=…".
var version = "0.1.0-dev"

// headscaleVersion is the Headscale release whose policy engine is compiled
// into this binary. It must track the `github.com/juanfont/headscale` version
// in go.mod: the policy evaluation Headboard reports is only correct for the
// server running this version.
const headscaleVersion = "v0.29.8"

// servedUnder mounts everything below a path prefix, so Headboard can share a
// hostname with Headscale behind one proxy:
//
//	https://guard.example.com/          → Headscale
//	https://guard.example.com/manage/   → Headboard
//
// The prefix is stripped here rather than threaded through the router, so every
// handler below — the API, the auth routes, the SPA — keeps seeing the paths it
// already knows. A request for the bare prefix is redirected to the trailing
// slash, because relative asset URLs resolve against the directory otherwise.
func servedUnder(basePath string, next http.Handler) http.Handler {
	if basePath == "" {
		return next
	}

	stripped := http.StripPrefix(basePath, next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == basePath {
			http.Redirect(w, r, basePath+"/", http.StatusMovedPermanently)

			return
		}

		stripped.ServeHTTP(w, r)
	})
}

// notifyInterval is the longest a queued notification e-mail waits; a new
// notification wakes the sender at once.
const notifyInterval = 30 * time.Second

// eventStreamPath is exempt from the request timeout.
const eventStreamPath = "/api/events"

func main() {
	if len(os.Args) > 1 {
		if _, ok := resetCommands[os.Args[1]]; ok {
			os.Exit(runReset(os.Args[1], os.Args[2:], os.Stdout, os.Stderr))
		}
		if _, ok := oidcCommands[os.Args[1]]; ok {
			os.Exit(runOIDC(os.Args[1], os.Stdout, os.Stderr))
		}
	}

	if err := run(); err != nil {
		slog.Error("headboard exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	level := slog.LevelInfo
	if cfg.Dev {
		level = slog.LevelDebug
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	// Headscale's packages log through a global zerolog, and importing its
	// policy engine imports that logger set to trace. Left alone it emits a
	// few lines per second — every poll recompiles the filter — which buries
	// Headboard's own output, including the one-time owner password.
	zerolog.SetGlobalLevel(zerolog.WarnLevel)

	if cfg.Dev {
		zerolog.SetGlobalLevel(zerolog.InfoLevel)
	}

	headscale := hs.New(cfg.HeadscaleURL, cfg.HeadscaleAPIKey, headscaleTimeout)

	// Probing before the listener opens means the version mismatch is the
	// first thing in the log, not something discovered later from wrong
	// answers. A probe failure is not fatal: Headscale may simply be starting
	// up alongside us, and the poller retries.
	//
	// The probe then re-runs every versionProbeEvery (started below), so an
	// upgrade or a /version outage clears from the banner on its own.
	versions := hs.NewVersionWatch(headscale, headscaleVersion, headscaleTimeout, log)
	if err := versions.Check(context.Background()); err != nil {
		log.Warn("could not reach headscale at startup",
			"url", cfg.HeadscaleURL,
			"err", err,
		)
	}

	st, err := store.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	log.Info("database ready", "path", store.Path(cfg.DatabaseURL), "migrations", "applied")

	// Owner-editable settings: environment first (locked), then saved, then
	// the default. Each consumer below reads its setting when it acts.
	sets, err := settings.New(context.Background(), st, os.LookupEnv)
	if err != nil {
		return err
	}
	for _, v := range sets.List() {
		if v.Problem != "" {
			log.Warn("setting not usable; using the default", "setting", v.Key, "problem", v.Problem)
		}
	}

	if err := bootstrapOwner(context.Background(), st, cfg, log); err != nil {
		return err
	}

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(realip.Middleware(cfg.TrustedProxies))
	router.Use(middleware.Recoverer)
	router.Use(web.SecurityHeaders(cfg.Dev && cfg.DevUIProxy != ""))

	// The event stream is exempt from the request timeout: it is meant to
	// stay open. Wrapping it would cut every browser off after 30 seconds.
	router.Use(func(next http.Handler) http.Handler {
		timed := middleware.Timeout(30 * time.Second)(next)

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == eventStreamPath {
				next.ServeHTTP(w, r)

				return
			}

			timed.ServeHTTP(w, r)
		})
	})

	// Sessions are unconditional: password login needs them, and they wrap
	// everything including the SPA, because the login and callback handlers
	// write to the same session the API reads from.
	authn := auth.New(auth.Config{
		SecureCookies:   cfg.SecureCookies(),
		SessionLifetime: func() time.Duration { return sets.Duration(settings.SessionLifetime) },
		BasePath:        cfg.BasePath(),
		// The dev IdP sends no auth_time; nowhere else may a re-auth lack it.
		TrustMissingAuthTime: cfg.Dev,
	}, st)

	if cfg.OIDCConfigured() {
		authCtx, cancelAuth := context.WithTimeout(context.Background(), headscaleTimeout)

		err = authn.EnableOIDC(authCtx, auth.OIDCConfig{
			Issuer:       cfg.OIDCIssuer,
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret,
			RedirectURL:  cfg.RedirectURL(),
		})

		cancelAuth()

		if err != nil {
			return fmt.Errorf("configuring oidc: %w", err)
		}

		log.Info("oidc login enabled",
			"issuer", cfg.OIDCIssuer,
			"redirect", cfg.RedirectURL(),
			"secureCookies", cfg.SecureCookies(),
		)
	} else {
		log.Info("password login only; set OIDC_ISSUER, OIDC_CLIENT_ID and " +
			"OIDC_CLIENT_SECRET to add an identity provider")
	}

	// Passkeys follow the public URL. A URL that cannot carry them (an IP
	// address, plain http off localhost) turns them off with a warning, like a
	// bad mail setting: sign-in by password or identity provider still works.
	// The passkeys setting then turns them on or off without a restart.
	passkeysProblem := cfg.Passkeys.Problem
	if pk := cfg.Passkeys; pk.Enabled {
		if err := authn.EnablePasskeys(auth.PasskeyConfig{RPID: pk.RPID, Origin: pk.Origin}); err != nil {
			passkeysProblem = err.Error()
		}
	}
	authn.SetPasskeysOn(sets.Bool(settings.Passkeys))
	switch {
	case !sets.Bool(settings.Passkeys):
		log.Info("passkey sign-in is off (setting)")
	case authn.PasskeysAvailable():
		log.Info("passkey sign-in enabled", "rpID", cfg.Passkeys.RPID, "origin", cfg.Passkeys.Origin)
	default:
		log.Warn("passkeys are off", "problem", passkeysProblem)
	}

	router.Use(authn.Sessions().LoadAndSave)
	router.Use(authn.Middleware)

	authMux := http.NewServeMux()
	authn.Routes(authMux, headscale, log)
	router.Mount("/auth/", authMux)

	// Built-in sign-in for Headscale: Headboard as its OpenID Connect
	// provider. Mounted after the session middleware, because the
	// authorization endpoint asks who is signed in.
	switch op := cfg.OIDCProvider; {
	case op.Enabled:
		provider, err := oidcop.New(oidcop.Config{
			Issuer:       op.Issuer,
			ClientID:     op.ClientID,
			ClientSecret: op.Secret,
			RedirectURI:  op.RedirectURI,
			LoginURL:     cfg.BasePath() + "/login",
			LogoutURL:    cfg.BasePath() + "/auth/logout",
		}, providerAccounts{store: st}, providerSession{auth: authn}, st, log)
		if err != nil {
			return fmt.Errorf("configuring the sign-in for headscale: %w", err)
		}

		oidcMux := http.NewServeMux()
		provider.Routes(oidcMux)
		router.Mount("/oidc/", oidcMux)

		log.Info("built-in sign-in for headscale enabled",
			"issuer", op.Issuer, "clientID", op.ClientID, "redirect", op.RedirectURI)
	case op.Problem != "":
		log.Warn("built-in sign-in for headscale is off", "problem", op.Problem)
	}

	if !cfg.OIDCProvider.Enabled {
		// Without this the app's page answers /oidc/… with a 200, and a
		// Headscale pointed here by mistake fails on HTML it cannot read
		// where a plain "not found" says what is wrong.
		router.Mount("/oidc/", http.NotFoundHandler())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	watcher := tailnet.New(headscale, cfg.PollInterval, log).
		WithClientVersions(&debugSource{settings: sets, key: cfg.HeadscaleDebugKey, timeout: headscaleTimeout, headscaleHost: settings.Host(cfg.HeadscaleURL)}, clientVersionEvery)

	go watcher.Run(ctx)
	go st.Sessions().Cleanup(ctx, time.Hour)

	if cfg.OIDCProvider.Enabled {
		// Headscale creates a person's user at their first device sign-in.
		// Each new view of the tailnet is checked for users that belong to
		// an account, so the account is linked without anyone doing it.
		linker := &autoLinker{store: st, issuer: cfg.OIDCProvider.Issuer, log: log}
		snapshots, unsubscribe := watcher.Subscribe()

		go func() {
			defer unsubscribe()

			for {
				select {
				case <-ctx.Done():
					return
				case snap, ok := <-snapshots:
					if !ok {
						return
					}
					linker.link(ctx, snap.Users)
				}
			}
		}()
	}

	// setupMailer stays nil without a mail server, so the People page offers
	// only the link to copy.
	var setupMailer api.SetupMailer

	// Notifications: always in-app; by e-mail too once SMTP is set.
	notes := &notify.Service{Store: st, Log: log, PublicURL: cfg.PublicURL}
	rc := cfg.KeyReminder
	if rc.Enabled() {
		notes.Mailer = notify.SMTP{
			Host: rc.SMTPHost, Port: rc.SMTPPort, Username: rc.SMTPUsername, Password: rc.SMTPPassword,
			From: rc.SMTPFrom, TLS: rc.SMTPTLS,
		}
		log.Info("notification e-mail enabled", "smtp", rc.SMTPHost, "port", rc.SMTPPort, "tls", rc.SMTPTLS)

		// With a mail server a person can ask for a password reset link on
		// the sign-in page. Without one an administrator issues a setup link.
		authn.EnablePasswordReset(notes.Mailer, cfg.PublicURL)
		setupMailer = notes.Mailer
	} else if rc.Problem != "" {
		log.Warn("notification e-mail is off: the SMTP settings are not usable; notifications stay in-app", "problem", rc.Problem)
	} else {
		log.Info("notification e-mail off; set HEADBOARD_SMTP_HOST and HEADBOARD_SMTP_FROM to mail admins")
	}

	go notes.Run(ctx, notifyInterval)

	// API key expiry reminders, raised as notifications.
	checker := &keyreminder.Checker{
		Keys:      headscale,
		Store:     st,
		Notify:    notes,
		Log:       log,
		OwnPrefix: hs.APIKeyPrefix(cfg.HeadscaleAPIKey),
		AllKeys:   func() bool { return sets.Bool(settings.KeyReminderAllKeys) },
	}

	go checker.Run(ctx, func() time.Duration { return sets.Duration(settings.KeyReminderInterval) })

	// Security and maintenance notifications: the audit log through the
	// store's hook, the rest from the watcher's snapshot and status.
	if cfg.ServerOffline.Problem != "" {
		log.Warn("server-offline setting not usable; using the default", "problem", cfg.ServerOffline.Problem)
	}
	alerts.SetServerOfflineMailCooldown(cfg.ServerOffline.MailCooldown)
	alerts.SetServerOfflineSeverity(sets.String(settings.ServerOfflineSeverity))

	sources := &alerts.Sources{
		Notify:  notes,
		Store:   st,
		Log:     log,
		Tailnet: watcher,
		PreAuth: headscale,
		DatabaseSize: func() (int64, error) {
			return databaseSize(store.Path(cfg.DatabaseURL))
		},
		Important:             st.ImportantDevices,
		OpenKeys:              st.OpenNotificationKeys,
		ServerOfflineAfter:    cfg.ServerOffline.After,
		ServerOfflineSeverity: func() string { return sets.String(settings.ServerOfflineSeverity) },
		AutoMergeEnabled:      func() bool { return sets.Bool(settings.AutoMergeUsers) },
	}
	sources.Versions = versions
	merger := &autoMerger{headscale: headscale, store: st, log: log, refresh: watcher.Refresh}
	sources.AutoMerge = merger.merge

	// What a saved setting changes right away; the rest is read when used.
	sets.OnChange(func(k settings.Key) {
		switch k {
		case settings.Passkeys:
			authn.SetPasskeysOn(sets.Bool(settings.Passkeys))
		case settings.ServerOfflineSeverity:
			alerts.SetServerOfflineSeverity(sets.String(settings.ServerOfflineSeverity))
		case settings.KeyReminderInterval:
			checker.Reschedule()
		case settings.HeadscaleDebugURL:
			watcher.RefreshClientVersions()
		}
	})

	go versions.Run(ctx, versionProbeEvery)
	st.OnAudit(sources.Observe)

	go sources.Run(ctx, time.Minute)

	var reminder api.KeyReminderSender = notes
	if !rc.Enabled() {
		reminder = nil
	}

	api.Mount(router, api.Deps{
		Version:               version,
		HeadscaleVersion:      headscaleVersion,
		Headscale:             headscale,
		HeadscaleURL:          cfg.HeadscaleURL,
		HeadscaleAPIKeyPrefix: hs.APIKeyPrefix(cfg.HeadscaleAPIKey),
		HeadscalePublicURL:    cfg.HeadscalePublicURL,
		Mutator:               headscale,
		Versions:              versions,
		Store:                 st,
		Tailnet:               watcher,
		OIDCEnabled:           authn.OIDCEnabled(),
		OIDCIssuer:            cfg.OIDCIssuer,
		BasePath:              cfg.BasePath(),
		PublicURL:             cfg.PublicURL,
		OIDCProvider: api.OIDCProviderInfo{
			Enabled:     cfg.OIDCProvider.Enabled,
			Problem:     cfg.OIDCProvider.Problem,
			Issuer:      cfg.OIDCProvider.Issuer,
			ClientID:    cfg.OIDCProvider.ClientID,
			RedirectURI: cfg.OIDCProvider.RedirectURI,
		},
		PasswordReset:       authn.PasswordResetEnabled(),
		SetupMailer:         setupMailer,
		HeadscaleSignIn:     headscaleSignIn(cfg.HeadscaleURL),
		AgentDir:            cfg.AgentDir,
		Sessions:            authn,
		Passkeys:            authn,
		Settings:            sets,
		PasskeysUnavailable: passkeysUnavailable(authn, passkeysProblem),
		KeyReminder:         reminder,
		Notify:              notes,
		Log:                 log,
	})

	// The SPA is mounted last so it only sees paths the API did not claim.
	devProxy := ""
	if cfg.Dev {
		devProxy = cfg.DevUIProxy
	}

	dist, err := ui.Dist()
	if err != nil {
		return err
	}

	spa, err := web.Handler(dist, devProxy, cfg.BasePath(), log)
	if err != nil {
		return err
	}

	router.NotFound(spa.ServeHTTP)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           servedUnder(cfg.BasePath(), router),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)

	go func() {
		log.Info("headboard listening",
			"addr", cfg.Addr,
			"headscale", cfg.HeadscaleURL,
			"headscaleVersion", headscaleVersion,
			"dev", cfg.Dev,
		)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	return srv.Shutdown(shutdownCtx)
}

// bootstrapOwner makes sure there is always a way in.
//
// On an empty database it mints a random password for the owner and prints it
// once — the alternative is a deployment that starts cleanly and cannot be
// signed into, which is what an OIDC-only login meant in practice. With
// HEADBOARD_ADMIN_RESET it does the same for an existing local owner, which is
// the way back in when the password is lost or the identity provider changes.
func bootstrapOwner(ctx context.Context, st *store.Store, cfg config.Config, log *slog.Logger) error {
	count, err := st.CountUsers(ctx)
	if err != nil {
		return err
	}

	switch {
	case count == 0:
		password, err := auth.GeneratePassword()
		if err != nil {
			return err
		}

		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}

		user, err := st.CreateLocalOwner(ctx, cfg.AdminEmail, hash)
		if err != nil {
			return fmt.Errorf("creating the first owner: %w", err)
		}

		announce("First run. Owner account created:", user.Email, password)

	case cfg.AdminReset:
		user, err := st.LocalOwner(ctx)
		if err != nil {
			return fmt.Errorf("HEADBOARD_ADMIN_RESET: no local account to reset: %w", err)
		}

		password, err := auth.GeneratePassword()
		if err != nil {
			return err
		}

		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}

		if err := st.SetPassword(ctx, user.ID, hash); err != nil {
			return err
		}

		announce("HEADBOARD_ADMIN_RESET. Password replaced:", user.Email, password)
		log.Warn("admin password was reset; unset HEADBOARD_ADMIN_RESET before the next restart")
	}

	return nil
}

// announce writes the one-time credential to stderr directly rather than
// through slog: this has to be readable in a scrollback, and a structured log
// line wraps it in quoting that invites transcription errors.
func announce(headline, email, password string) {
	const rule = "────────────────────────────────────────────────────"

	fmt.Fprintf(os.Stderr, "\n%s\n%s\n  email:    %s\n  password: %s\n%s\n%s\n\n",
		rule, headline, email, password,
		"Shown once — change it after signing in.", rule)
}

// databaseSize is the database file plus its write-ahead log on disk.
func databaseSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}

	size := fi.Size()
	if wal, err := os.Stat(path + "-wal"); err == nil {
		size += wal.Size()
	}

	return size, nil
}
