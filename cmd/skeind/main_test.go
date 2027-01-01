package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSkeindZeroMyGoDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/cmd/skeind")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "github.com/egoist/mygo") {
			t.Fatalf("architecture boundary violation: cmd/skeind must not depend on mygo, found %q", pkg)
		}
	}
}

func TestSkeindFlagsAndVersion(t *testing.T) {
	var errBuf bytes.Buffer
	opts, err := parseFlags([]string{
		"-home", "/tmp/skein-home",
		"-listen", "127.0.0.1:18971",
		"-wss-listen", "127.0.0.1:18972",
		"-wss-public-url", "wss://home.example.com:49280/ws",
		"-relay-url", "https://relay.example.net",
		"-relay-key", "reg-secret-123",
		"-updates-dir", "/tmp/skein-updates",
		"-apns-key-path", "/tmp/AuthKey_TEST123456.p8",
		"-apns-key-id", "TEST123456",
		"-apns-team-id", "TEAM987654",
		"-apns-topic", "io.github.xinghe98.skein",
		"-version",
	}, &errBuf)
	if err != nil {
		t.Fatalf("parseFlags failed: %v (%s)", err, errBuf.String())
	}
	if opts.HomeDir != "/tmp/skein-home" ||
		opts.ListenAddr != "127.0.0.1:18971" ||
		opts.WSSListen != "127.0.0.1:18972" ||
		opts.WSSPublicURL != "wss://home.example.com:49280/ws" ||
		opts.RelayURL != "https://relay.example.net" ||
		opts.RelayKey != "reg-secret-123" ||
		opts.UpdatesDir != "/tmp/skein-updates" ||
		opts.APNSKeyPath != "/tmp/AuthKey_TEST123456.p8" ||
		opts.APNSKeyID != "TEST123456" ||
		opts.APNSTeamID != "TEAM987654" ||
		opts.APNSTopic != "io.github.xinghe98.skein" ||
		!opts.ShowVersion {
		t.Fatalf("unexpected parsed options: %+v", opts)
	}

	var out bytes.Buffer
	writeVersion(&out)
	banner := out.String()
	if !strings.Contains(banner, "skeind "+daemonVersion) ||
		!strings.Contains(banner, protocol.SchemaVersion) ||
		!strings.Contains(banner, "zero-telemetry") {
		t.Fatalf("unexpected version banner: %q", banner)
	}
}

func TestSkeindBuiltinDrivers(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Harnesses = map[string]config.HarnessConfig{
		"opencode": {Binary: "/opt/bin/opencode"},
		"agy":      {Binary: "/opt/bin/agy"},
		"droid":    {Binary: "/opt/bin/droid"},
		"codex":    {Binary: "/opt/bin/codex"},
		"omp":      {Binary: "/opt/bin/omp"},
	}

	drivers := builtinDrivers(cfg)
	if len(drivers) != 5 {
		t.Fatalf("expected 5 builtin drivers, got %d", len(drivers))
	}

	seen := make(map[protocol.HarnessKind]bool, 5)
	for _, d := range drivers {
		seen[d.Kind()] = true
	}
	for _, want := range []protocol.HarnessKind{
		protocol.HarnessOpenCode,
		protocol.HarnessAntigravity,
		protocol.HarnessDroid,
		protocol.HarnessCodex,
		protocol.HarnessOMP,
	} {
		if !seen[want] {
			t.Fatalf("missing builtin driver %q in %+v", want, seen)
		}
	}

	overrides := binaryOverrides(cfg)
	if overrides["agy"] != "/opt/bin/agy" || overrides["droid"] != "/opt/bin/droid" || overrides["codex"] != "/opt/bin/codex" {
		t.Fatalf("unexpected binaryOverrides: %+v", overrides)
	}

	// Verify [harnesses.factory] acts as fallback alias for droid.
	factoryCfg := config.DefaultConfig()
	factoryCfg.Harnesses = map[string]config.HarnessConfig{
		"factory": {Binary: "/custom/factory/droid"},
	}
	factoryOverrides := binaryOverrides(factoryCfg)
	if factoryOverrides["droid"] != "/custom/factory/droid" {
		t.Fatalf("expected [harnesses.factory] fallback override for droid, got %+v", factoryOverrides)
	}
}

