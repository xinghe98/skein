// Package pty implements a zero-CGo, cross-platform pseudo-terminal manager
// supporting Windows 10/11 ConPTY, Linux /dev/ptmx, and macOS /dev/ptmx.
//
// Hard Invariants:
//   - Zero CGo (`CGO_ENABLED=0`) across windows, darwin, and linux.
//   - Zero dependency on github.com/egoist/mygo or any GUI package.
//   - Antigravity compliance: `-p` / `--print` is strictly blocked even in PTY commands.
package pty

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultCols uint16 = 80
	defaultRows uint16 = 24
)

// Session represents a live cross-platform pseudo-terminal session.
type Session interface {
	io.ReadWriteCloser
	ID() string
	Cwd() string
	Resize(cols, rows uint16) error
	Wait() (int, error)
	Done() <-chan struct{}
}

// Manager tracks active PTY sessions and supports targeted path-prefix teardown
// prior to Git worktree removal (critical for releasing Windows ConPTY directory locks).
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]Session
}

// NewManager creates an empty PTY session Manager.
func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]Session),
	}
}

// Open spawns a new pseudo-terminal session configured by params.
func (m *Manager) Open(ctx context.Context, params protocol.PTYOpenParams) (Session, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := validatePTYCommandCompliance(params.Command, params.Args); err != nil {
		return nil, err
	}

	cwd, err := resolvePTYWorkingDir(params.Cwd)
	if err != nil {
		return nil, err
	}
	params.Cwd = cwd
	if params.Cols == 0 {
		params.Cols = defaultCols
	}
	if params.Rows == 0 {
		params.Rows = defaultRows
	}

	id, err := generatePTYID()
	if err != nil {
		return nil, err
	}

	sess, err := openPlatformPTY(id, params)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	return sess, nil
}

// Get looks up an active or recently exited PTY session by ID.
func (m *Manager) Get(id string) (Session, bool) {
	m.mu.RLock()
	sess, ok := m.sessions[id]
	m.mu.RUnlock()
	return sess, ok
}

// Resize updates the terminal window size of an active PTY session.
func (m *Manager) Resize(id string, cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"pty cols and rows must be greater than zero",
			map[string]any{"pty_id": id, "cols": cols, "rows": rows},
		)
	}
	sess, ok := m.Get(id)
	if !ok {
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"pty session not found",
			map[string]any{"pty_id": id},
		)
	}
	return sess.Resize(cols, rows)
}

// Close terminates and removes a PTY session by ID.
func (m *Manager) Close(id string) error {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()

	if !ok {
		return nil
	}
	return sess.Close()
}

// CloseByPathPrefix closes all PTY sessions whose working directory equals or is
// nested inside dirPath, waiting for child handles to release directory locks.
func (m *Manager) CloseByPathPrefix(dirPath string) error {
	trimmed := strings.TrimSpace(dirPath)
	if trimmed == "" {
		return nil
	}
	targetNorm := canonicalComparePath(trimmed)

	m.mu.Lock()
	var matched []Session
	for id, sess := range m.sessions {
		if isPathWithin(canonicalComparePath(sess.Cwd()), targetNorm) {
			matched = append(matched, sess)
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()

	var errs []error
	for _, sess := range matched {
		if err := sess.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CloseAll terminates and removes all managed PTY sessions.
func (m *Manager) CloseAll() error {
	m.mu.Lock()
	all := make([]Session, 0, len(m.sessions))
	for id, sess := range m.sessions {
		all = append(all, sess)
		delete(m.sessions, id)
	}
	m.mu.Unlock()

	var errs []error
	for _, sess := range all {
		if err := sess.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func validatePTYCommandCompliance(command string, args []string) error {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
	base = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".cmd"), ".bat")
	if base != "agy" {
		return nil
	}
	for _, raw := range args {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "-p" || trimmed == "--print" ||
			strings.HasPrefix(trimmed, "-p=") || strings.HasPrefix(trimmed, "--print=") {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrAntigravityPrintBlocked,
				"antigravity compliance violation: -p/--print is strictly forbidden",
				map[string]any{"arg": trimmed},
			)
		}
	}
	return nil
}

func resolvePTYWorkingDir(rawCwd string) (string, error) {
	cwd := strings.TrimSpace(rawCwd)
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			cwd, err = os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("pty: resolve working directory: %w", err)
			}
		}
	}
	abs, err := filepath.Abs(cwd)
	if err == nil {
		cwd = abs
	} else {
		cwd = filepath.Clean(cwd)
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("pty working directory %q does not exist or is not a directory", cwd),
			map[string]any{"cwd": cwd},
		)
	}
	return cwd, nil
}

func buildPTYEnv(extra map[string]string) []string {
	merged := make(map[string]string, 64)
	put := func(k, v string) {
		if k == "" {
			return
		}
		norm := k
		if runtime.GOOS == "windows" {
			norm = strings.ToUpper(k)
		}
		merged[norm] = k + "=" + v
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			put(k, v)
		}
	}
	put("TERM", "xterm-256color")
	put("COLORTERM", "truecolor")
	for k, v := range extra {
		put(strings.TrimSpace(k), v)
	}

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, merged[k])
	}
	return out
}

func canonicalComparePath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if realPath, err := filepath.EvalSymlinks(clean); err == nil {
		clean = realPath
	}
	clean = filepath.Clean(clean)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func isPathWithin(candidate, root string) bool {
	if candidate == "" || root == "" {
		return false
	}
	if candidate == root {
		return true
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func generatePTYID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("pty: generate session id: %w", err)
	}
	return "pty_" + hex.EncodeToString(b[:]), nil
}
