// Command skein-relay is the optional self-hosted, zero-telemetry E2EE
// blind-forwarding relay server for traversing dual-NAT / cellular networks
// between skeind and desktop/Android/iOS clients.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero telemetry, zero accounts, zero plaintext payload access.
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

	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/pkg/protocol"
)

const relayVersion = "0.1.0-wave0"

func main() {
	var (
		listenAddr  = flag.String("listen", "127.0.0.1:0", "TCP/TLS listen address for blind E2EE relay")
		maxRoutes   = flag.Int("max-routes", 1024, "maximum concurrent blind-forwarded routes in memory")
		showVersion = flag.Bool("version", false, "print skein-relay version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("skein-relay %s (schema %s, e2ee-blind-relay, zero-telemetry)\n", relayVersion, protocol.SchemaVersion)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *listenAddr, *maxRoutes); err != nil {
		slog.Error("skein-relay exited with error", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, listenAddr string, maxRoutes int) error {
	hub := relay.NewHub(maxRoutes)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"service":          "skein-relay",
			"version":          relayVersion,
			"schema_version":   protocol.SchemaVersion,
			"cipher_suite":     protocol.RelayCipherSuiteX25519ChaCha20Poly1305,
			"active_routes":    hub.ActiveRoutes(),
			"e2ee_blind_relay": true,
			"zero_telemetry":   true,
		})
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("skein-relay listening",
		"addr", ln.Addr().String(),
		"version", relayVersion,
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
