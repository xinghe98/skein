package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/qrcode"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	pairCLIClientName = "skeind-pair-cli"
	pairCLITimeout    = 15 * time.Second
)

func runPairCLI(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runPairCLIWithIO(ctx, args, os.Stdout, os.Stderr, os.LookupEnv)
}

func runPairCLIWithIO(
	ctx context.Context,
	args []string,
	stdout io.Writer,
	stderr io.Writer,
	lookupEnv func(string) (string, bool),
) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}

	if len(args) == 0 {
		writePairUsage(stdout)
		return 0
	}

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch subcmd {
	case "help", "-h", "--help", "-help":
		writePairUsage(stdout)
		return 0
	case "invite", "list", "revoke":
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown pair subcommand %q (expected invite, list, or revoke)\n", args[0])
		writePairUsage(stderr)
		return 2
	}

	fs := flag.NewFlagSet("skeind pair "+subcmd, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		homeDir     string
		wssOverride string
		clientID    string
		jsonOut     bool
		noQR        bool
		lightBG     bool
	)
	fs.StringVar(&homeDir, "home", "", "skein state/config directory (defaults to $SKEIN_HOME or ~/.skein)")
	fs.BoolVar(&jsonOut, "json", false, "output result as JSON")
	switch subcmd {
	case "invite":
		fs.StringVar(&wssOverride, "wss-url", "", "optional wss:// URL override encoded into the pairing bundle and QR code")
		fs.BoolVar(&noQR, "no-qr", false, "skip terminal QR code rendering")
		fs.BoolVar(&lightBG, "light", false, "render QR code for light-background terminals (default optimizes for dark SSH terminals)")
	case "revoke":
		fs.StringVar(&clientID, "id", "", "paired client ID to revoke")
	}

	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if subcmd == "revoke" {
		if strings.TrimSpace(clientID) == "" && fs.NArg() == 1 {
			clientID = strings.TrimSpace(fs.Arg(0))
		} else if fs.NArg() > 0 {
			_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %s\n", strings.Join(fs.Args(), " "))
			return 2
		}
		if strings.TrimSpace(clientID) == "" {
			_, _ = fmt.Fprintln(stderr, "error: -id <client_id> is required for `skeind pair revoke`")
			return 2
		}
	} else if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}

	resolvedHome, err := resolveUpdatesCLIHomeDir(homeDir, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: resolve skein home directory: %v\n", err)
		return 1
	}

	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, pairCLITimeout)
		defer cancel()
	}

	rpcConn, err := dialLocalDaemonRPC(callCtx, resolvedHome, pairCLIClientName)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer func() { _ = rpcConn.Close() }()

	switch subcmd {
	case "invite":
		var bundle protocol.PairingBundle
		if err := rpcConn.Call(callCtx, daemon.MethodAuthPairInvite, map[string]any{}, &bundle); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %s failed: %v\n", daemon.MethodAuthPairInvite, err)
			return 1
		}
		if override := strings.TrimSpace(wssOverride); override != "" {
			bundle.WSSURL = override
		}
		transferBundle := bundle
		transferBundle.WSSCandidates = nil

		if jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(transferBundle); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: encode JSON output: %v\n", err)
				return 1
			}
			return 0
		}

		writePairInviteOutput(stdout, stderr, bundle, transferBundle, !noQR, !lightBG)
		return 0

	case "list":
		var clients []pairmodel.PairedClient
		if err := rpcConn.Call(callCtx, daemon.MethodAuthPairedList, map[string]any{}, &clients); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %s failed: %v\n", daemon.MethodAuthPairedList, err)
			return 1
		}
		if clients == nil {
			clients = []pairmodel.PairedClient{}
		}
		if jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(clients); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: encode JSON output: %v\n", err)
				return 1
			}
			return 0
		}
		writePairedClientsOutput(stdout, clients)
		return 0

	case "revoke":
		var res map[string]bool
		if err := rpcConn.Call(callCtx, daemon.MethodAuthPairedRevoke, daemon.PairedRevokeParams{
			ClientID: strings.TrimSpace(clientID),
		}, &res); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %s failed: %v\n", daemon.MethodAuthPairedRevoke, err)
			return 1
		}
		if jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(map[string]any{
				"ok":        res["ok"],
				"client_id": strings.TrimSpace(clientID),
			}); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: encode JSON output: %v\n", err)
				return 1
			}
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "revoked paired client: %s\n", strings.TrimSpace(clientID))
		return 0
	}

	return 0
}

