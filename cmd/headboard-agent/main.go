// Command headboard-agent writes the SSH keys Headboard assigns into
// authorized_keys on this host's Proxmox containers, or on this machine.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jemang/headboard/internal/agent"
)

var version = "dev"

func main() {
	configPath := flag.String("config", "/etc/headboard-agent/config", "agent config written by the installer")
	once := flag.Bool("once", false, "run one full sync and exit")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: headboard-agent [flags] [status | update | uninstall [--force] | unit | version]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	switch flag.Arg(0) {
	case "":
	case "version":
		fmt.Println("headboard-agent", version)

		return
	case "unit":
		fmt.Print(agent.Unit)

		return
	case "status":
		exitOn(status())

		return
	case "update":
		exitOn(update(*configPath))

		return
	case "uninstall":
		sub := flag.NewFlagSet("uninstall", flag.ExitOnError)
		force := sub.Bool("force", false, "remove this agent without clearing the keys it wrote or telling Headboard")
		_ = sub.Parse(flag.Args()[1:])
		exitOn(uninstall(*configPath, *force))

		return
	default:
		flag.Usage()
		os.Exit(2)
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := agent.LoadConfig(*configPath)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		log.Error("bad configuration", "path", *configPath, "err", err)
		os.Exit(1)
	}

	host := agent.DetectHost(agent.ExecRunner{})
	client := agent.NewClient(cfg.URL, cfg.Token, nil)
	client.Version = version

	loop := &agent.Loop{
		Client:    client,
		Host:      host,
		Apply:     agent.Restrict(cfg.AllowUsers, agent.Apply),
		Version:   version,
		Log:       log,
		Interval:  30 * time.Second,
		Wait:      25 * time.Second,
		FullEvery: time.Hour,
		// Best effort: outside its unit the agent has no runtime directory.
		Record: func(st agent.Status) { _ = agent.WriteStatus(agent.StatePath, st) },
	}

	// Headboard may trigger an update only where the host's own config says
	// so (see Config.TakesRemoteUpdates), and only the installed service can
	// replace itself: a copy run by hand, or without root, cannot.
	if _, err := updateTarget(); err == nil && os.Geteuid() == 0 && cfg.TakesRemoteUpdates() {
		loop.SelfUpdate = selfUpdate(cfg, log)
	}
	if cfg.RemoteUpdate && !cfg.TakesRemoteUpdates() {
		log.Warn("remote_update is ignored while allow_users is set; update with `headboard-agent update` on this host")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("headboard-agent starting", "version", version, "mode", host.Mode(), "headboard", cfg.URL)
	if len(cfg.AllowUsers) > 0 {
		log.Info("keys are written only for the unix users this host allows", "allow_users", strings.Join(cfg.AllowUsers, ","))
	}

	if *once {
		if _, err := loop.Once(ctx, "", true); err != nil {
			log.Error("sync failed", "err", err)
			os.Exit(1)
		}

		return
	}

	if err := loop.Run(ctx); err != nil {
		os.Exit(1)
	}
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "headboard-agent:", err)
		os.Exit(1)
	}
}

func run(argv ...string) error {
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", strings.Join(argv, " "), err, strings.TrimSpace(string(out)))
	}

	return nil
}

