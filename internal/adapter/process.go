package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultStderrRingSize = 64 * 1024
	defaultStderrTailSize = 4 * 1024
)

// StderrRing is a thread-safe bounded circular buffer capturing subprocess stderr
// without ever mixing diagnostic output into the NDJSON stdout stream.
type StderrRing struct {
	mu   sync.Mutex
	buf  []byte
	size int
	pos  int
	full bool
}

// NewStderrRing allocates a circular stderr buffer capped at capacity bytes (default 64 KiB).
func NewStderrRing(capacity int) *StderrRing {
	if capacity <= 0 {
		capacity = defaultStderrRingSize
	}
	return &StderrRing{
		buf:  make([]byte, capacity),
		size: capacity,
	}
}

// Write implements io.Writer, retaining the latest capacity bytes.
func (r *StderrRing) Write(p []byte) (int, error) {
	total := len(p)
	if total == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(p) >= r.size {
		copy(r.buf, p[len(p)-r.size:])
		r.pos = 0
		r.full = true
		return total, nil
	}

	first := r.size - r.pos
	if len(p) <= first {
		copy(r.buf[r.pos:], p)
		r.pos += len(p)
		if r.pos == r.size {
			r.pos = 0
			r.full = true
		}
		return total, nil
	}

	copy(r.buf[r.pos:], p[:first])
	rest := p[first:]
	copy(r.buf[0:], rest)
	r.pos = len(rest)
	r.full = true
	return total, nil
}

// Tail returns up to maxBytes of the most recent valid UTF-8 stderr text.
func (r *StderrRing) Tail(maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = defaultStderrTailSize
	}
	r.mu.Lock()
	var out []byte
	if !r.full {
		out = make([]byte, r.pos)
		copy(out, r.buf[:r.pos])
	} else {
		out = make([]byte, r.size)
		n := copy(out, r.buf[r.pos:])
		copy(out[n:], r.buf[:r.pos])
	}
	r.mu.Unlock()

	if len(out) > maxBytes {
		out = out[len(out)-maxBytes:]
		for len(out) > 0 && !utf8.Valid(out) {
			out = out[1:]
		}
	}
	return strings.TrimSpace(string(bytes.ToValidUTF8(out, []byte("?"))))
}

// ResolveHarnessBinary locates an executable for baseName across override, PATH, and fallbackDirs.
// On Windows, it strictly probes `.exe` -> `.cmd` -> `.bat` and rejects `.ps1` or extensionless
// POSIX scripts so `exec.CommandContext` never fails on npm/Scoop shims.
func ResolveHarnessBinary(override string, baseName string, fallbackDirs []string) (string, error) {
	return resolveHarnessBinaryOS(runtime.GOOS, os.Getenv("PATH"), override, baseName, fallbackDirs)
}

