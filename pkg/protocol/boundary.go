package protocol

import (
	"path/filepath"
	"runtime"
	"strings"
)

// BoundaryPeerWake gates cross-session peer wake requests (for example under
// peer policy "ask_on_wake"). It is never auto-approved, even under AccessFullAuto.
const BoundaryPeerWake ApprovalBoundary = "peer_wake"

// BoundaryPeerSpawn gates cross-session peer spawn requests (for example under
// peer policy "ask_on_wake"). It is never auto-approved, even under AccessFullAuto.
const BoundaryPeerSpawn ApprovalBoundary = "peer_spawn"

// ShouldAutoApproveBoundary reports whether boundary may be auto-approved without
// interactive user confirmation under the given workspace root, workspace-write policy,
// and session AccessMode. Only BoundaryWorkspaceWrite inside a non-empty workspaceRoot
// is ever eligible; BoundaryPeerWake, BoundaryPeerSpawn, and all other high-risk boundaries
// never auto-approve, even when accessMode is AccessFullAuto.
func ShouldAutoApproveBoundary(boundary ApprovalBoundary, workspaceRoot string, autoApproveWorkspaceWrites bool, accessMode AccessMode) bool {
	if strings.TrimSpace(workspaceRoot) == "" {
		return false
	}
	if boundary != BoundaryWorkspaceWrite {
		return false
	}
	return autoApproveWorkspaceWrites || accessMode == AccessAutoEdit || accessMode == AccessFullAuto
}

// ClassifyApprovalBoundary assigns a canonical risk boundary to req given the
// session's workspaceRoot. If req.Boundary is already set it is returned verbatim.
func ClassifyApprovalBoundary(req ApprovalRequest, workspaceRoot string) ApprovalBoundary {
	if req.Boundary != "" {
		return req.Boundary
	}
	if req.Kind == ApprovalQuestion || len(req.Questions) > 0 {
		return BoundaryQuestion
	}

	paths := approvalTargetPaths(req)

	if isDestructiveGitOrRM(req.Command, req.Cwd, workspaceRoot) {
		return BoundaryDestructiveGit
	}

	if isSecretTarget(req.Command) || isSecretTarget(req.Cwd) {
		return BoundarySecrets
	}
	for _, p := range paths {
		if isSecretTarget(p) {
			return BoundarySecrets
		}
	}

	if req.Kind == ApprovalNetwork || isNetworkCommand(req.Command) {
		return BoundaryNetwork
	}

	cwdChecked, cwdInside := pathWithinWorkspace(req.Cwd, "", workspaceRoot)
	if cwdChecked && !cwdInside {
		return BoundaryOutsideWorkspace
	}

	rootTrimmed := strings.TrimSpace(workspaceRoot)
	allPathsInside := len(paths) > 0
	for _, p := range paths {
		if rootTrimmed != "" {
			checked, inside := pathWithinWorkspace(p, req.Cwd, rootTrimmed)
			if !checked || !inside {
				return BoundaryOutsideWorkspace
			}
			continue
		}
		if isRootedPath(p) {
			return BoundaryOutsideWorkspace
		}
		clean := filepath.Clean(p)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return BoundaryOutsideWorkspace
		}
	}

	if req.Kind == ApprovalFileEdit && allPathsInside {
		return BoundaryWorkspaceWrite
	}

	return BoundaryCommand
}

func approvalTargetPaths(req ApprovalRequest) []string {
	seen := make(map[string]struct{}, len(req.FilePaths)+1)
	var out []string
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	add(req.FilePath)
	for _, p := range req.FilePaths {
		add(p)
	}
	return out
}

func isDestructiveGitOrRM(command, cwd, workspaceRoot string) bool {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return false
	}
	for _, seg := range splitShellSegments(trimmed) {
		tokens := tokenizeShellSegment(seg)
		if len(tokens) == 0 {
			continue
		}
		if isDestructiveGitSegment(tokens) || isDestructiveRMSegment(tokens, cwd, workspaceRoot) {
			return true
		}
	}
	return false
}