// fetchUpdate brings the installed binary and its service unit to what the
// Headboard in cfg serves. It restarts nothing. got is what the installed
// binary says it is afterwards.
//
// A unit that could not be refreshed comes back as unitErr, apart from err:
// by then the binary may already be swapped, and a swapped binary has to be
// started whatever happened to the unit.
func fetchUpdate(ctx context.Context, cfg agent.Config) (changed, unitChanged bool, got string, unitErr, err error) {
	exe, err := updateTarget()
	if err != nil {
		return false, false, "", nil, err
	}

	check := func(path string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		out, err := exec.CommandContext(ctx, path, "version").Output()
		got = strings.TrimSpace(string(out))
		if err != nil || !strings.HasPrefix(got, "headboard-agent ") {
			return fmt.Errorf("it does not run here (%q, %v)", got, err)
		}

		// Binaries are not signed yet, so at least a server cannot roll this
		// host back to an older build.
		if offered := strings.TrimPrefix(got, "headboard-agent "); agent.IsDowngrade(version, offered) {
			return fmt.Errorf("refusing to go from %s back to %s", version, offered)
		}

		return nil
	}

	client := agent.NewClient(cfg.URL, cfg.Token, &http.Client{Timeout: 5 * time.Minute})
	client.Version = version

	changed, err = agent.Update(ctx, client, runtime.GOARCH, exe, check)
	if err != nil {
		return false, false, got, nil, err
	}

	// Nothing was downloaded, so nothing was checked: ask the installed
	// binary what it is. It can be newer than this process when an earlier
	// update swapped it and the restart never happened.
	if !changed {
		vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		out, _ := exec.CommandContext(vctx, exe, "version").Output()
		cancel()

		got = strings.TrimSpace(string(out))
	}

	unitChanged, unitErr = refreshUnit(exe)

	return changed, unitChanged, got, unitErr, nil
}

// installedDiffers reports whether the installed binary is another version
// than this process.
func installedDiffers(got string) bool {
	return got != "" && got != "headboard-agent "+version
}

// update fetches the agent from the Headboard in the config, so no token or
// URL has to be typed again, then restarts the service onto it.
func update(configPath string) error {
	if os.Geteuid() != 0 {
		return errors.New("run as root")
	}

	cfg, err := agent.LoadConfig(configPath)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", configPath, err)
	}

	changed, unitChanged, got, unitErr, err := fetchUpdate(context.Background(), cfg)
	if err != nil {
		return err
	}
	if unitErr != nil {
		fmt.Fprintln(os.Stderr, "headboard-agent: the service unit was not refreshed:", unitErr)
	}

	if !changed && !unitChanged {
		fmt.Println("headboard-agent", version, "is already the version Headboard serves.")

		return nil
	}

	if err := run("systemctl", "restart", "headboard-agent"); err != nil {
		return fmt.Errorf("installed %s but could not restart the service: %w", got, err)
	}

	switch {
	case changed && unitChanged:
		fmt.Printf("Updated %s -> %s, refreshed the service unit and restarted the service.\n", version, got)
	case changed:
		fmt.Printf("Updated %s -> %s and restarted the service.\n", version, got)
	default:
		fmt.Println("Refreshed the service unit and restarted the service.")
	}

	return nil
}

// selfUpdate is what the running service does when Headboard asks it to
// update: the same checked fetch as `headboard-agent update`, then a restart
// of itself.
func selfUpdate(cfg agent.Config, log *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		changed, unitChanged, got, unitErr, err := fetchUpdate(ctx, cfg)
		if err != nil {
			return err
		}
		if unitErr != nil {
			log.Warn("the service unit was not refreshed", "err", unitErr)
		}
		if !changed && !unitChanged && !installedDiffers(got) {
			log.Info("already the version Headboard serves")

			return nil
		}

		log.Info("updated; restarting", "from", version, "to", strings.TrimPrefix(got, "headboard-agent "))

		// Under systemd the service is restarted by systemd, which also
		// applies a changed unit. --no-block: the restart stops this very
		// process, so waiting for it would wait for itself.
		if os.Getenv("INVOCATION_ID") != "" {
			if err := run("systemctl", "--no-block", "restart", "headboard-agent"); err == nil {
				return nil
			}
		}

		// Started by hand, or systemctl is not there: become the new binary.
		return syscall.Exec(agent.Installed.Exe, os.Args, os.Environ())
	}
}