func resolveHarnessBinaryOS(goos, pathEnv, override, baseName string, fallbackDirs []string) (string, error) {
	win := goos == "windows"
	winExts := []string{".exe", ".cmd", ".bat"}

	if trimmed := strings.TrimSpace(override); trimmed != "" {
		if win {
			ext := strings.ToLower(filepath.Ext(trimmed))
			if ext == ".ps1" {
				baseNoExt := strings.TrimSuffix(trimmed, filepath.Ext(trimmed))
				for _, candExt := range winExts {
					if isRegularExecutable(baseNoExt + candExt) {
						return maybeUnwrapOpenCodeExe(win, baseNoExt+candExt), nil
					}
				}
				return "", protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrHarnessUnavailable,
					"PowerShell .ps1 shims cannot be executed directly on Windows; use .exe or .cmd",
					map[string]any{"binary": trimmed},
				)
			}
			if ext == "" {
				for _, candExt := range winExts {
					if isRegularExecutable(trimmed + candExt) {
						return maybeUnwrapOpenCodeExe(win, trimmed+candExt), nil
					}
				}
				return "", protocol.NewRPCError(
					protocol.CodeHarnessUnavailable,
					protocol.ErrHarnessUnavailable,
					fmt.Sprintf("Windows executable (.exe/.cmd/.bat) not found for %q", trimmed),
					map[string]any{"binary": trimmed},
				)
			}
			if ext != ".exe" && ext != ".cmd" && ext != ".bat" {
				return "", protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrHarnessUnavailable,
					fmt.Sprintf("unsupported Windows executable extension %q", ext),
					map[string]any{"binary": trimmed},
				)
			}
			if isRegularExecutable(trimmed) {
				return maybeUnwrapOpenCodeExe(win, trimmed), nil
			}
		} else if isRegularExecutable(trimmed) {
			return trimmed, nil
		}
		return "", protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("configured harness binary %q not found", trimmed),
			map[string]any{"binary": trimmed},
		)
	}

	searchDirs := filepath.SplitList(pathEnv)
	searchDirs = append(searchDirs, fallbackDirs...)

	for _, dir := range searchDirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if win {
			cleanName := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(baseName, ".exe"), ".cmd"), ".bat")
			for _, ext := range winExts {
				cand := filepath.Join(dir, cleanName+ext)
				if isRegularExecutable(cand) {
					return maybeUnwrapOpenCodeExe(win, cand), nil
				}
			}
		} else {
			cand := filepath.Join(dir, baseName)
			if isRegularExecutable(cand) {
				return cand, nil
			}
		}
	}

	if !win {
		if p, err := exec.LookPath(baseName); err == nil && p != "" {
			return p, nil
		}
	}

	return "", protocol.NewRPCError(
		protocol.CodeHarnessUnavailable,
		protocol.ErrHarnessUnavailable,
		fmt.Sprintf("harness binary %q is not installed or not in PATH", baseName),
		map[string]any{"harness": baseName},
	)
}

func maybeUnwrapOpenCodeExe(win bool, resolved string) string {
	if !win {
		return resolved
	}
	base := strings.ToLower(filepath.Base(resolved))
	if base == "opencode.cmd" || base == "opencode.bat" {
		direct := filepath.Join(filepath.Dir(resolved), "node_modules", "opencode-ai", "bin", "opencode.exe")
		if isRegularExecutable(direct) {
			return direct
		}
	}
	return resolved
}

func isRegularExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return true
}

// PrependPathDir prepends dir to currentPath using os.PathListSeparator while
// deduplicating any existing matching entry (case-insensitively on Windows).
// Empty or "." directory values return currentPath unchanged.
func PrependPathDir(currentPath, dir string) string {
	return prependPathDirOS(runtime.GOOS, os.PathListSeparator, currentPath, dir)
}

func prependPathDirOS(goos string, sep rune, currentPath, dir string) string {
	cleanDir := cleanPathDirOS(goos, dir)
	if cleanDir == "" {
		return currentPath
	}
	normTarget := normalizePathEntryForCompareOS(goos, cleanDir)
	sepStr := string(sep)

	out := []string{cleanDir}
	for _, rawPart := range strings.Split(currentPath, sepStr) {
		if strings.TrimSpace(rawPart) == "" {
			continue
		}
		if normalizePathEntryForCompareOS(goos, rawPart) == normTarget {
			continue
		}
		out = append(out, rawPart)
	}
	return strings.Join(out, sepStr)
}

