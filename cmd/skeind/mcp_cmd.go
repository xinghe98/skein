package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/xinghe98/skein/internal/peermcp"
)

func runMCPPeerCLI(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runMCPPeerCLIWithIO(ctx, args, os.Stdin, os.Stdout, os.Stderr, os.LookupEnv)
}

func runMCPPeerCLIWithIO(
	ctx context.Context,
	args []string,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	lookupEnv func(string) (string, bool),
) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdin == nil {
		stdin = os.Stdin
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

	fs := flag.NewFlagSet("skeind mcp-peer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: skeind mcp-peer")
		_, _ = fmt.Fprintln(stderr, "Run the native stdio MCP JSON-RPC 2.0 server for Skein peer delegation and collaboration.")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected arguments for mcp-peer: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}

	srv := peermcp.NewServer(peermcp.ServerOptions{
		In:        stdin,
		Out:       stdout,
		ErrOut:    stderr,
		LookupEnv: lookupEnv,
	})
	if err := srv.Serve(ctx); err != nil && !errors.Is(err, context.Canceled) {
		_, _ = fmt.Fprintf(stderr, "error: skeind mcp-peer exited: %v\n", err)
		return 1
	}
	return 0
}
