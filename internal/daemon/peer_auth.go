package daemon

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// PeerMCPServerName is the canonical MCP server name mounted natively by
	// MCP-capable harness adapters (ACP and Codex app-server).
	PeerMCPServerName = "skein_peer"

	peerTokenPrefix = "skp_"
	peerTokenBytes  = 32 // 256-bit random secret -> 64 hex chars
	peerTokenLength = len(peerTokenPrefix) + peerTokenBytes*2
)

// peerPrincipal is the verified identity bound to a scoped SKEIN_PEER_TOKEN.
type peerPrincipal struct {
	SessionID string
	ProjectID string
}

// peerCredFile mirrors the 0600 JSON credential file written at <HomeDir>/run/peer_<sessionID>.json.
type peerCredFile struct {
	Addr      string `json:"addr"`
	WSURL     string `json:"ws_url"`
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	ProjectID string `json:"project_id"`
}

type peerCredential struct {
	token     string
	sessionID string
	projectID string
	addr      string
	wsURL     string
	credPath  string
}

// PeerAuthManager mints, persists (0600), verifies in constant time, and revokes
// per-session loopback-only peer credentials (`skp_<64-hex>`).
type PeerAuthManager struct {
	homeDir      string
	addrProvider func() (addr string, wsURL string)
	exePathFn    func() (string, error)

	mu                sync.RWMutex
	bySession         map[string]*peerCredential
	skeindBinOverride string
}

// SetSkeindBin overrides the SKEIND_BIN binary path injected into session environments
// (primarily for deterministic testing or custom daemon launchers). Pass "" to restore
// automatic os.Executable() detection.
func (m *PeerAuthManager) SetSkeindBin(path string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.skeindBinOverride = strings.TrimSpace(path)
	m.mu.Unlock()
}

// NewPeerAuthManager creates a scoped peer credential manager rooted at homeDir.
func NewPeerAuthManager(homeDir string, addrProvider func() (addr string, wsURL string)) *PeerAuthManager {
	return &PeerAuthManager{
		homeDir:      strings.TrimSpace(homeDir),
		addrProvider: addrProvider,
		exePathFn:    os.Executable,
		bySession:    make(map[string]*peerCredential),
	}
}

// IssueForSession ensures a scoped 256-bit `skp_<64-hex>` token exists for (sessionID, projectID)
// and writes the 0600 credential file to <HomeDir>/run/peer_<sessionID>.json.
func (m *PeerAuthManager) IssueForSession(sessionID, projectID string) (peerCredFile, string, error) {
	sessionID = strings.TrimSpace(sessionID)
	projectID = strings.TrimSpace(projectID)
	if sessionID == "" || projectID == "" {
		return peerCredFile{}, "", fmt.Errorf("daemon: peer auth requires non-empty session_id and project_id")
	}
	if !isSafePeerCredSessionID(sessionID) {
		return peerCredFile{}, "", fmt.Errorf("daemon: invalid session_id %q for peer credential", sessionID)
	}

	addr, wsURL := m.resolveAddrs()

	m.mu.Lock()
	existing := m.bySession[sessionID]
	var cred *peerCredential
	needWrite := false
	if existing != nil && existing.projectID == projectID {
		cred = &peerCredential{
			token:     existing.token,
			sessionID: existing.sessionID,
			projectID: existing.projectID,
			addr:      addr,
			wsURL:     wsURL,
			credPath:  existing.credPath,
		}
		if existing.addr != addr || existing.wsURL != wsURL {
			existing.addr = addr
			existing.wsURL = wsURL
			needWrite = true
		} else if existing.credPath != "" {
			if _, statErr := os.Stat(existing.credPath); statErr != nil {
				needWrite = true
			}
		}
	} else {
		tok, err := generatePeerToken()
		if err != nil {
			m.mu.Unlock()
			return peerCredFile{}, "", err
		}
		credPath := m.credPathForSession(sessionID)
		cred = &peerCredential{
			token:     tok,
			sessionID: sessionID,
			projectID: projectID,
			addr:      addr,
			wsURL:     wsURL,
			credPath:  credPath,
		}
		m.bySession[sessionID] = cred
		needWrite = true
	}
	fileData := peerCredFile{
		Addr:      cred.addr,
		WSURL:     cred.wsURL,
		Token:     cred.token,
		SessionID: cred.sessionID,
		ProjectID: cred.projectID,
	}
	credPath := cred.credPath
	m.mu.Unlock()

	if needWrite && credPath != "" {
		if err := writePeerCredFile(credPath, fileData); err != nil {
			return peerCredFile{}, "", err
		}
	}
	return fileData, credPath, nil
}

