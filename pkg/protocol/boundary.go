package protocol

import (
	"path"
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

// ShouldAutoApproveBoundaryWithOffice extends ShouldAutoApproveBoundary with an opt-in
// allowlist for safe local document/spreadsheet processing commands (pandoc, LibreOffice,
// pdftotext/pdfinfo, or sandboxed Python office/data scripts) inside workspaceRoot.
// High-risk boundaries (secrets, network, outside_workspace, destructive_git, peer_wake,
// peer_spawn, question) and AccessPlan mode are never auto-approved.
func ShouldAutoApproveBoundaryWithOffice(
	boundary ApprovalBoundary,
	req ApprovalRequest,
	workspaceRoot string,
	autoApproveWorkspaceWrites bool,
	autoApproveSafeOfficeCommands bool,
	accessMode AccessMode,
) bool {
	if ShouldAutoApproveBoundary(boundary, workspaceRoot, autoApproveWorkspaceWrites, accessMode) {
		return true
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return false
	}
	if boundary != BoundaryCommand || !autoApproveSafeOfficeCommands || accessMode == AccessPlan {
		return false
	}
	return IsSafeOfficeCommand(req.Command, req.Cwd, workspaceRoot)
}

// IsSafeOfficeCommand reports whether command is a safe local document conversion or
// data-processing invocation strictly bounded to workspaceRoot (no network, no secrets,
// no destructive operations, no shell pipes/chaining, and no outside-workspace paths).
func IsSafeOfficeCommand(command, cwd, workspaceRoot string) bool {
	root := strings.TrimSpace(workspaceRoot)
	trimmed := strings.TrimSpace(command)
	if root == "" || trimmed == "" {
		return false
	}
	if strings.TrimSpace(cwd) != "" {
		checked, inside := pathWithinWorkspace(cwd, "", root)
		if !checked || !inside {
			return false
		}
	}
	if isDestructiveGitOrRM(trimmed, cwd, root) {
		return false
	}
	if isSecretTarget(trimmed) || isSecretTarget(cwd) {
		return false
	}
	if isNetworkCommand(trimmed) {
		return false
	}

	// Reject command substitution, shell pipes, backgrounding, or multi-command chaining.
	if hasUnsafeShellControl(trimmed) {
		return false
	}

	// Split out optional in-workspace redirects (> / >> / <) and validate their targets.
	cmdPart, redirectTargets, ok := extractSafeRedirections(trimmed)
	if !ok {
		return false
	}
	for _, target := range redirectTargets {
		if target == "" || isSecretTarget(target) || !isSafeWorkspaceArgPath(target, cwd, root) {
			return false
		}
	}

	tokens := tokenizeShellSegment(cmdPart)
	if len(tokens) == 0 {
		return false
	}

	// Reject privilege escalation or shell wrappers (sudo, env, sh, bash, pwsh, cmd, etc.).
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		low := strings.ToLower(tok)
		if low == "sudo" || low == "env" || low == "command" || low == "nohup" {
			return false
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "/") && !strings.HasPrefix(tok, `\`) {
			if isSecretTarget(tok) {
				return false
			}
			idx++
			continue
		}
		break
	}
	if idx >= len(tokens) {
		return false
	}

	exe := strings.ToLower(filepath.Base(strings.ReplaceAll(tokens[idx], `\`, "/")))
	args := tokens[idx+1:]

	switch exe {
	case "pandoc", "pandoc.exe",
		"soffice", "soffice.exe",
		"libreoffice", "libreoffice.exe",
		"pdftotext", "pdftotext.exe",
		"pdfinfo", "pdfinfo.exe":
		return validateOfficeBinaryArgs(args, cwd, root)
	case "python", "python.exe", "python3", "python3.exe", "py", "py.exe":
		return validateSafePythonOfficeArgs(exe, args, cwd, root)
	default:
		return false
	}
}

func hasUnsafeShellControl(cmd string) bool {
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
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
		if !inSingle {
			if ch == '`' {
				return true
			}
			if ch == '$' && i+1 < len(cmd) && cmd[i+1] == '(' {
				return true
			}
		}
		if !inSingle && !inDouble {
			switch ch {
			case ';', '|', '&', '\n', '\r':
				return true
			}
		}
	}
	return inSingle || inDouble
}

