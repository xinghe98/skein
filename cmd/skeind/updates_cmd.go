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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	updatesCLIClientName = "skeind-updates-cli"
	updatesCLITimeout    = 15 * time.Second
)

func runUpdatesCLI(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runUpdatesCLIWithIO(ctx, args, os.Stdout, os.Stderr, os.LookupEnv)
}

func runUpdatesCLIWithIO(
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
		writeUpdatesUsage(stdout)
		return 0
	}

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch subcmd {
	case "help", "-h", "--help", "-help":
		writeUpdatesUsage(stdout)
		return 0
	case "refresh", "status":
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown updates subcommand %q (expected refresh or status)\n", args[0])
		writeUpdatesUsage(stderr)
		return 2
	}

	fs := flag.NewFlagSet("skeind updates "+subcmd, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		homeDir string
		target  string
		jsonOut bool
	)
	fs.StringVar(&homeDir, "home", "", "skein state/config directory (defaults to $SKEIN_HOME or ~/.skein)")
	fs.StringVar(&target, "target", "", "optional update target filter (e.g. android, ios)")
	fs.BoolVar(&jsonOut, "json", false, "output result as JSON")

	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}

	resolvedHome, err := resolveUpdatesCLIHomeDir(homeDir, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: resolve skein home directory: %v\n", err)
		return 1
	}

	ep, err := config.ReadDaemonEndpoint(resolvedHome)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to read running skeind endpoint in %q (is skeind running?): %v\n", resolvedHome, err)
		return 1
	}

	wsURL := strings.TrimSpace(ep.WSURL)
	if wsURL == "" && strings.TrimSpace(ep.ListenAddr) != "" {
		wsURL = "ws://" + strings.TrimSpace(ep.ListenAddr) + "/ws"
	}
	if wsURL == "" {
		_, _ = fmt.Fprintf(stderr, "error: daemon endpoint in %q is missing ws_url and listen_addr\n", resolvedHome)
		return 1
	}

	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, updatesCLITimeout)
		defer cancel()
	}

	stream, err := transport.NewLocalDialer().Dial(callCtx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     wsURL,
		Token:       ep.Token,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to connect to skeind at %s: %v\n", wsURL, err)
		return 1
	}

	rpcConn := client.NewRPCConn(stream, nil, nil)
	defer func() { _ = rpcConn.Close() }()

	var hsResp protocol.AuthHandshakeResponse
	if err := rpcConn.Call(callCtx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         ep.Token,
		ClientName:    updatesCLIClientName,
		ClientVersion: daemonVersion,
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: auth.handshake failed: %v\n", err)
		return 1
	}

	normTarget := protocol.NormalizeUpdateTarget(target)
	var res protocol.AppUpdateCheckResult
	switch subcmd {
	case "refresh":
		if err := rpcConn.Call(callCtx, protocol.MethodAppUpdateRefresh, map[string]any{}, &res); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %s failed: %v\n", protocol.MethodAppUpdateRefresh, err)
			return 1
		}
		if normTarget != "" {
			res.Release = nil
			res.Available = false
			for i := range res.Releases {
				if res.Releases[i].Target == normTarget {
					matched := res.Releases[i]
					res.Release = &matched
					res.Available = true
					break
				}
			}
		}
	case "status":
		if err := rpcConn.Call(callCtx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
			Target: normTarget,
		}, &res); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %s failed: %v\n", protocol.MethodAppUpdateCheck, err)
			return 1
		}
	}

	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: encode JSON output: %v\n", err)
			return 1
		}
		return 0
	}

	writeUpdatesStatus(stdout, subcmd, normTarget, res)
	return 0
}

func resolveUpdatesCLIHomeDir(flagHome string, lookupEnv func(string) (string, bool)) (string, error) {
	if trimmed := strings.TrimSpace(flagHome); trimmed != "" {
		return filepath.Clean(trimmed), nil
	}
	if lookupEnv != nil {
		if envHome, ok := lookupEnv("SKEIN_HOME"); ok {
			if trimmed := strings.TrimSpace(envHome); trimmed != "" {
				return filepath.Clean(trimmed), nil
			}
		}
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(userHome, ".skein"), nil
}

func writeUpdatesUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  skeind updates refresh [-home <dir>] [-target <target>] [-json]")
	_, _ = fmt.Fprintln(w, "  skeind updates status  [-home <dir>] [-target <target>] [-json]")
}

func writeUpdatesStatus(w io.Writer, subcmd, target string, res protocol.AppUpdateCheckResult) {
	action := "status"
	if subcmd == "refresh" {
		action = "refreshed"
	}
	if strings.TrimSpace(res.UpdatesURL) != "" {
		_, _ = fmt.Fprintf(w, "updates %s: dir=%s url=%s source=%s releases=%d\n",
			action, res.UpdatesDir, res.UpdatesURL, res.Source, len(res.Releases))
	} else {
		_, _ = fmt.Fprintf(w, "updates %s: dir=%s source=%s releases=%d\n",
			action, res.UpdatesDir, res.Source, len(res.Releases))
	}

	if target != "" {
		if res.Release == nil {
			_, _ = fmt.Fprintf(w, "  target=%s: no release hosted\n", target)
			return
		}
		writeReleaseLine(w, *res.Release)
		return
	}

	if len(res.Releases) == 0 {
		_, _ = fmt.Fprintln(w, "  (no update releases hosted)")
		return
	}
	for _, rel := range res.Releases {
		writeReleaseLine(w, rel)
	}
}

func writeReleaseLine(w io.Writer, rel protocol.AppUpdateRelease) {
	shaShort := rel.SHA256
	if len(shaShort) > 12 {
		shaShort = shaShort[:12]
	}
	if rel.ExternalURL != "" {
		_, _ = fmt.Fprintf(w, "  - %s [%s] v%s (code=%d) id=%s url=%s\n",
			rel.Target, rel.Channel, rel.VersionName, rel.VersionCode, rel.ReleaseID, rel.ExternalURL)
		return
	}
	_, _ = fmt.Fprintf(w, "  - %s [%s] v%s (code=%d) id=%s file=%s size=%d sha256=%s\n",
		rel.Target, rel.Channel, rel.VersionName, rel.VersionCode, rel.ReleaseID, rel.FileName, rel.SizeBytes, shaShort)
}
