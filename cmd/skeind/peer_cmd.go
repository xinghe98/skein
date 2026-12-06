package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/xinghe98/skein/internal/peercli"
)

func runPeerCLI(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runPeerCLIWithIO(ctx, args, os.Stdout, os.Stderr, os.LookupEnv)
}

func runPeerCLIWithIO(
	ctx context.Context,
	args []string,
	stdout io.Writer,
	stderr io.Writer,
	lookupEnv func(string) (string, bool),
) int {
	return peercli.Run(ctx, args, peercli.RunOptions{
		Stdout:    stdout,
		Stderr:    stderr,
		LookupEnv: lookupEnv,
	})
}
