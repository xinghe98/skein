package pty_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter/pty"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPTYInteractiveEchoResizeAndExit(t *testing.T) {
	mgr := pty.NewManager()
	defer func() { _ = mgr.CloseAll() }()

	tmpDir := t.TempDir()
	var cmd string
	if runtime.GOOS == "windows" {
		cmd = "cmd.exe"
	} else {
		cmd = "/bin/sh"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sess, err := mgr.Open(ctx, protocol.PTYOpenParams{
		Cwd:     tmpDir,
		Command: cmd,
		Env: map[string]string{
			"SKEIN_PTY_TOKEN": "conpty_verified_42",
		},
		Cols: 100,
		Rows: 30,
	})
	if err != nil {
		t.Fatalf("mgr.Open: %v", err)
	}
	if !strings.HasPrefix(sess.ID(), "pty_") {
		t.Fatalf("unexpected PTY session ID %q", sess.ID())
	}

	var outMu sync.Mutex
	var outBuf bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, rErr := sess.Read(buf)
			if n > 0 {
				outMu.Lock()
				outBuf.Write(buf[:n])
				outMu.Unlock()
			}
			if rErr != nil {
				return
			}
		}
	}()

	if err := mgr.Resize(sess.ID(), 132, 43); err != nil {
		t.Fatalf("mgr.Resize: %v", err)
	}

	var inputLine string
	if runtime.GOOS == "windows" {
		inputLine = "echo MARK_%SKEIN_PTY_TOKEN%\r\nexit 0\r\n"
	} else {
		inputLine = "echo MARK_${SKEIN_PTY_TOKEN}\nexit 0\n"
	}
	if _, err := sess.Write([]byte(inputLine)); err != nil {
		t.Fatalf("sess.Write: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	matched := false
	for time.Now().Before(deadline) {
		outMu.Lock()
		text := outBuf.String()
		outMu.Unlock()
		if strings.Contains(text, "MARK_conpty_verified_42") {
			matched = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !matched {
		outMu.Lock()
		dump := outBuf.String()
		outMu.Unlock()
		t.Fatalf("expected echoed marker in PTY output, got:\n%s", dump)
	}

	select {
	case <-sess.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for PTY session exit")
	}

	exitCode, waitErr := sess.Wait()
	if waitErr != nil {
		t.Fatalf("sess.Wait error: %v", waitErr)
	}
	if exitCode != 0 {
		t.Fatalf("exitCode = %d, want 0", exitCode)
	}

	if err := mgr.Close(sess.ID()); err != nil {
		t.Fatalf("mgr.Close: %v", err)
	}
	select {
	case <-readDone:
	case <-time.After(3 * time.Second):
		t.Fatal("reader goroutine did not exit after Close")
	}
}

func TestCloseByPathPrefixReleasesWindowsDirectoryLock(t *testing.T) {
	mgr := pty.NewManager()
	defer func() { _ = mgr.CloseAll() }()

	base := t.TempDir()
	wtTarget := filepath.Join(base, "wt-feature")
	wtTargetSub := filepath.Join(wtTarget, "nested")
	wtSibling := filepath.Join(base, "wt-feature-2") // prefix collision guard

	if err := os.MkdirAll(wtTargetSub, 0o755); err != nil {
		t.Fatalf("MkdirAll target: %v", err)
	}
	if err := os.MkdirAll(wtSibling, 0o755); err != nil {
		t.Fatalf("MkdirAll sibling: %v", err)
	}

	ctx := context.Background()
	// Open default shell (Command == "") inside nested directory of wtTarget.
	sessTarget, err := mgr.Open(ctx, protocol.PTYOpenParams{
		Cwd:  wtTargetSub,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Open target PTY: %v", err)
	}

	sessSibling, err := mgr.Open(ctx, protocol.PTYOpenParams{
		Cwd:  wtSibling,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Open sibling PTY: %v", err)
	}

	// Drain outputs in background so ConPTY buffers never stall, and wait for shells
	// to emit initial ConPTY output (proving initialization completed under load).
	readyCh := make(chan struct{}, 2)
	for _, s := range []pty.Session{sessTarget, sessSibling} {
		go func(ps pty.Session) {
			signaled := false
			buf := make([]byte, 2048)
			for {
				n, rErr := ps.Read(buf)
				if n > 0 && !signaled {
					signaled = true
					readyCh <- struct{}{}
				}
				if rErr != nil {
					if !signaled {
						readyCh <- struct{}{}
					}
					return
				}
			}
		}(s)
	}

	readyDeadline := time.After(5 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case <-readyCh:
		case <-readyDeadline:
		}
	}
	time.Sleep(100 * time.Millisecond)

	if err := mgr.CloseByPathPrefix(wtTarget); err != nil {
		t.Fatalf("CloseByPathPrefix: %v", err)
	}

	if _, ok := mgr.Get(sessTarget.ID()); ok {
		t.Fatal("expected target PTY session to be removed after CloseByPathPrefix")
	}
	if _, ok := mgr.Get(sessSibling.ID()); !ok {
		t.Fatal("expected sibling PTY session (wt-feature-2) to remain active")
	}

	// Critical Windows ConPTY invariant: directory must be immediately removable with zero sharing violations.
	if err := os.RemoveAll(wtTarget); err != nil {
		t.Fatalf("os.RemoveAll(%q) failed after CloseByPathPrefix (handle leak): %v", wtTarget, err)
	}
}

func TestPTYAntigravityPrintGuard(t *testing.T) {
	mgr := pty.NewManager()
	defer func() { _ = mgr.CloseAll() }()

	_, err := mgr.Open(context.Background(), protocol.PTYOpenParams{
		Cwd:     t.TempDir(),
		Command: "agy.exe",
		Args:    []string{"--print", "hello"},
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
		t.Fatalf("expected ErrAntigravityPrintBlocked, got %v", err)
	}
}
