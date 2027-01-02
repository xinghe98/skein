// Command skeind is the headless multi-agent orchestration and event-sourced
// memory daemon for skein.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero telemetry, zero cloud accounts, zero plaintext relay access.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

const daemonVersion = "0.1.52-wave2"

type runOptions struct {
	HomeDir      string
	ListenAddr   string
	WSSListen    string
	WSSPublicURL string
	RelayURL     string
	RelayKey     string
	UpdatesDir   string
	UpdatesURL   string
	APNSKeyPath  string
	APNSKeyID    string
	APNSTeamID   string
	APNSTopic    string
	ShowVersion  bool
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "peer":
			os.Exit(runPeerCLI(os.Args[2:]))
		case "pair":
			os.Exit(runPairCLI(os.Args[2:]))
		case "updates":
			os.Exit(runUpdatesCLI(os.Args[2:]))
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opts, err := parseFlags(os.Args[1:], os.Stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		os.Exit(2)
	}

	if opts.ShowVersion {
		writeVersion(os.Stdout)
		return
	}

	// Self-verify Antigravity compliance invariant on startup.
	if err := adapter.ValidateAntigravityArgs(adapter.AntigravityACPArgs()); err != nil {
		slog.Error("antigravity compliance check failed", "err", err)
		os.Exit(1)
	}

	if err := run(ctx, opts); err != nil {
		slog.Error("skeind exited with error", "err", err)
		os.Exit(1)
	}
}