// refreshUnit brings the service unit to the one the installed binary
// carries, so limits added in a later version reach hosts installed before
// it. The text comes from the installed binary, not this process: during an
// upgrade this process is still the old version.
func refreshUnit(exe string) (bool, error) {
	// Not a systemd host: there is no unit to keep, and nothing to reload.
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, exe, "unit").Output()
	if err != nil || !strings.HasPrefix(string(out), "[Unit]") {
		// A binary from before the unit moved into the agent: nothing to refresh.
		return false, nil
	}

	changed, err := agent.RefreshUnit(agent.Installed.Unit, string(out))
	if err != nil {
		return false, fmt.Errorf("refreshing %s: %w", agent.Installed.Unit, err)
	}
	if !changed {
		return false, nil
	}

	if err := run("systemctl", "daemon-reload"); err != nil {
		return false, err
	}

	return true, nil
}

// status prints what the running service last did. It reads only the state
// file the service leaves in /run, so it never talks to Headboard itself.
func status() error {
	st, ok, err := agent.ReadStatus(agent.StatePath)
	if errors.Is(err, os.ErrPermission) {
		return errors.New("run as root")
	}
	if err != nil {
		return err
	}

	service := "not running under systemd"
	if out, err := exec.Command("systemctl", "is-active", "headboard-agent").Output(); err == nil || len(out) > 0 {
		service = strings.TrimSpace(string(out))
	}

	if !ok {
		fmt.Println("headboard-agent", version)
		fmt.Printf("Service: %s. It has left no state yet: it has not finished a first sync, or it runs a version from before `status`.\n", service)

		return nil
	}

	agent.RenderStatus(os.Stdout, st, service, time.Now())

	return nil
}

// updateTarget is the binary the service runs. It is never os.Executable():
// update run from a copy elsewhere would replace the copy and restart the old
// service binary while reporting success.
func updateTarget() (string, error) {
	exe := agent.Installed.Exe
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("no agent installed at %s; run the installer from Headboard", exe)
	}

	return exe, nil
}

// uninstall first removes every block this agent wrote and has Headboard
// delete it, so nothing is left behind on either side: no keys on servers
// that Headboard has forgotten, no live token. Anything that stops that keeps
// the agent installed and running. --force skips it.
func uninstall(configPath string, force bool) error {
	if os.Geteuid() != 0 {
		return errors.New("run as root")
	}

	if !force {
		if err := retire(configPath); err != nil {
			return err
		}
	}

	paths := agent.Installed
	if filepath.Dir(configPath) != paths.Config {
		paths.ConfigFile = configPath
	}

	if err := agent.Uninstall(paths, run); err != nil {
		return err
	}

	if force {
		fmt.Println("headboard-agent removed. Keys it wrote are still in place, and Headboard still lists it: revoke it there and run the cleanup commands it shows.")
	} else {
		fmt.Println("headboard-agent removed, and Headboard no longer lists it.")
	}

	return nil
}

func retire(configPath string) error {
	cfg, err := agent.LoadConfig(configPath)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w; nothing removed (use --force to remove anyway)", configPath, err)
	}

	// Stopped so the running agent cannot write a block back mid-way.
	_ = run("systemctl", "stop", "headboard-agent")

	client := agent.NewClient(cfg.URL, cfg.Token, nil)
	out, err := agent.Retire(context.Background(), client, agent.DetectHost(agent.ExecRunner{}))

	for _, w := range out.Warnings {
		fmt.Fprintf(os.Stderr, "  %s %s: %s\n", w.Ref, w.UnixUser, w.Message)
	}
	if len(out.Cleared) > 0 {
		fmt.Printf("Removed %d key block(s).\n", len(out.Cleared))
	}

	switch {
	case errors.Is(err, agent.ErrUnauthorized):
		err = errors.New("Headboard rejected this agent's token: it was revoked there already. Use --force, then run the cleanup commands Headboard showed")
	case err == nil && !out.Retired:
		for _, p := range out.Remaining {
			fmt.Fprintf(os.Stderr, "  still written: %s %s\n", p.Ref, p.UnixUser)
		}
		err = errors.New("some keys could not be removed (see above); the agent stays installed. Fix that and run uninstall again, or use --force")
	}
	if err != nil {
		_ = run("systemctl", "start", "headboard-agent")

		return err
	}

	return nil
}