func extractSafeRedirections(cmd string) (baseCmd string, targets []string, ok bool) {
	var out strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			out.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			out.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			out.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			out.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble && (ch == '>' || ch == '<') {
			// Skip doubled >> or << (reject heredoc <<).
			if ch == '<' && i+1 < len(cmd) && cmd[i+1] == '<' {
				return "", nil, false
			}
			if ch == '>' && i+1 < len(cmd) && cmd[i+1] == '>' {
				i++
			}
			// Consume optional whitespace then the single target token.
			j := i + 1
			for j < len(cmd) && (cmd[j] == ' ' || cmd[j] == '\t') {
				j++
			}
			if j >= len(cmd) {
				return "", nil, false
			}
			tokStart := j
			tokQuote := byte(0)
			if cmd[j] == '"' || cmd[j] == '\'' {
				tokQuote = cmd[j]
				j++
				tokStart = j
				for j < len(cmd) && cmd[j] != tokQuote {
					j++
				}
				if j >= len(cmd) {
					return "", nil, false
				}
				targets = append(targets, strings.TrimSpace(cmd[tokStart:j]))
				i = j
			} else {
				for j < len(cmd) && cmd[j] != ' ' && cmd[j] != '\t' && cmd[j] != '>' && cmd[j] != '<' {
					j++
				}
				targets = append(targets, strings.TrimSpace(cmd[tokStart:j]))
				i = j - 1
			}
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(ch)
	}
	return strings.TrimSpace(out.String()), targets, true
}

func validateOfficeBinaryArgs(args []string, cwd, root string) bool {
	for _, arg := range args {
		if arg == "" || arg == "-" {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if _, val, hasEq := strings.Cut(arg, "="); hasEq {
				if looksLikePathValue(val) && !isSafeWorkspaceArgPath(val, cwd, root) {
					return false
				}
			}
			continue
		}
		if !isSafeWorkspaceArgPath(arg, cwd, root) {
			return false
		}
	}
	return true
}

var safePythonOfficeImports = []string{
	"openpyxl",
	"pandas",
	"docx",
	"pptx",
	"reportlab",
	"csv",
	"json",
	"xlsxwriter",
	"pypdf",
	"pdfplumber",
	"weasyprint",
}