func cleanPathDirOS(goos, dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	if goos == runtime.GOOS {
		cleaned := filepath.Clean(trimmed)
		if cleaned == "" || cleaned == "." {
			return ""
		}
		return cleaned
	}
	if goos == "windows" {
		s := strings.ReplaceAll(trimmed, "/", `\`)
		unc := strings.HasPrefix(s, `\\`)
		for strings.Contains(s, `\\`) {
			s = strings.ReplaceAll(s, `\\`, `\`)
		}
		if unc {
			s = `\` + s
		}
		if len(s) > 3 || (len(s) > 1 && s[1] != ':') {
			s = strings.TrimRight(s, `\`)
		}
		if s == "" || s == "." {
			return ""
		}
		return s
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "" || cleaned == "." {
		return ""
	}
	return cleaned
}

func extractBinDirOS(goos, binPath string) string {
	trimmed := strings.TrimSpace(binPath)
	if trimmed == "" {
		return ""
	}
	if goos == runtime.GOOS {
		dir := filepath.Clean(filepath.Dir(trimmed))
		if dir == "" || dir == "." {
			return ""
		}
		return dir
	}
	if goos == "windows" {
		s := strings.ReplaceAll(trimmed, "/", `\`)
		idx := strings.LastIndexByte(s, '\\')
		if idx < 0 {
			return ""
		}
		dir := s[:idx]
		if len(dir) == 2 && dir[1] == ':' {
			dir += `\`
		}
		return cleanPathDirOS(goos, dir)
	}
	dir := path.Clean(path.Dir(trimmed))
	if dir == "" || dir == "." {
		return ""
	}
	return dir
}

func normalizePathEntryForCompareOS(goos, entry string) string {
	s := strings.TrimSpace(entry)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return ""
	}
	cleaned := cleanPathDirOS(goos, s)
	if cleaned == "" {
		cleaned = s
	}
	if goos == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// BuildHeadlessEnv merges os.Environ() with deterministic headless defaults (NO_COLOR=1, TERM=dumb,
// SKEIN_MANAGED=1) and extra overrides, stripping inherited external terminal-multiplexer and
// host-IDE agent-bridge variables (HERDR_*, HC_TERMINAL_ID, TERN_*, ORCA_*, TERM_PROGRAM) from the
// base environment while still honoring explicit keys passed via defaults or extra.
// When extra contains a non-empty SKEIND_BIN path with a clean directory component, SKEIND_BIN is
// preserved in the environment and its directory is prepended to PATH (preserving Windows Path casing
// and avoiding duplicates).
func BuildHeadlessEnv(defaults, extra map[string]string) []string {
	return buildHeadlessEnvFrom(runtime.GOOS, os.PathListSeparator, os.Environ(), defaults, extra)
}

func isInheritedHostTerminalEnv(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	return upper == "HC_TERMINAL_ID" ||
		upper == "TERM_PROGRAM" ||
		strings.HasPrefix(upper, "HERDR_") ||
		strings.HasPrefix(upper, "TERN_") ||
		strings.HasPrefix(upper, "ORCA_")
}

func buildHeadlessEnvFrom(goos string, pathListSep rune, baseEnviron []string, defaults, extra map[string]string) []string {
	merged := make(map[string]string, 64)
	var keys []string
	put := func(k, v string) {
		if k == "" || strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") {
			return
		}
		normKey := k
		if goos == "windows" {
			normKey = strings.ToUpper(k)
		}
		if _, exists := merged[normKey]; !exists {
			keys = append(keys, normKey)
		}
		merged[normKey] = k + "=" + v
	}
	for _, entry := range baseEnviron {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			if isInheritedHostTerminalEnv(k) {
				continue
			}
			put(k, v)
		}
	}
	put("NO_COLOR", "1")
	put("TERM", "dumb")
	put("SKEIN_MANAGED", "1")
	for k, v := range defaults {
		if k == "" {
			continue
		}
		put(k, v)
	}
	for k, v := range extra {
		if k == "" {
			continue
		}
		put(k, v)
	}
	skeindBin := strings.TrimSpace(extra["SKEIND_BIN"])
	if skeindBin == "" {
		skeindBin = strings.TrimSpace(extra["SKEIN_BIN"])
	}
	if skeindBin == "" && goos == "windows" {
		for k, v := range extra {
			if strings.EqualFold(k, "SKEIND_BIN") || strings.EqualFold(k, "SKEIN_BIN") {
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					skeindBin = trimmed
					break
				}
			}
		}
	}
	if skeindDir := extractBinDirOS(goos, skeindBin); skeindDir != "" {
		pathKey := "PATH"
		currentPath := ""
		if existing, ok := merged["PATH"]; ok {
			if origKey, origVal, cutOK := strings.Cut(existing, "="); cutOK {
				pathKey = origKey
				currentPath = origVal
			}
		}
		put(pathKey, prependPathDirOS(goos, pathListSep, currentPath, skeindDir))
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, merged[k])
	}
	return out
}

// ProcessSpec configures a managed harness subprocess.
type ProcessSpec struct {
	Binary     string
	Args       []string
	Dir        string
	Env        []string
	StderrSize int
}

// ManagedProcess wraps an isolated stdio child process with a bounded stderr ring
// buffer and deterministic 3-stage graceful teardown (stdin EOF -> soft signal -> process-tree kill).
type ManagedProcess struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    *StderrRing
	plat      *platformProcHandle
	waitDone  chan struct{}
	waitErr   error
	closeOnce sync.Once
	closeErr  error
}

// StartProcess spawns spec with isolated stdin/stdout pipes and a 64 KiB stderr ring buffer.
func StartProcess(spec ProcessSpec) (*ManagedProcess, error) {
	if strings.TrimSpace(spec.Binary) == "" {
		return nil, errors.New("adapter: empty binary path")
	}
	cmd := exec.Command(spec.Binary, spec.Args...)
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}
	configureSysProcAttr(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("adapter: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("adapter: stdout pipe: %w", err)
	}
	ring := NewStderrRing(spec.StderrSize)
	cmd.Stderr = ring

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("adapter: start %s: %w", spec.Binary, err)
	}

	plat := attachPlatformProc(cmd)
	mp := &ManagedProcess{
		cmd:      cmd,
		stdin:    stdin,
		stdout:   stdout,
		stderr:   ring,
		plat:     plat,
		waitDone: make(chan struct{}),
	}
	go func() {
		mp.waitErr = cmd.Wait()
		close(mp.waitDone)
	}()
	return mp, nil
}

// Stdin returns the subprocess stdin pipe.
func (p *ManagedProcess) Stdin() io.WriteCloser { return p.stdin }

// Stdout returns the subprocess stdout pipe. Callers MUST keep reading Stdout until EOF.
func (p *ManagedProcess) Stdout() io.ReadCloser { return p.stdout }

// StderrTail returns up to maxBytes of sanitized trailing stderr diagnostics.
func (p *ManagedProcess) StderrTail(maxBytes int) string { return p.stderr.Tail(maxBytes) }

// Done returns a channel closed when the subprocess exits.
func (p *ManagedProcess) Done() <-chan struct{} { return p.waitDone }

// WaitErr returns the exit error after Done() closes.
func (p *ManagedProcess) WaitErr() error {
	<-p.waitDone
	return p.waitErr
}

// Close executes 3-stage teardown:
//  1. Close stdin (allowing caller's stdout reader to drain to EOF) and wait up to stage1Timeout.
//  2. Send soft process-group termination signal and wait up to stage2Timeout.
//  3. Force-terminate the entire process tree (Windows Job Object / Unix -pgid SIGKILL).
func (p *ManagedProcess) Close(ctx context.Context) error {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()

		t1 := 1500 * time.Millisecond
		t2 := 2000 * time.Millisecond
		if dl, ok := ctx.Deadline(); ok {
			rem := time.Until(dl)
			if rem < t1 {
				t1 = max(50*time.Millisecond, rem/2)
				t2 = max(50*time.Millisecond, rem/2)
			}
		}

		select {
		case <-p.waitDone:
			p.plat.release()
			return
		case <-time.After(t1):
		}

		p.plat.softTerminate(p.cmd)
		select {
		case <-p.waitDone:
			p.plat.release()
			return
		case <-time.After(t2):
		}

		p.plat.hardKill(p.cmd)
		_ = p.stdout.Close()
		select {
		case <-p.waitDone:
		case <-time.After(1 * time.Second):
		}
		p.plat.release()
	})
	return p.closeErr
}