// BuildSessionEnv issues (or reuses) the session's scoped peer token, writes its 0600
// credential file, and returns the canonical SKEIN_* environment variables for the harness.
// When running from an actual `skeind` / `skeind.exe` executable, it also injects SKEIN_BIN
// and prepends the executable directory to PATH so harness tool shells can invoke `skeind peer`
// even when `skeind` is not on the global PATH.
func (m *PeerAuthManager) BuildSessionEnv(sessionID, projectID string) map[string]string {
	if m == nil {
		return nil
	}
	cred, credPath, err := m.IssueForSession(sessionID, projectID)
	if err != nil {
		return nil
	}
	env := map[string]string{
		"SKEIN_PEER_CRED_FILE": credPath,
		"SKEIN_PEER_ADDR":      cred.Addr,
		"SKEIN_SESSION_ID":     cred.SessionID,
		"SKEIN_PROJECT_ID":     cred.ProjectID,
		"SKEIN_PEER_TOKEN":     cred.Token,
	}
	if skeindBin := m.resolveSkeindBin(); skeindBin != "" {
		env["SKEIND_BIN"] = skeindBin
		env["SKEIN_BIN"] = skeindBin
		if dir := filepath.Dir(skeindBin); dir != "" && dir != "." {
			env["PATH"] = prependPathDir(os.Getenv("PATH"), dir)
		}
	}
	return env
}

// BuildMCPServerConfig constructs the session-scoped `skein_peer` stdio MCP server config
// (`skeind mcp-peer`) when peer policy is enabled and both the `skeind` executable and
// 0600 per-session credential file are available.
//
// Security invariant: SKEIN_PEER_TOKEN is intentionally omitted from Env; `skeind mcp-peer`
// reads the scoped bearer secret directly from the owner-only SKEIN_PEER_CRED_FILE so the
// token never appears in ACP session frames or Codex `-c` CLI arguments.
func (m *PeerAuthManager) BuildMCPServerConfig(
	sessionID string,
	projectID string,
	policy protocol.PeerPolicyMode,
) (adapter.MCPServerConfig, bool) {
	if m == nil || !policy.Valid() || policy == protocol.PeerPolicyOff {
		return adapter.MCPServerConfig{}, false
	}
	skeindBin := m.resolveSkeindBin()
	if skeindBin == "" {
		return adapter.MCPServerConfig{}, false
	}
	cred, credPath, err := m.IssueForSession(sessionID, projectID)
	if err != nil || strings.TrimSpace(credPath) == "" {
		return adapter.MCPServerConfig{}, false
	}
	return adapter.MCPServerConfig{
		Name:    PeerMCPServerName,
		Command: skeindBin,
		Args:    []string{"mcp-peer"},
		Env: map[string]string{
			"SKEIN_PEER_CRED_FILE": credPath,
			"SKEIN_PEER_ADDR":      cred.Addr,
			"SKEIN_SESSION_ID":     cred.SessionID,
			"SKEIN_PROJECT_ID":     cred.ProjectID,
			"SKEIN_PEER_POLICY":    string(policy),
		},
	}, true
}

