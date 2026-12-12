// Package client implements the UI-independent multi-host JSON-RPC 2.0 client pool,
// local skeind auto-discovery/spawn, direct WSS -> E2EE Relay fallback with strict
// certificate/identity security gates, gapless after_seq catch-up, optimistic
// client_msg_id reconciliation, reactive state projection, and PTY stream bridging.
//
// Invariant: Zero dependency on github.com/egoist/mygo or any GUI framework.
package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	healthzProbeTimeout = 1 * time.Second
	daemonSpawnTimeout  = 10 * time.Second
	daemonPollInterval  = 50 * time.Millisecond
)

var loopbackHealthzHTTPClient = &http.Client{
	Timeout: healthzProbeTimeout,
	Transport: &http.Transport{
		Proxy: nil,
	},
}

// ProbeLocalDaemon reads <homeDir>/daemon.json and verifies http://<ListenAddr>/healthz
// responds with 2xx within 1 second without spawning a background process.
func ProbeLocalDaemon(ctx context.Context, homeDir string) (protocol.DaemonEndpointFile, error) {
	var zero protocol.DaemonEndpointFile
	resolvedHome, err := resolveClientHomeDir(homeDir)
	if err != nil {
		return zero, err
	}

	ep, err := config.ReadDaemonEndpoint(resolvedHome)
	if err != nil {
		return zero, err
	}

	healthURL, err := daemonHealthzURL(ep)
	if err != nil {
		return zero, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, healthzProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return zero, fmt.Errorf("client: build healthz request: %w", err)
	}

	resp, err := loopbackHealthzHTTPClient.Do(req)
	if err != nil {
		return zero, fmt.Errorf("client: probe %s: %w", healthURL, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, fmt.Errorf("client: probe %s returned HTTP %d", healthURL, resp.StatusCode)
	}
	return ep, nil
}

// EnsureLocalDaemon probes <homeDir>/daemon.json + /healthz (1s timeout) and returns
// immediately when healthy. Otherwise it spawns skeind in detached background mode
// (`spawnCmd` if non-empty, else sibling skeind/skeind.exe next to os.Executable() or PATH)
// with `-home <homeDir>` and polls daemon.json + /healthz for up to 5 seconds.
func EnsureLocalDaemon(ctx context.Context, homeDir string, spawnCmd []string) (protocol.DaemonEndpointFile, error) {
	return ensureLocalDaemonWithPolicy(ctx, homeDir, true, spawnCmd)
}

func ensureLocalDaemonWithPolicy(ctx context.Context, homeDir string, autoSpawn bool, spawnCmd []string) (protocol.DaemonEndpointFile, error) {
	var zero protocol.DaemonEndpointFile
	resolvedHome, err := resolveClientHomeDir(homeDir)
	if err != nil {
		return zero, err
	}

	if ep, probeErr := ProbeLocalDaemon(ctx, resolvedHome); probeErr == nil {
		return ep, nil
	} else if !autoSpawn {
		return zero, probeErr
	}

	bin, args, err := resolveDaemonSpawnCommand(resolvedHome, spawnCmd)
	if err != nil {
		return zero, err
	}

	cmd := exec.Command(bin, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	configureDetachedProcess(cmd)

	if err := cmd.Start(); err != nil {
		return zero, fmt.Errorf("client: auto-spawn skeind (%s): %w", bin, err)
	}
	// Reap child process asynchronously so no zombie accumulates while client runs,
	// and surface premature exit immediately instead of waiting for the full spawn timeout.
	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	waitCtx, cancel := context.WithTimeout(ctx, daemonSpawnTimeout)
	defer cancel()

	ticker := time.NewTicker(daemonPollInterval)
	defer ticker.Stop()

	var lastErr error
	for {
		if ep, probeErr := ProbeLocalDaemon(waitCtx, resolvedHome); probeErr == nil {
			return ep, nil
		} else {
			lastErr = probeErr
		}

		select {
		case exitErr := <-exitCh:
			// A duplicate-instance guard in skeind may exit 0 if another instance won the race.
			if ep, probeErr := ProbeLocalDaemon(waitCtx, resolvedHome); probeErr == nil {
				return ep, nil
			}
			if exitErr != nil {
				return zero, fmt.Errorf("client: spawned skeind (%s) exited prematurely: %w", bin, exitErr)
			}
			return zero, fmt.Errorf("client: spawned skeind (%s) exited before becoming healthy: %w", bin, lastErr)
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return zero, fmt.Errorf("client: wait for spawned skeind cancelled: %w", ctx.Err())
			}
			return zero, fmt.Errorf("client: spawned skeind did not become healthy within %s: %w", daemonSpawnTimeout, lastErr)
		case <-ticker.C:
		}
	}
}

func resolveClientHomeDir(homeDir string) (string, error) {
	if strings.TrimSpace(homeDir) != "" {
		return filepath.Clean(homeDir), nil
	}
	return config.ResolveHomeDir()
}

func daemonHealthzURL(ep protocol.DaemonEndpointFile) (string, error) {
	addr := strings.TrimSpace(ep.ListenAddr)
	if addr == "" && strings.TrimSpace(ep.WSURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(ep.WSURL)); err == nil && u.Host != "" {
			addr = u.Host
		}
	}
	if addr == "" {
		return "", errors.New("client: daemon.json has empty listen_addr and ws_url")
	}
	if strings.Contains(addr, "://") {
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("client: invalid daemon listen_addr %q", addr)
		}
		scheme := "http"
		if strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, "wss") {
			scheme = "https"
		}
		return scheme + "://" + u.Host + "/healthz", nil
	}
	return "http://" + addr + "/healthz", nil
}

