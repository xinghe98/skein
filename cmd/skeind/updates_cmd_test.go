package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func writeCLIUpdateFixture(t *testing.T, updatesDir, releaseID, versionName string, versionCode int64, fileName string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(updatesDir, fileName), body, 0o644); err != nil {
		t.Fatalf("WriteFile artifact: %v", err)
	}
	sum := sha256.Sum256(body)
	manifest := protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				Channel:     protocol.UpdateChannelRelease,
				ReleaseID:   releaseID,
				VersionName: versionName,
				VersionCode: versionCode,
				FileName:    fileName,
				SizeBytes:   int64(len(body)),
				SHA256:      hex.EncodeToString(sum[:]),
			},
		},
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(updatesDir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

func TestSkeindUpdatesCLIRefreshAndStatusAgainstDaemon(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "skein-home")
	updatesDir := filepath.Join(homeDir, "custom-updates")

	writeCLIUpdateFixture(t, updatesDir, "android-cli-1", "0.1.0", 10, "skein-cli-1.apk", []byte("apk-cli-v1"))

	srv, err := daemon.NewServer(context.Background(), daemon.Config{
		HomeDir:            homeDir,
		HostID:             "local",
		HostName:           "cli-test-host",
		DaemonVersion:      daemonVersion,
		LoopbackListen:     "127.0.0.1:0",
		UpdatesDir:         updatesDir,
		WriteEndpoint:      true,
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	// Connect an admin listener to verify `skeind updates refresh` broadcasts `app.update_available`.
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dialCancel()
	stream, err := transport.NewLocalDialer().Dial(dialCtx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       srv.LocalToken(),
	})
	if err != nil {
		t.Fatalf("dial listener: %v", err)
	}
	pushedCh := make(chan protocol.AppUpdateAvailablePayload, 4)
	rpcListener := client.NewRPCConn(stream, func(method string, params json.RawMessage) {
		if method != protocol.NotifyAppUpdateAvailable {
			return
		}
		var payload protocol.AppUpdateAvailablePayload
		if json.Unmarshal(params, &payload) == nil {
			pushedCh <- payload
		}
	}, nil)
	defer func() { _ = rpcListener.Close() }()

	var hs protocol.AuthHandshakeResponse
	if err := rpcListener.Call(dialCtx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         srv.LocalToken(),
		ClientName:    "cli-test-listener",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs); err != nil {
		t.Fatalf("listener auth.handshake: %v", err)
	}

	// 1. `skeind updates status -home <dir> -json`
	var stdout, stderr bytes.Buffer
	code := runUpdatesCLIWithIO(context.Background(), []string{"status", "-home", homeDir, "-json"}, &stdout, &stderr, nil)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("updates status -json failed: code=%d stderr=%q", code, stderr.String())
	}
	var statusRes protocol.AppUpdateCheckResult
	if err := json.Unmarshal(stdout.Bytes(), &statusRes); err != nil {
		t.Fatalf("decode status JSON: %v (out=%q)", err, stdout.String())
	}
	if !statusRes.Available || len(statusRes.Releases) != 1 || statusRes.Releases[0].ReleaseID != "android-cli-1" {
		t.Fatalf("unexpected status result: %+v", statusRes)
	}

	// 2. `skeind updates status -home <dir> -target android` (human-readable)
	stdout.Reset()
	stderr.Reset()
	code = runUpdatesCLIWithIO(context.Background(), []string{"status", "-home", homeDir, "-target", "android"}, &stdout, &stderr, nil)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("updates status text failed: code=%d stderr=%q", code, stderr.String())
	}
	outText := stdout.String()
	if !strings.Contains(outText, "android-cli-1") || !strings.Contains(outText, "v0.1.0") {
		t.Fatalf("unexpected status text output: %q", outText)
	}

	// 3. Publish v2 on disk and trigger `skeind updates refresh` via SKEIN_HOME env fallback.
	writeCLIUpdateFixture(t, updatesDir, "android-cli-2", "0.2.0", 20, "skein-cli-2.apk", []byte("apk-cli-v2-payload"))
	stdout.Reset()
	stderr.Reset()
	code = runUpdatesCLIWithIO(context.Background(), []string{"refresh", "-json"}, &stdout, &stderr, func(k string) (string, bool) {
		if k == "SKEIN_HOME" {
			return homeDir, true
		}
		return "", false
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("updates refresh -json failed: code=%d stderr=%q", code, stderr.String())
	}
	var refreshRes protocol.AppUpdateCheckResult
	if err := json.Unmarshal(stdout.Bytes(), &refreshRes); err != nil {
		t.Fatalf("decode refresh JSON: %v (out=%q)", err, stdout.String())
	}
	if !refreshRes.Available || len(refreshRes.Releases) != 1 || refreshRes.Releases[0].ReleaseID != "android-cli-2" {
		t.Fatalf("unexpected refresh result: %+v", refreshRes)
	}

	select {
	case pushed := <-pushedCh:
		if len(pushed.Releases) != 1 || pushed.Releases[0].ReleaseID != "android-cli-2" {
			t.Fatalf("unexpected broadcast payload from refresh CLI: %+v", pushed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for app.update_available broadcast after skeind updates refresh")
	}
}

func TestSkeindUpdatesCLIUnreachableDaemonAndUsageErrors(t *testing.T) {
	// Missing daemon.json must return non-zero without initializing SKEIN_HOME.
	unusedHome := filepath.Join(t.TempDir(), "unused-home")
	var stdout, stderr bytes.Buffer
	code := runUpdatesCLIWithIO(context.Background(), []string{"status", "-home", unusedHome}, &stdout, &stderr, nil)
	if code == 0 {
		t.Fatalf("expected non-zero exit when daemon is unreachable, got 0 (stdout=%q)", stdout.String())
	}
	if stderr.Len() == 0 {
		t.Fatal("expected clear error message on stderr")
	}
	if _, err := os.Stat(filepath.Join(unusedHome, "state.db")); !os.IsNotExist(err) {
		t.Fatalf("skeind updates must not create state.db, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(unusedHome, config.DaemonEndpointFileName)); !os.IsNotExist(err) {
		t.Fatalf("skeind updates must not create daemon.json, stat err=%v", err)
	}

	// Unknown subcommand returns exit code 2.
	stdout.Reset()
	stderr.Reset()
	code = runUpdatesCLIWithIO(context.Background(), []string{"bogus"}, &stdout, &stderr, nil)
	if code != 2 {
		t.Fatalf("expected exit code 2 for unknown subcommand, got %d", code)
	}

	// Help returns exit code 0.
	stdout.Reset()
	stderr.Reset()
	code = runUpdatesCLIWithIO(context.Background(), []string{"--help"}, &stdout, &stderr, nil)
	if code != 0 || !strings.Contains(stdout.String(), "skeind updates refresh") {
		t.Fatalf("unexpected help output: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestResolveUpdatesDirPriority(t *testing.T) {
	home := filepath.Join("C:", "skein-home")
	if got := resolveUpdatesDir("/flag/dir", "/env/dir", "/cfg/dir", home); got != filepath.Clean("/flag/dir") {
		t.Fatalf("flag must take highest priority, got %q", got)
	}
	if got := resolveUpdatesDir("", "/env/dir", "/cfg/dir", home); got != filepath.Clean("/env/dir") {
		t.Fatalf("env must override config, got %q", got)
	}
	if got := resolveUpdatesDir("", "", "/cfg/dir", home); got != filepath.Clean("/cfg/dir") {
		t.Fatalf("config must override default, got %q", got)
	}
	if got := resolveUpdatesDir("", "", "", home); got != filepath.Join(filepath.Clean(home), "updates") {
		t.Fatalf("default updates dir mismatch: got %q", got)
	}
}