func isDestructiveGitSegment(tokens []string) bool {
	// Skip leading env assignments (KEY=VAL) or sudo/env wrappers.
	idx := skipCommandPrefixes(tokens)
	if idx >= len(tokens) {
		return false
	}
	cmd := strings.ToLower(filepath.Base(strings.ReplaceAll(tokens[idx], `\`, "/")))
	if cmd != "git" && cmd != "git.exe" {
		return false
	}

	// Skip global git flags like -C <dir>, -c key=val, --git-dir=..., --work-tree=...
	subIdx := idx + 1
	for subIdx < len(tokens) {
		tok := tokens[subIdx]
		if tok == "-C" || tok == "-c" || tok == "--git-dir" || tok == "--work-tree" || tok == "--namespace" {
			subIdx += 2
			continue
		}
		if strings.HasPrefix(tok, "-") {
			subIdx++
			continue
		}
		break
	}
	if subIdx >= len(tokens) {
		return false
	}

	sub := strings.ToLower(tokens[subIdx])
	rest := tokens[subIdx+1:]

	switch sub {
	case "rebase":
		return true
	case "push":
		for _, arg := range rest {
			low := strings.ToLower(arg)
			if low == "--force" || low == "-f" || strings.HasPrefix(low, "--force-with-lease") || strings.HasPrefix(low, "--force-if-includes") {
				return true
			}
			// Combined short flags like -fu
			if strings.HasPrefix(low, "-") && !strings.HasPrefix(low, "--") && strings.ContainsRune(low[1:], 'f') {
				return true
			}
		}
	case "reset":
		for _, arg := range rest {
			if strings.ToLower(arg) == "--hard" {
				return true
			}
		}
	case "clean":
		hasForce := false
		hasDir := false
		for _, arg := range rest {
			low := strings.ToLower(arg)
			if low == "--force" {
				hasForce = true
				continue
			}
			if strings.HasPrefix(low, "-") && !strings.HasPrefix(low, "--") {
				if strings.ContainsRune(low[1:], 'f') {
					hasForce = true
				}
				if strings.ContainsRune(low[1:], 'd') {
					hasDir = true
				}
			}
		}
		if hasForce && hasDir {
			return true
		}
	}
	return false
}

func isDestructiveRMSegment(tokens []string, cwd, workspaceRoot string) bool {
	idx := skipCommandPrefixes(tokens)
	if idx >= len(tokens) {
		return false
	}
	cmd := strings.ToLower(filepath.Base(strings.ReplaceAll(tokens[idx], `\`, "/")))
	if cmd != "rm" && cmd != "rm.exe" {
		return false
	}

	hasRecursive := false
	hasForce := false
	var targets []string
	endOfFlags := false
	for _, arg := range tokens[idx+1:] {
		if !endOfFlags && arg == "--" {
			endOfFlags = true
			continue
		}
		if !endOfFlags && strings.HasPrefix(arg, "-") {
			low := strings.ToLower(arg)
			if low == "--recursive" {
				hasRecursive = true
			} else if low == "--force" {
				hasForce = true
			} else if !strings.HasPrefix(low, "--") {
				if strings.ContainsRune(low[1:], 'r') {
					hasRecursive = true
				}
				if strings.ContainsRune(low[1:], 'f') {
					hasForce = true
				}
			}
			continue
		}
		targets = append(targets, arg)
	}
	if !hasRecursive || !hasForce {
		return false
	}

	for _, target := range targets {
		t := strings.TrimSpace(target)
		if t == "" {
			continue
		}
		norm := strings.ReplaceAll(t, `\`, "/")
		// Root, home, parent traversal, or wildcard root deletion.
		if norm == "/" || norm == "/*" || norm == "~" || strings.HasPrefix(norm, "~/") ||
			norm == ".." || strings.HasPrefix(norm, "../") || norm == "*" ||
			(len(norm) <= 3 && len(norm) >= 2 && isASCIIAlpha(norm[0]) && norm[1] == ':') {
			return true
		}
		if strings.TrimSpace(workspaceRoot) != "" {
			if checked, inside := pathWithinWorkspace(t, cwd, workspaceRoot); checked && !inside {
				return true
			}
		} else if isRootedPath(t) {
			return true
		}
	}
	return false
}

var secretSubstrings = []string{
	".ssh",
	"id_rsa",
	"id_ed25519",
	"credentials",
	"token",
	"secret",
	"keychain",
	".aws/",
	".npmrc",
}

func isSecretTarget(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(trimmed, `\`, "/"))
	for _, pat := range secretSubstrings {
		if strings.Contains(norm, pat) {
			return true
		}
	}
	if strings.HasSuffix(norm, "/.aws") || norm == ".aws" {
		return true
	}
	return containsDotEnvPattern(norm)
}

func containsDotEnvPattern(norm string) bool {
	offset := 0
	for {
		idx := strings.Index(norm[offset:], ".env")
		if idx < 0 {
			return false
		}
		pos := offset + idx
		// Preceded by start or delimiter (/ space tab quote = ; | & :)
		prevOK := pos == 0
		if !prevOK {
			switch norm[pos-1] {
			case '/', ' ', '\t', '"', '\'', '=', ';', '|', '&', ':':
				prevOK = true
			}
		}
		end := pos + len(".env")
		// Followed by end, '.', '/', whitespace, quotes, shell delimiter, or "rc"
		nextOK := end == len(norm)
		if !nextOK {
			switch norm[end] {
			case '.', '/', ' ', '\t', '"', '\'', ';', '|', '&', ':', ')':
				nextOK = true
			default:
				if strings.HasPrefix(norm[end:], "rc") {
					nextOK = true
				}
			}
		}
		if prevOK && nextOK {
			return true
		}
		offset = pos + 1
	}
}

func isNetworkCommand(command string) bool {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return false
	}
	low := strings.ToLower(trimmed)
	if strings.Contains(low, "http://") || strings.Contains(low, "https://") {
		return true
	}
	for _, seg := range splitShellSegments(trimmed) {
		tokens := tokenizeShellSegment(seg)
		idx := skipCommandPrefixes(tokens)
		if idx >= len(tokens) {
			continue
		}
		cmd := strings.ToLower(filepath.Base(strings.ReplaceAll(tokens[idx], `\`, "/")))
		switch cmd {
		case "curl", "curl.exe", "wget", "wget.exe", "ssh", "ssh.exe", "scp", "scp.exe", "nc", "nc.exe":
			return true
		}
	}
	return false
}

func pathWithinWorkspace(targetPath, baseCwd, workspaceRoot string) (checked bool, inside bool) {
	root := strings.TrimSpace(workspaceRoot)
	target := strings.TrimSpace(targetPath)
	if root == "" || target == "" {
		return false, false
	}

	if !isRootedPath(target) {
		base := strings.TrimSpace(baseCwd)
		if base == "" {
			base = root
		}
		target = filepath.Join(base, target)
	}

	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	if runtime.GOOS == "windows" {
		cleanRoot = strings.ToLower(cleanRoot)
		cleanTarget = strings.ToLower(cleanTarget)
	}

	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return true, false
	}
	if rel == "." {
		return true, true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return true, false
	}
	return true, true
}

func isRootedPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return true
	}
	return len(trimmed) >= 2 && isASCIIAlpha(trimmed[0]) && trimmed[1] == ':'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func splitShellSegments(cmd string) []string {
	var (
		segments []string
		cur      strings.Builder
		inSingle bool
		inDouble bool
		escaped  bool
	)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			segments = append(segments, s)
		}
		cur.Reset()
	}
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			if ch == ';' || ch == '\n' || ch == '|' || ch == '&' {
				flush()
				if (ch == '|' || ch == '&') && i+1 < len(cmd) && cmd[i+1] == ch {
					i++
				}
				continue
			}
		}
		cur.WriteByte(ch)
	}
	flush()
	return segments
}

func tokenizeShellSegment(seg string) []string {
	var (
		tokens   []string
		cur      strings.Builder
		inSingle bool
		inDouble bool
		escaped  bool
	)
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			// Preserve backslashes in Windows paths when followed by non-space/non-quote characters.
			if i+1 < len(seg) && (seg[i+1] == ' ' || seg[i+1] == '"' || seg[i+1] == '\'' || seg[i+1] == '\\') {
				escaped = true
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t' || ch == '\r') {
			flush()
			continue
		}
		cur.WriteByte(ch)
	}
	flush()
	return tokens
}

func skipCommandPrefixes(tokens []string) int {
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		low := strings.ToLower(tok)
		if low == "sudo" || low == "env" || low == "command" {
			idx++
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "/") {
			idx++
			continue
		}
		break
	}
	return idx
}