func parseFlags(args []string, errOut io.Writer) (runOptions, error) {
	var opts runOptions
	fs := flag.NewFlagSet("skeind", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.StringVar(&opts.HomeDir, "home", "", "skein state/config directory (defaults to $SKEIN_HOME or ~/.skein)")
	fs.StringVar(&opts.ListenAddr, "listen", "", "loopback or WireGuard/Tailscale listen address (defaults to config or 127.0.0.1:0)")
	fs.StringVar(&opts.WSSListen, "wss-listen", "", "optional TLS 1.3 WSS listen address for remote pairing")
	fs.StringVar(&opts.WSSPublicURL, "wss-public-url", "", "optional advertised wss:// URL for QR pairing (e.g. DDNS wss://home.example.com:49280/ws)")
	fs.StringVar(&opts.RelayURL, "relay-url", "", "optional E2EE blind-forwarding relay URL (e.g. yetone/alma-relay https://relay.example.net)")
	fs.StringVar(&opts.RelayKey, "relay-key", "", "optional relay registration key or JWT (falls back to SKEIN_RELAY_KEY env or daemon.relay_key)")
	fs.StringVar(&opts.UpdatesDir, "updates-dir", "", "optional self-hosted app update directory (falls back to SKEIN_UPDATES_DIR env, daemon.updates_dir, or <home>/updates)")
	fs.StringVar(&opts.UpdatesURL, "updates-url", "", "optional self-hosted LAN/HTTPS OTA portal URL serving version.json (falls back to SKEIN_UPDATES_URL env or daemon.updates_url)")
	fs.StringVar(&opts.APNSKeyPath, "apns-key-path", "", "optional Apple APNs .p8 private key path for direct iOS push & Live Activity updates (falls back to SKEIN_APNS_KEY_PATH env or daemon.apns_key_path)")
	fs.StringVar(&opts.APNSKeyID, "apns-key-id", "", "optional 10-char Apple APNs Key ID (falls back to SKEIN_APNS_KEY_ID env or daemon.apns_key_id)")
	fs.StringVar(&opts.APNSTeamID, "apns-team-id", "", "optional 10-char Apple Developer Team ID (falls back to SKEIN_APNS_TEAM_ID env or daemon.apns_team_id)")
	fs.StringVar(&opts.APNSTopic, "apns-topic", "", "optional default Apple APNs bundle topic (falls back to SKEIN_APNS_TOPIC env or daemon.apns_topic)")
	fs.BoolVar(&opts.ShowVersion, "version", false, "print skeind version and exit")
	if err := fs.Parse(args); err != nil {
		return runOptions{}, err
	}
	return opts, nil
}

func writeVersion(w io.Writer) {
	_, _ = fmt.Fprintf(w, "skeind %s (schema %s, zero-telemetry)\n", daemonVersion, protocol.SchemaVersion)
}

func run(ctx context.Context, opts runOptions) error {
	if err := adapter.ValidateAntigravityArgs(adapter.AntigravityACPArgs()); err != nil {
		return fmt.Errorf("antigravity compliance check failed: %w", err)
	}

	mgr, diags, cfgErr := config.NewManager(strings.TrimSpace(opts.HomeDir))
	if mgr == nil {
		return fmt.Errorf("load config: %w", cfgErr)
	}
	if cfgErr != nil {
		slog.Warn("invalid config.toml; falling back to safe defaults", "err", cfgErr, "diagnostics", len(diags))
	}

	snap := mgr.Current()
	cfg := snap.Config

	if existing, ok := probeHealthyExistingDaemon(ctx, snap.HomeDir); ok {
		slog.Info("skeind already running for home; reusing existing daemon",
			"home", snap.HomeDir,
			"pid", existing.PID,
			"addr", existing.ListenAddr,
		)
		return nil
	}

	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = strings.TrimSpace(cfg.Daemon.LoopbackListen)
	}
	if listenAddr == "" {
		listenAddr = "127.0.0.1:0"
	}

	wssListen := strings.TrimSpace(opts.WSSListen)
	if wssListen == "" {
		wssListen = strings.TrimSpace(cfg.Daemon.WSSListen)
	}

	wssPublicURL := strings.TrimSpace(opts.WSSPublicURL)
	if wssPublicURL == "" {
		wssPublicURL = strings.TrimSpace(cfg.Daemon.WSSPublicURL)
	}

	relayURL := strings.TrimSpace(opts.RelayURL)
	relayAutoBind := cfg.Daemon.RelayAutoBind
	if relayURL != "" {
		relayAutoBind = true
	} else {
		relayURL = strings.TrimSpace(cfg.Daemon.RelayURL)
	}

	relayKey := strings.TrimSpace(opts.RelayKey)
	if relayKey == "" {
		relayKey = strings.TrimSpace(os.Getenv("SKEIN_RELAY_KEY"))
	}
	if relayKey == "" {
		relayKey = strings.TrimSpace(cfg.Daemon.RelayKey)
	}

	updatesDir := resolveUpdatesDir(opts.UpdatesDir, os.Getenv("SKEIN_UPDATES_DIR"), cfg.Daemon.UpdatesDir, snap.HomeDir)
	updatesURL, updatesURLPinned := resolveUpdatesURL(opts.UpdatesURL, os.Getenv("SKEIN_UPDATES_URL"), cfg.Daemon.UpdatesURL)

	apnsKeyPath := firstNonEmpty(opts.APNSKeyPath, os.Getenv("SKEIN_APNS_KEY_PATH"), cfg.Daemon.APNSKeyPath)
	apnsKeyPEM := strings.TrimSpace(os.Getenv("SKEIN_APNS_KEY_PEM"))
	apnsKeyID := firstNonEmpty(opts.APNSKeyID, os.Getenv("SKEIN_APNS_KEY_ID"), cfg.Daemon.APNSKeyID)
	apnsTeamID := firstNonEmpty(opts.APNSTeamID, os.Getenv("SKEIN_APNS_TEAM_ID"), cfg.Daemon.APNSTeamID)
	apnsTopic := firstNonEmpty(opts.APNSTopic, os.Getenv("SKEIN_APNS_TOPIC"), cfg.Daemon.APNSTopic)

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:          snap.HomeDir,
		HostID:           "local",
		HostName:         hostnameOrFallback(),
		DaemonVersion:    daemonVersion,
		DefaultLocale:    cfg.Language,
		LoopbackListen:   listenAddr,
		WSSListen:        wssListen,
		WSSPublicURL:     wssPublicURL,
		RelayURL:         relayURL,
		RelayKey:         relayKey,
		RelayAutoBind:    relayAutoBind,
		APNSKeyPath:      apnsKeyPath,
		APNSKeyPEM:       apnsKeyPEM,
		APNSKeyID:        apnsKeyID,
		APNSTeamID:       apnsTeamID,
		APNSTopic:        apnsTopic,
		UpdatesDir:       updatesDir,
		UpdatesURL:       updatesURL,
		UpdatesURLPinned: updatesURLPinned,
		WriteEndpoint:       true,
		EnableOnlinePricing: !envTruthy(os.Getenv("SKEIN_DISABLE_ONLINE_PRICING")),
		Drivers:             builtinDrivers(cfg),
		BinaryOverrides:     binaryOverrides(cfg),
		UpgradeCommands:     upgradeCommands(cfg),
		ModelRoles:          cfg.ToProtocolRoles(),
		ApprovalPolicy: daemon.ApprovalBoundaryPolicy{
			AutoApproveWorkspaceWrites: cfg.Approval.Mode == "boundary" && cfg.Approval.AutoApproveWorkspaceWrites,
		},
	})
	if err != nil {
		return err
	}

	if err := srv.Start(ctx); err != nil {
		return err
	}

	slog.Info("skeind listening",
		"home", snap.HomeDir,
		"addr", srv.LoopbackAddr(),
		"ws_url", srv.LoopbackWSURL(),
		"wss_url", srv.WSSURL(),
		"updates_dir", srv.UpdatesDir(),
		"updates_url", srv.UpdatesURL(),
		"relay_auto_bind", relayAutoBind,
		"direct_apns", srv.DirectAPNSConfigured(),
		"version", daemonVersion,
		"schema", protocol.SchemaVersion,
		"zero_telemetry", true,
	)

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case <-srv.Done():
		<-srv.ShutdownDone()
		return nil
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func resolveUpdatesDir(flagDir, envDir, cfgDir, homeDir string) string {
	for _, candidate := range []string{flagDir, envDir, cfgDir} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return filepath.Clean(trimmed)
		}
	}
	if home := strings.TrimSpace(homeDir); home != "" {
		return filepath.Join(filepath.Clean(home), "updates")
	}
	return "updates"
}