func TestSkeindRunWritesEndpointAndServesHealthz(t *testing.T) {
	home := filepath.Join(t.TempDir(), "skein-home")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runOptions{
			HomeDir:    home,
			ListenAddr: "127.0.0.1:0",
		})
	}()

	endpointPath := filepath.Join(home, config.DaemonEndpointFileName)
	var ep protocol.DaemonEndpointFile
	deadline := time.Now().Add(5 * time.Second)
	for {
		var readErr error
		ep, readErr = config.ReadDaemonEndpoint(home)
		if readErr == nil {
			break
		}
		select {
		case runErr := <-errCh:
			t.Fatalf("run exited prematurely: %v", runErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q: last err=%v", endpointPath, readErr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if ep.PID != os.Getpid() || ep.ListenAddr == "" || ep.WSURL != "ws://"+ep.ListenAddr+"/ws" || len(ep.Token) < 32 {
		t.Fatalf("unexpected daemon.json payload: %+v", ep)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(endpointPath)
		if err != nil {
			t.Fatalf("stat daemon.json: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("daemon.json perm = %#o, want 0600", perm)
		}
	}

	resp, err := http.Get("http://" + ep.ListenAddr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var health protocol.AuthHandshakeResponse
	decErr := json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if decErr != nil {
		t.Fatalf("decode /healthz: %v", decErr)
	}
	if resp.StatusCode != http.StatusOK || !health.ZeroTelemetry || health.DaemonVersion != daemonVersion || health.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("unexpected /healthz response: status=%d body=%+v", resp.StatusCode, health)
	}

	// Verify loopback WebSocket RPC endpoint is live and authenticated with daemon.json token.
	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     ep.WSURL,
		Token:       ep.Token,
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial: %v", err)
	}
	_ = stream.Close()

	// Graceful shutdown must exit cleanly and remove daemon.json.
	cancel()
	select {
	case runErr := <-errCh:
		if runErr != nil {
			t.Fatalf("run returned error on shutdown: %v", runErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for skeind shutdown")
	}

	if _, statErr := os.Stat(endpointPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected daemon.json to be removed on shutdown, stat err=%v", statErr)
	}
}

func TestSkeindReusesExistingHealthyDaemonAndPreservesEndpoint(t *testing.T) {
	home := filepath.Join(t.TempDir(), "skein-home")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runOptions{
			HomeDir:    home,
			ListenAddr: "127.0.0.1:0",
		})
	}()

	var ep protocol.DaemonEndpointFile
	deadline := time.Now().Add(5 * time.Second)
	for {
		var readErr error
		ep, readErr = config.ReadDaemonEndpoint(home)
		if readErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for primary daemon endpoint: %v", readErr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A second skeind run targeting the same homeDir must detect the healthy daemon
	// and exit cleanly without overwriting or deleting daemon.json.
	secondCtx, secondCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer secondCancel()
	if err := run(secondCtx, runOptions{
		HomeDir:    home,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("second run returned unexpected error: %v", err)
	}

	epAfter, err := config.ReadDaemonEndpoint(home)
	if err != nil {
		t.Fatalf("primary daemon.json should remain intact: %v", err)
	}
	if epAfter.ListenAddr != ep.ListenAddr || epAfter.Token != ep.Token {
		t.Fatalf("primary daemon.json was modified: got %+v, want %+v", epAfter, ep)
	}

	cancel()
	if runErr := <-errCh; runErr != nil {
		t.Fatalf("primary run shutdown error: %v", runErr)
	}
}