func resolveDaemonSpawnCommand(homeDir string, spawnCmd []string) (string, []string, error) {
	if len(spawnCmd) > 0 {
		bin := strings.TrimSpace(spawnCmd[0])
		if bin == "" {
			return "", nil, errors.New("client: spawnCmd[0] must not be empty")
		}
		args := append([]string(nil), spawnCmd[1:]...)
		if !containsHomeFlag(args) {
			args = append(args, "-home", homeDir)
		}
		return bin, args, nil
	}

	binName := "skeind"
	if runtime.GOOS == "windows" {
		binName = "skeind.exe"
	}

	if exePath, err := os.Executable(); err == nil && exePath != "" {
		if found := locateBundledDaemonBinary(exePath, binName); found != "" {
			return found, []string{"-home", homeDir}, nil
		}
		if resolvedExe, symErr := filepath.EvalSymlinks(exePath); symErr == nil && resolvedExe != "" && resolvedExe != exePath {
			if found := locateBundledDaemonBinary(resolvedExe, binName); found != "" {
				return found, []string{"-home", homeDir}, nil
			}
		}
	}

	lookedUp, err := exec.LookPath(binName)
	if err != nil {
		return "", nil, fmt.Errorf("client: locate %s next to executable or in PATH: %w", binName, err)
	}
	return lookedUp, []string{"-home", homeDir}, nil
}

func locateBundledDaemonBinary(exePath, binName string) string {
	exeDir := filepath.Dir(exePath)
	candidates := []string{
		filepath.Join(exeDir, binName),
	}
	// macOS .app bundles place bundled executables inside Contents/Resources
	// while the main binary lives in Contents/MacOS.
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, filepath.Join(exeDir, "..", "Resources", binName))
	}
	for _, candidate := range candidates {
		clean := filepath.Clean(candidate)
		if info, statErr := os.Stat(clean); statErr == nil && !info.IsDir() {
			return clean
		}
	}
	return ""
}

func containsHomeFlag(args []string) bool {
	for _, arg := range args {
		trimmed := strings.TrimSpace(arg)
		if trimmed == "-home" || trimmed == "--home" ||
			strings.HasPrefix(trimmed, "-home=") || strings.HasPrefix(trimmed, "--home=") {
			return true
		}
	}
	return false
}