func resolveUpdatesURL(flagURL, envURL, cfgURL string) (string, bool) {
	if trimmed := strings.TrimSpace(flagURL); trimmed != "" {
		if norm, err := protocol.NormalizeUpdatesURL(trimmed); err == nil {
			return norm, true
		}
		slog.Warn("ignoring invalid -updates-url flag", "updates_url", trimmed)
	}
	if trimmed := strings.TrimSpace(envURL); trimmed != "" {
		if norm, err := protocol.NormalizeUpdatesURL(trimmed); err == nil {
			return norm, true
		}
		slog.Warn("ignoring invalid SKEIN_UPDATES_URL env", "updates_url", trimmed)
	}
	if trimmed := strings.TrimSpace(cfgURL); trimmed != "" {
		if norm, err := protocol.NormalizeUpdatesURL(trimmed); err == nil {
			return norm, false
		}
		slog.Warn("ignoring invalid daemon.updates_url config", "updates_url", trimmed)
	}
	return "", false
}

func envTruthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func hostnameOrFallback() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "localhost"
	}
	return strings.TrimSpace(h)
}

func probeHealthyExistingDaemon(ctx context.Context, homeDir string) (protocol.DaemonEndpointFile, bool) {
	ep, err := config.ReadDaemonEndpoint(homeDir)
	if err != nil {
		return protocol.DaemonEndpointFile{}, false
	}
	addr := strings.TrimSpace(ep.ListenAddr)
	if addr == "" {
		return protocol.DaemonEndpointFile{}, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return protocol.DaemonEndpointFile{}, false
	}
	client := &http.Client{
		Timeout:   1 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		return protocol.DaemonEndpointFile{}, false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return protocol.DaemonEndpointFile{}, false
	}
	return ep, true
}
