package acp

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
	acp "github.com/coder/acp-go-sdk"
)

type stalledACPTransport struct {
	stdinR  *io.PipeReader
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	stdoutW *io.PipeWriter
	stderr  string
	done    chan struct{}
}

func newStalledACPTransport(stderr string) *stalledACPTransport {
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	go func() {
		_, _ = io.Copy(io.Discard, stdinR)
	}()
	return &stalledACPTransport{
		stdinR:  stdinR,
		stdinW:  stdinW,
		stdoutR: stdoutR,
		stdoutW: stdoutW,
		stderr:  stderr,
		done:    make(chan struct{}),
	}
}

func (t *stalledACPTransport) Stdin() io.WriteCloser         { return t.stdinW }
func (t *stalledACPTransport) Stdout() io.ReadCloser         { return t.stdoutR }
func (t *stalledACPTransport) StderrTail(int) string         { return t.stderr }
func (t *stalledACPTransport) Done() <-chan struct{}         { return t.done }
func (t *stalledACPTransport) ExitErr() error                { return nil }
func (t *stalledACPTransport) Close(context.Context) error {
	_ = t.stdinW.Close()
	_ = t.stdinR.Close()
	_ = t.stdoutW.Close()
	_ = t.stdoutR.Close()
	select {
	case <-t.done:
	default:
		close(t.done)
	}
	return nil
}

func TestConvertACPErrorForHarness_IncludesHarnessAndCompactReason(t *testing.T) {
	t.Run("deadline exceeded carries harness and reason", func(t *testing.T) {
		rpcErr := convertACPErrorForHarness(protocol.HarnessDroid, "ACP initialize failed", context.DeadlineExceeded, "")
		if rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
			t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrHarnessUnavailable)
		}
		if got := rpcErr.Args["harness"]; got != "droid" {
			t.Fatalf("Args[harness] = %#v, want %q", got, "droid")
		}
		if got := rpcErr.Args["reason"]; got != "ACP initialize failed: context deadline exceeded" {
			t.Fatalf("Args[reason] = %#v, want %q", got, "ACP initialize failed: context deadline exceeded")
		}
	})

	t.Run("appends last non-empty stderr line and collapses whitespace", func(t *testing.T) {
		stderr := "starting droid\n  \nError:   EPERM:\toperation not permitted  \n\n"
		rpcErr := convertACPErrorForHarness(protocol.HarnessDroid, "ACP initialize failed", io.EOF, stderr)
		if rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
			t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrHarnessUnavailable)
		}
		if got := rpcErr.Args["harness"]; got != "droid" {
			t.Fatalf("Args[harness] = %#v, want %q", got, "droid")
		}
		want := "ACP initialize failed: EOF (Error: EPERM: operation not permitted)"
		if got := rpcErr.Args["reason"]; got != want {
			t.Fatalf("Args[reason] = %#v, want %q", got, want)
		}
		if got := rpcErr.Args["stderr_tail"]; got != stderr {
			t.Fatalf("Args[stderr_tail] = %#v, want original stderr", got)
		}
	})

	t.Run("caps overly long reason to single bounded line", func(t *testing.T) {
		longErr := errors.New(strings.Repeat("x", 400))
		rpcErr := convertACPErrorForHarness(protocol.HarnessOpenCode, "ACP session/new failed", longErr, "")
		reason, _ := rpcErr.Args["reason"].(string)
		if len([]rune(reason)) > 220 {
			t.Fatalf("reason rune length = %d, want <= 220", len([]rune(reason)))
		}
		if !strings.HasSuffix(reason, "...") {
			t.Fatalf("expected truncated reason to end with '...', got %q", reason)
		}
		if strings.ContainsAny(reason, "\r\n") {
			t.Fatalf("expected single-line reason, got %q", reason)
		}
	})
}

func TestDroidStartSession_InitializeTimeoutPopulatesHarnessAndReason(t *testing.T) {
	d := NewDroidDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newStalledACPTransport("waiting for folder access\n"), nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-droid-timeout",
		WorktreePath: t.TempDir(),
	})
	if handle != nil {
		_ = handle.Close()
		t.Fatal("expected nil handle on initialize timeout")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrHarnessUnavailable)
	}
	if got := rpcErr.Args["harness"]; got != string(protocol.HarnessDroid) {
		t.Fatalf("Args[harness] = %#v, want %q", got, protocol.HarnessDroid)
	}
	reason, _ := rpcErr.Args["reason"].(string)
	if !strings.Contains(reason, "ACP initialize failed") || !strings.Contains(reason, "context deadline exceeded") || !strings.Contains(reason, "waiting for folder access") {
		t.Fatalf("unexpected Args[reason] = %q", reason)
	}
}

func TestDroidStartSession_EarlyDisconnectPopulatesHarnessAndReason(t *testing.T) {
	d := NewDroidDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		tr := newStalledACPTransport("Error: missing auth token\n")
		// Close stdout immediately to simulate subprocess dying before answering initialize.
		_ = tr.stdoutW.Close()
		return tr, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-droid-eof",
		WorktreePath: t.TempDir(),
	})
	if handle != nil {
		_ = handle.Close()
		t.Fatal("expected nil handle on early disconnect")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
		t.Fatalf("ErrorCode = %q, want %q (msg=%q)", rpcErr.ErrorCode, protocol.ErrHarnessUnavailable, rpcErr.Message)
	}
	if got := rpcErr.Args["harness"]; got != string(protocol.HarnessDroid) {
		t.Fatalf("Args[harness] = %#v, want %q", got, protocol.HarnessDroid)
	}
	reason, _ := rpcErr.Args["reason"].(string)
	if !strings.Contains(reason, "peer disconnected") || !strings.Contains(reason, "Error: missing auth token") {
		t.Fatalf("unexpected Args[reason] = %q", reason)
	}
}

func TestConvertACPErrorForHarness_UpstreamRequestErrorPreservesDataDetails(t *testing.T) {
	reqErr := acp.NewInternalError(map[string]any{"details": "upstream model gateway refused request"})
	rpcErr := convertACPErrorForHarness(protocol.HarnessDroid, "ACP prompt failed", reqErr, "")
	if rpcErr.ErrorCode != protocol.ErrInternal {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrInternal)
	}
	if !strings.Contains(rpcErr.Message, "upstream model gateway refused request") {
		t.Fatalf("Message = %q, expected upstream data.details to be surfaced", rpcErr.Message)
	}
}
