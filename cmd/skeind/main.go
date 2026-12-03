// Command skeind is the headless multi-agent orchestration and event-sourced
// memory daemon for skein.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero telemetry, zero cloud accounts, zero third-party relays.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const daemonVersion = "0.1.0-wave0"

func main() {
	var (
		listenAddr  = flag.String("listen", "127.0.0.1:0", "loopback or WireGuard/Tailscale listen address")
		showVersion = flag.Bool("version", false, "print skeind version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("skeind %s (schema %s, zero-telemetry)\n", daemonVersion, protocol.SchemaVersion)
		return
	}

	// Self-verify Antigravity compliance invariant on startup.
	if err := adapter.ValidateAntigravityArgs(adapter.AntigravityACPArgs()); err != nil {
		slog.Error("antigravity compliance check failed", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *listenAddr); err != nil {
		slog.Error("skeind exited with error", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, listenAddr string) error {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.AuthHandshakeResponse{
			HostID:        "local",
			HostName:      hostnameOrFallback(),
			DaemonVersion: daemonVersion,
			SchemaVersion: protocol.SchemaVersion,
			ZeroTelemetry: true,
		})
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("skeind listening",
		"addr", ln.Addr().String(),
		"version", daemonVersion,
		"schema", protocol.SchemaVersion,
		"zero_telemetry", true,
	)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return <-errCh
	case serveErr := <-errCh:
		return serveErr
	}
}

func hostnameOrFallback() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "localhost"
	}
	return h
}
