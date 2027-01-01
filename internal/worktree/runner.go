package worktree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

type gitExecError struct {
	Args     []string
	ExitCode int
	Stdout   string
	Stderr   string
	Err      error
}

func (e *gitExecError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = strings.TrimSpace(e.Stdout)
	}
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("git %s failed (exit %d): %s", strings.Join(e.Args, " "), e.ExitCode, msg)
}

func (e *gitExecError) Unwrap() error {
	return e.Err
}

func (e *gitExecError) summary() string {
	s := strings.TrimSpace(e.Stderr)
	if s == "" {
		s = strings.TrimSpace(e.Stdout)
	}
	if s == "" && e.Err != nil {
		s = e.Err.Error()
	}
	return s
}

func (m *Manager) gitBin() (string, error) {
	if m != nil && strings.TrimSpace(m.GitBinary) != "" {
		return m.GitBinary, nil
	}
	bin, err := exec.LookPath("git")
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "git binary not found in PATH", map[string]any{
			"reason": err.Error(),
		})
	}
	return bin, nil
}

func gitCommandEnv() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+3)
	for _, kv := range base {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(key, "LC_ALL") || strings.EqualFold(key, "GIT_TERMINAL_PROMPT") || strings.EqualFold(key, "SSH_ASKPASS_REQUIRE") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never")
	return env
}

// runGit executes a git subprocess with LC_ALL=C, GIT_TERMINAL_PROMPT=0, and -c core.quotepath=false.
func (m *Manager) runGit(ctx context.Context, dir, stdin string, args ...string) (string, string, error) {
	bin, err := m.gitBin()
	if err != nil {
		return "", "", err
	}
	if dir != "" {
		if _, statErr := os.Stat(dir); statErr != nil {
			return "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "working directory does not exist", map[string]any{
				"path":   dir,
				"reason": statErr.Error(),
			})
		}
	}

	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-c", "core.quotepath=false", "-c", "core.fsmonitor=false")
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, bin, fullArgs...)
	configureGitCmd(cmd)
	// Ensure canceled git invocations cannot block cmd.Wait indefinitely on Windows
	// if a child helper (e.g. fsmonitor/diff) inherits stdout/stderr pipe handles.
	cmd.WaitDelay = 1500 * time.Millisecond
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitCommandEnv()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	runErr := cmd.Run()
	stdout := stdoutBuf.String()
	stderr := stderrBuf.String()
	if runErr != nil {
		exitCode := -1
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		return stdout, stderr, &gitExecError{
			Args:     args,
			ExitCode: exitCode,
			Stdout:   stdout,
			Stderr:   stderr,
			Err:      runErr,
		}
	}
	return stdout, stderr, nil
}

func normalizeSlash(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	return p
}

func normalizeOSPath(p string) string {
	if p == "" {
		return ""
	}
	cleaned := filepath.Clean(filepath.FromSlash(p))
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	return cleaned
}

func canonicalComparePath(p string) string {
	cleaned := normalizeOSPath(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = resolved
	}
	return cleaned
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	na := canonicalComparePath(a)
	nb := canonicalComparePath(b)
	if infoA, errA := os.Stat(na); errA == nil {
		if infoB, errB := os.Stat(nb); errB == nil {
			if os.SameFile(infoA, infoB) {
				return true
			}
		}
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

func worktreeID(path string) string {
	norm := normalizeSlash(canonicalComparePath(path))
	if runtime.GOOS == "windows" {
		norm = strings.ToLower(norm)
	}
	sum := sha256.Sum256([]byte(norm))
	return "wt_" + hex.EncodeToString(sum[:8])
}