func (m *PeerAuthManager) resolveSkeindBin() string {
	m.mu.RLock()
	override := m.skeindBinOverride
	m.mu.RUnlock()
	if override != "" {
		clean := filepath.Clean(override)
		if resolved, err := filepath.EvalSymlinks(clean); err == nil && strings.TrimSpace(resolved) != "" {
			return filepath.Clean(resolved)
		}
		return clean
	}
	exe, err := m.resolveExePath()
	if err != nil || strings.TrimSpace(exe) == "" {
		return ""
	}
	exe = filepath.Clean(exe)
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(resolved) != "" {
		exe = filepath.Clean(resolved)
	}
	if isSkeindBinaryPath(exe) {
		return exe
	}
	return ""
}

func (m *PeerAuthManager) setExePathFn(fn func() (string, error)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if fn == nil {
		m.exePathFn = os.Executable
	} else {
		m.exePathFn = fn
	}
	m.mu.Unlock()
}

func (m *PeerAuthManager) resolveExePath() (string, error) {
	m.mu.RLock()
	fn := m.exePathFn
	m.mu.RUnlock()
	if fn == nil {
		fn = os.Executable
	}
	return fn()
}

func isSkeindBinaryPath(exePath string) bool {
	if exePath == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(exePath))
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe") {
		return false
	}
	return base == "skeind" || base == "skeind.exe" || strings.HasPrefix(base, "skeind-") || strings.HasPrefix(base, "skeind_")
}

func prependPathDir(currentPath, dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return currentPath
	}
	cleanDir := filepath.Clean(dir)
	if cleanDir == "" || cleanDir == "." {
		return currentPath
	}
	if strings.TrimSpace(currentPath) == "" {
		return cleanDir
	}
	for _, entry := range filepath.SplitList(currentPath) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		cleanEntry := filepath.Clean(entry)
		if runtime.GOOS == "windows" {
			if strings.EqualFold(cleanEntry, cleanDir) {
				return currentPath
			}
		} else if cleanEntry == cleanDir {
			return currentPath
		}
	}
	return cleanDir + string(os.PathListSeparator) + currentPath
}

// VerifyPeerToken compares tok against all active session-scoped peer tokens in constant time
// and returns the bound (sessionID, projectID) principal when valid.
func (m *PeerAuthManager) VerifyPeerToken(tok string) (peerPrincipal, bool) {
	if m == nil {
		return peerPrincipal{}, false
	}
	candidate := strings.TrimSpace(tok)
	if len(candidate) != peerTokenLength || !strings.HasPrefix(candidate, peerTokenPrefix) {
		return peerPrincipal{}, false
	}
	candidateBytes := []byte(candidate)

	m.mu.RLock()
	var (
		matched   peerPrincipal
		found     bool
	)
	// Scan all active credentials with ConstantTimeCompare to avoid early-exit timing leaks.
	for _, cred := range m.bySession {
		if subtle.ConstantTimeCompare([]byte(cred.token), candidateBytes) == 1 {
			matched = peerPrincipal{
				SessionID: cred.sessionID,
				ProjectID: cred.projectID,
			}
			found = true
		}
	}
	m.mu.RUnlock()
	return matched, found
}

// IsTokenValidForSession reports whether tok is still the active scoped peer token for sessionID.
func (m *PeerAuthManager) IsTokenValidForSession(tok, sessionID string) bool {
	if m == nil {
		return false
	}
	candidate := strings.TrimSpace(tok)
	sessionID = strings.TrimSpace(sessionID)
	if candidate == "" || sessionID == "" {
		return false
	}
	m.mu.RLock()
	cred := m.bySession[sessionID]
	var stored string
	if cred != nil {
		stored = cred.token
	}
	m.mu.RUnlock()
	if stored == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(candidate)) == 1
}

// RevokeSession invalidates sessionID's scoped peer token and removes its credential file.
func (m *PeerAuthManager) RevokeSession(sessionID string) {
	if m == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}

	m.mu.Lock()
	cred, ok := m.bySession[sessionID]
	delete(m.bySession, sessionID)
	m.mu.Unlock()

	var credPath string
	if ok && cred != nil && cred.credPath != "" {
		credPath = cred.credPath
	} else if isSafePeerCredSessionID(sessionID) {
		credPath = m.credPathForSession(sessionID)
	}
	if credPath != "" {
		_ = os.Remove(credPath)
	}
}