func dialLocalDaemonRPC(ctx context.Context, homeDir, clientName string) (*client.RPCConn, error) {
	ep, err := config.ReadDaemonEndpoint(homeDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read running skeind endpoint in %q (is skeind running?): %w", homeDir, err)
	}

	wsURL := strings.TrimSpace(ep.WSURL)
	if wsURL == "" && strings.TrimSpace(ep.ListenAddr) != "" {
		wsURL = "ws://" + strings.TrimSpace(ep.ListenAddr) + "/ws"
	}
	if wsURL == "" {
		return nil, fmt.Errorf("daemon endpoint in %q is missing ws_url and listen_addr", homeDir)
	}

	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     wsURL,
		Token:       ep.Token,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to skeind at %s: %w", wsURL, err)
	}

	rpcConn := client.NewRPCConn(stream, nil, nil)
	var hsResp protocol.AuthHandshakeResponse
	if err := rpcConn.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         ep.Token,
		ClientName:    clientName,
		ClientVersion: daemonVersion,
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		_ = rpcConn.Close()
		return nil, fmt.Errorf("auth.handshake failed: %w", err)
	}
	return rpcConn, nil
}

func writePairUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  skeind pair invite [-home <dir>] [-wss-url <url>] [-no-qr] [-light] [-json]")
	_, _ = fmt.Fprintln(w, "  skeind pair list   [-home <dir>] [-json]")
	_, _ = fmt.Fprintln(w, "  skeind pair revoke -id <client_id> [-home <dir>] [-json]")
}

func writePairInviteOutput(w, errOut io.Writer, rawBundle, transferBundle protocol.PairingBundle, showQR, inverted bool) {
	ttlSec := int(time.Until(rawBundle.ExpiresAt).Seconds())
	if ttlSec < 0 {
		ttlSec = 0
	}

	_, _ = fmt.Fprintf(w, "Skein Pairing Invite (%s)\n", rawBundle.HostName)
	_, _ = fmt.Fprintf(w, "  Code:        %s\n", rawBundle.OneTimeCode)
	_, _ = fmt.Fprintf(w, "  Expires At:  %s (~%ds remaining)\n", rawBundle.ExpiresAt.UTC().Format(time.RFC3339), ttlSec)
	if rawBundle.WSSURL != "" {
		_, _ = fmt.Fprintf(w, "  WSS URL:     %s\n", rawBundle.WSSURL)
	}
	if rawBundle.CertFingerprintSHA256 != "" {
		_, _ = fmt.Fprintf(w, "  Cert Pin:    %s\n", rawBundle.CertFingerprintSHA256)
	}
	if rawBundle.Relay != nil && rawBundle.Relay.RelayURL != "" {
		_, _ = fmt.Fprintf(w, "  E2EE Relay:  %s (route=%s)\n", rawBundle.Relay.RelayURL, rawBundle.Relay.RouteID)
	}
	if len(rawBundle.WSSCandidates) > 1 {
		_, _ = fmt.Fprintf(w, "  WSS Options: %s\n", strings.Join(rawBundle.WSSCandidates, ", "))
		_, _ = fmt.Fprintln(w, "               (use `skeind pair invite -wss-url <url>` to pick a different address)")
	}

	compactJSON, err := json.Marshal(transferBundle)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "warning: failed to encode pairing bundle JSON: %v\n", err)
		return
	}

	_, _ = fmt.Fprintln(w, "")
	_, _ = fmt.Fprintln(w, "PairingBundle JSON (paste into Desktop/Mobile Remote Hosts):")
	_, _ = fmt.Fprintln(w, string(compactJSON))

	if showQR {
		matrix, qrErr := qrcode.Encode(compactJSON)
		if qrErr != nil {
			_, _ = fmt.Fprintf(errOut, "warning: failed to encode terminal QR code: %v\n", qrErr)
			return
		}
		_, _ = fmt.Fprintln(w, "")
		_, _ = fmt.Fprintln(w, "Scan QR code with Skein Mobile:")
		_, _ = fmt.Fprint(w, matrix.RenderTerminal(2, inverted))
	}
}

func writePairedClientsOutput(w io.Writer, clients []pairmodel.PairedClient) {
	if len(clients) == 0 {
		_, _ = fmt.Fprintln(w, "paired clients: 0")
		return
	}
	_, _ = fmt.Fprintf(w, "paired clients: %d\n", len(clients))
	for _, c := range clients {
		status := "active"
		if c.Revoked {
			status = "revoked"
		}
		lastSeen := "-"
		if !c.LastSeenAt.IsZero() {
			lastSeen = c.LastSeenAt.UTC().Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(w, "  - %s  name=%q platform=%s status=%s issued=%s last_seen=%s\n",
			c.ID, c.ClientName, c.ClientPlatform, status, c.IssuedAt.UTC().Format(time.RFC3339), lastSeen)
	}
}
