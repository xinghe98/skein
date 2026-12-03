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
	"io"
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

const relayVersion = "0.1.0-wave2"

type relayServer struct {
	hub  *relay.Hub
	ln   net.Listener
	srv  *http.Server
	done chan error
}

func main() {
	var (
		listenAddr  = flag.String("listen", "127.0.0.1:0", "TCP/TLS listen address for blind E2EE relay")
		maxRoutes   = flag.Int("max-routes", 1024, "maximum concurrent blind-forwarded routes in memory")
		showVersion = flag.Bool("version", false, "print skein-relay version and exit")
	)
	flag.Parse()

	if *showVersion {
		writeVersion(os.Stdout)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *listenAddr, *maxRoutes); err != nil {
		slog.Error("skein-relay exited with error", "err", err)
		os.Exit(1)
	}
}

func writeVersion(w io.Writer) {
	_, _ = fmt.Fprintf(w, "skein-relay %s (schema %s, e2ee-blind-relay, zero-telemetry)\n", relayVersion, protocol.SchemaVersion)
}

func newRelayMux(hub *relay.Hub) *http.ServeMux {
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

	wsHandler := relay.NewWSHandler(hub)
	mux.Handle("/v1/route", wsHandler)
	mux.Handle("/ws", wsHandler)
	return mux
}

func startRelayServer(listenAddr string, maxRoutes int) (*relayServer, error) {
	hub := relay.NewHub(maxRoutes)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", listenAddr, err)
	}

	srv := &http.Server{
		Handler:           newRelayMux(hub),
		ReadHeaderTimeout: 5 * time.Second,
	}

	done := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			done <- serveErr
			return
		}
		done <- nil
	}()

	return &relayServer{
		hub:  hub,
		ln:   ln,
		srv:  srv,
		done: done,
	}, nil
}

func (rs *relayServer) Addr() string {
	return rs.ln.Addr().String()
}

func (rs *relayServer) Shutdown(ctx context.Context) error {
	err := rs.srv.Shutdown(ctx)
	serveErr := <-rs.done
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return serveErr
}

func run(ctx context.Context, listenAddr string, maxRoutes int) error {
	rs, err := startRelayServer(listenAddr, maxRoutes)
	if err != nil {
		return err
	}

	slog.Info("skein-relay listening",
		"addr", rs.Addr(),
		"version", relayVersion,
		"zero_telemetry", true,
	)

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return rs.Shutdown(shutdownCtx)
	case serveErr := <-rs.done:
		return serveErr
	}
}