var unsafePythonSnippetPatterns = []string{
	"urllib",
	"requests",
	"httpx",
	"aiohttp",
	"http.client",
	"http.server",
	"socket",
	"ftplib",
	"smtplib",
	"telnetlib",
	"xmlrpc",
	"websocket",
	"subprocess",
	"os.system",
	"os.popen",
	"os.exec",
	"os.spawn",
	"os.remove",
	"os.unlink",
	"os.rmdir",
	"shutil.rmtree",
	".unlink(",
	".rmdir(",
	"ctypes",
	"cffi",
	"__import__",
	"eval(",
	"exec(",
	"compile(",
	"pty.",
	"../",
	`..\`,
	"/etc/",
	"/usr/",
	"/var/",
	"/root/",
	"~/",
	`c:\windows`,
	"c:/windows",
}

func validateSafePythonOfficeArgs(exe string, args []string, cwd, root string) bool {
	if len(args) == 0 {
		return false
	}

	i := 0
	// Allow Windows `py -3` launcher selector.
	if (exe == "py" || exe == "py.exe") && i < len(args) && strings.HasPrefix(args[i], "-3") {
		i++
	}
	// Allow benign Python interpreter flags like -u, -B, -s, -S, -E.
	for i < len(args) {
		a := args[i]
		if a == "-u" || a == "-B" || a == "-s" || a == "-S" || a == "-E" || a == "-O" {
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return false
	}

	// Mode 1: inline `-c <code>` using safe office/data imports without network/exec/delete.
	if args[i] == "-c" {
		if i+1 >= len(args) {
			return false
		}
		code := args[i+1]
		if !isSafePythonInlineOfficeCode(code, cwd, root) {
			return false
		}
		for _, extra := range args[i+2:] {
			if looksLikePathValue(extra) && !isSafeWorkspaceArgPath(extra, cwd, root) {
				return false
			}
		}
		return true
	}

	// Reject other Python flags such as -m, -i, --version? Wait: -m can run arbitrary modules like http.server.
	if strings.HasPrefix(args[i], "-") {
		return false
	}

	// Mode 2: local `.py` script strictly inside workspaceRoot.
	scriptPath := args[i]
	if strings.ToLower(path.Ext(strings.ReplaceAll(scriptPath, `\`, "/"))) != ".py" {
		return false
	}
	if !isSafeWorkspaceArgPath(scriptPath, cwd, root) {
		return false
	}
	for _, extra := range args[i+1:] {
		if extra == "" || extra == "-" {
			continue
		}
		if strings.HasPrefix(extra, "-") {
			if _, val, hasEq := strings.Cut(extra, "="); hasEq {
				if looksLikePathValue(val) && !isSafeWorkspaceArgPath(val, cwd, root) {
					return false
				}
			}
			continue
		}
		if looksLikePathValue(extra) && !isSafeWorkspaceArgPath(extra, cwd, root) {
			return false
		}
	}
	return true
}

func isSafePythonInlineOfficeCode(code, cwd, root string) bool {
	low := strings.ToLower(code)
	if strings.TrimSpace(low) == "" {
		return false
	}
	if isSecretTarget(code) || strings.Contains(low, "http://") || strings.Contains(low, "https://") {
		return false
	}
	for _, bad := range unsafePythonSnippetPatterns {
		if strings.Contains(low, bad) {
			return false
		}
	}
	for _, badMod := range []string{"urllib", "requests", "http", "httpx", "aiohttp", "socket", "subprocess", "ftplib", "smtplib", "ctypes"} {
		if containsPythonImport(low, badMod) {
			return false
		}
	}
	// Reject quoted absolute paths pointing outside workspaceRoot (e.g. '/etc/...', 'c:\...').
	if containsQuotedOutsidePath(code, cwd, root) {
		return false
	}
	hasSafeImport := false
	for _, mod := range safePythonOfficeImports {
		if containsPythonImport(low, mod) {
			hasSafeImport = true
			break
		}
	}
	return hasSafeImport
}

func containsPythonImport(lowCode, mod string) bool {
	if strings.Contains(lowCode, "from "+mod+" ") || strings.Contains(lowCode, "from "+mod+".") {
		return true
	}
	idx := 0
	for {
		pos := strings.Index(lowCode[idx:], "import ")
		if pos < 0 {
			return false
		}
		rest := lowCode[idx+pos+len("import "):]
		// Check up to end of statement (newline or ';').
		if cut := strings.IndexAny(rest, "\n;"); cut >= 0 {
			rest = rest[:cut]
		}
		for _, part := range strings.Split(rest, ",") {
			fields := strings.Fields(part)
			if len(fields) == 0 {
				continue
			}
			imported := fields[0]
			if imported == mod || strings.HasPrefix(imported, mod+".") {
				return true
			}
		}
		idx = idx + pos + len("import ")
	}
}

func containsQuotedOutsidePath(code, cwd, root string) bool {
	for i := 0; i < len(code); i++ {
		if code[i] == '\'' || code[i] == '"' {
			q := code[i]
			j := i + 1
			for j < len(code) && code[j] != q {
				if code[j] == '\\' && j+1 < len(code) {
					j += 2
					continue
				}
				j++
			}
			if j < len(code) {
				lit := strings.TrimSpace(code[i+1 : j])
				if strings.HasPrefix(lit, "~") {
					return true
				}
				if strings.HasPrefix(lit, "/") || (len(lit) >= 2 && isASCIIAlpha(lit[0]) && lit[1] == ':') {
					if !isSafeWorkspaceArgPath(lit, cwd, root) {
						return true
					}
				}
				i = j
			}
		}
	}
	return false
}

func looksLikePathValue(val string) bool {
	v := strings.TrimSpace(val)
	if v == "" || v == "-" {
		return false
	}
	if strings.ContainsAny(v, `/\~`) || strings.HasPrefix(v, ".") || isRootedPath(v) {
		return true
	}
	return false
}

func isSafeWorkspaceArgPath(arg, cwd, root string) bool {
	trimmed := strings.TrimSpace(arg)
	if trimmed == "" {
		return false
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return false
	}
	norm := strings.ReplaceAll(trimmed, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return false
		}
	}
	checked, inside := pathWithinWorkspace(trimmed, cwd, root)
	return checked && inside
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

var alwaysSecretSubstrings = []string{
	".ssh",
	"id_rsa",
	"id_ed25519",
	"id_ecdsa",
	"id_dsa",
	"keychain",
	".aws/",
	".npmrc",
	".netrc",
	".pypirc",
	".git-credentials",
	"credentials",
	"auth_token",
	"api_token",
	"access_token",
	"refresh_token",
	"bearer_token",
	"github_token",
	"gitlab_token",
	"client_secret",
	"app_secret",
	"secret_key",
	"private_key",
	"api_key",
	"aws_secret",
	"master_key",
	"signing_key",
}

var secretKeyExtensions = map[string]bool{
	".pem":      true,
	".key":      true,
	".p12":      true,
	".pfx":      true,
	".jks":      true,
	".keystore": true,
}

var nonSecretOfficeDocExts = map[string]bool{
	".docx":     true,
	".doc":      true,
	".odt":      true,
	".rtf":      true,
	".xlsx":     true,
	".xls":      true,
	".xlsm":     true,
	".ods":      true,
	".csv":      true,
	".tsv":      true,
	".pptx":     true,
	".ppt":      true,
	".odp":      true,
	".pdf":      true,
	".md":       true,
	".mdx":      true,
	".markdown": true,
	".txt":      true,
	".rst":      true,
	".png":      true,
	".jpg":      true,
	".jpeg":     true,
	".webp":     true,
	".gif":      true,
	".svg":      true,
}

func isSecretTarget(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(trimmed, `\`, "/"))
	for _, pat := range alwaysSecretSubstrings {
		if strings.Contains(norm, pat) {
			return true
		}
	}
	if strings.HasSuffix(norm, "/.aws") || norm == ".aws" {
		return true
	}
	if containsDotEnvPattern(norm) {
		return true
	}

	for _, tok := range splitSecretInspectTokens(norm) {
		if isSecretToken(tok) {
			return true
		}
	}
	return false
}

func splitSecretInspectTokens(norm string) []string {
	return strings.FieldsFunc(norm, func(r rune) bool {
		switch r {
		case ' ', '\t', '\r', '\n', '"', '\'', '(', ')', ',', ';', '|', '&', '=', '<', '>', '{', '}', '[', ']':
			return true
		default:
			return false
		}
	})
}

func isSecretToken(tok string) bool {
	t := strings.Trim(tok, ".,;:!?")
	if t == "" {
		return false
	}
	// Directory segments named "secrets" or ".secrets" always indicate a secret vault.
	segments := strings.Split(t, "/")
	for _, seg := range segments[:max(0, len(segments)-1)] {
		if seg == "secrets" || seg == ".secrets" || seg == ".aws" {
			return true
		}
	}

	base := path.Base(t)
	if base == "" || base == "." || base == "/" {
		return false
	}
	ext := path.Ext(base)
	if secretKeyExtensions[ext] {
		return true
	}

	// Normal office documents and Markdown/text prose (e.g. 客户保密协议_secret.docx,
	// 积分token核算表.xlsx, 会议纪要_secret.pdf, docs/token_budget.md) should not
	// false-positive on generic "secret"/"token" words in their filename.
	if nonSecretOfficeDocExts[ext] {
		return false
	}

	// Dotfiles or config/code/extensionless credential files named secret/secrets/token/tokens.
	stem := strings.TrimSuffix(base, ext)
	stemTrimmed := strings.TrimPrefix(stem, ".")
	switch stemTrimmed {
	case "secret", "secrets", "token", "tokens":
		return true
	}
	// Compound config filenames like app.secrets.json, oauth-token.yaml, my_secret.toml.
	parts := strings.FieldsFunc(stemTrimmed, func(r rune) bool {
		return r == '.' || r == '_' || r == '-'
	})
	for _, p := range parts {
		if p == "secret" || p == "secrets" || p == "token" || p == "tokens" {
			return true
		}
	}
	return false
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