// RevokeAll invalidates every active scoped peer token and deletes all credential files.
func (m *PeerAuthManager) RevokeAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	paths := make([]string, 0, len(m.bySession))
	for id, cred := range m.bySession {
		if cred != nil && cred.credPath != "" {
			paths = append(paths, cred.credPath)
		}
		delete(m.bySession, id)
	}
	m.mu.Unlock()

	for _, p := range paths {
		_ = os.Remove(p)
	}
}

// CleanupStaleCredFiles scans <HomeDir>/run/ and deletes any regular `peer_*.json`
// credential file that is not currently tracked in m.bySession. It is safe and
// idempotent when homeDir is empty or <HomeDir>/run/ does not exist.
func (m *PeerAuthManager) CleanupStaleCredFiles() {
	if m == nil || m.homeDir == "" {
		return
	}
	runDir := filepath.Join(m.homeDir, "run")

	m.mu.RLock()
	defer m.mu.RUnlock()

	entries, err := os.ReadDir(runDir)
	if err != nil {
		return
	}

	tracked := make(map[string]struct{}, len(m.bySession))
	normalizeName := func(name string) string {
		if runtime.GOOS == "windows" {
			return strings.ToLower(name)
		}
		return name
	}
	for sessionID, cred := range m.bySession {
		if cred != nil && cred.credPath != "" {
			tracked[normalizeName(filepath.Base(cred.credPath))] = struct{}{}
		} else if sessionID != "" {
			tracked[normalizeName("peer_"+sessionID+".json")] = struct{}{}
		}
	}

	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "peer_") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if _, active := tracked[normalizeName(name)]; active {
			continue
		}
		_ = os.Remove(filepath.Join(runDir, name))
	}
}

// CredPathForSession returns the expected credential file path for sessionID (or "" if homeDir is unset).
func (m *PeerAuthManager) CredPathForSession(sessionID string) string {
	if m == nil || !isSafePeerCredSessionID(strings.TrimSpace(sessionID)) {
		return ""
	}
	return m.credPathForSession(strings.TrimSpace(sessionID))
}

func (m *PeerAuthManager) credPathForSession(sessionID string) string {
	if m.homeDir == "" {
		return ""
	}
	return filepath.Join(m.homeDir, "run", "peer_"+sessionID+".json")
}

func (m *PeerAuthManager) resolveAddrs() (string, string) {
	if m.addrProvider == nil {
		return "", ""
	}
	return m.addrProvider()
}

func generatePeerToken() (string, error) {
	var buf [peerTokenBytes]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("daemon: generate peer token: %w", err)
	}
	return peerTokenPrefix + hex.EncodeToString(buf[:]), nil
}

func isSafePeerCredSessionID(sessionID string) bool {
	if sessionID == "" || sessionID == "." || sessionID == ".." {
		return false
	}
	if strings.ContainsAny(sessionID, `/\:`) || strings.Contains(sessionID, "..") {
		return false
	}
	return true
}

func writePeerCredFile(dstPath string, data peerCredFile) error {
	runDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return fmt.Errorf("daemon: create peer run dir %q: %w", runDir, err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(runDir, 0o700)
	}

	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("daemon: marshal peer cred file: %w", err)
	}
	raw = append(raw, '\n')

	tmpFile, err := os.CreateTemp(runDir, ".peer-cred.tmp-*")
	if err != nil {
		return fmt.Errorf("daemon: create temp peer cred file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := hardenPeerCredFile(tmpPath); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("daemon: restrict temp peer cred file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("daemon: write temp peer cred file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("daemon: sync temp peer cred file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("daemon: close temp peer cred file: %w", err)
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("daemon: rename peer cred file to %q: %w", dstPath, err)
	}
	cleanupTmp = false

	if err := hardenPeerCredFile(dstPath); err != nil {
		return fmt.Errorf("daemon: enforce owner-only permissions on %q: %w", dstPath, err)
	}
	return nil
}
