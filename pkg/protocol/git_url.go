package protocol

import (
	"net"
	"net/url"
	"strings"
	"unicode"
)

// GitCloneURLInfo holds parsed metadata for a remote Git repository URL accepted by project.open.
type GitCloneURLInfo struct {
	// CloneURL is the trimmed, normalized remote URL safe to pass to `git clone -- <CloneURL>`.
	CloneURL string
	// CanonicalKey is a stable, credential-free identity key used to deduplicate cloned repos.
	// Example: "https://github.com/xinghe98/skein" or "ssh://github.com/xinghe98/skein".
	CanonicalKey string
	// RepoName is the sanitized leaf repository name (without trailing ".git").
	RepoName string
	// Scheme is one of "https", "http", "ssh", "git", or "scp".
	Scheme string
	// Host is the lowercase host (including non-empty port if present).
	Host string
	// Path is the repository path with leading/trailing slashes and trailing ".git" removed.
	Path string
}

// SanitizedDisplayURL returns a credential-free URL suitable for UI messages and error args.
func (g GitCloneURLInfo) SanitizedDisplayURL() string {
	raw := strings.TrimSpace(g.CloneURL)
	if raw == "" {
		return ""
	}
	if g.Scheme == "scp" {
		// SCP-like syntax (user@host:path) never carries HTTP passwords; keep as-is.
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return raw
	}
	if u.User != nil {
		// Drop password/token credentials from userinfo; keep non-secret username like "git" for ssh://.
		if g.Scheme == "ssh" {
			if user := u.User.Username(); user != "" {
				u.User = url.User(user)
			} else {
				u.User = nil
			}
		} else {
			u.User = nil
		}
	}
	return u.String()
}

// IsGitCloneURL reports whether raw is a supported remote Git repository URL.
func IsGitCloneURL(raw string) bool {
	_, ok := ParseGitCloneURL(raw)
	return ok
}

// ParseGitCloneURL parses and validates a remote Git repository URL.
//
// Supported forms:
//   - https://host/owner/repo[.git]
//   - http://host[:port]/owner/repo[.git]
//   - ssh://[user@]host[:port]/owner/repo[.git]
//   - git://host[:port]/owner/repo[.git]
//   - SCP-like SSH: user@host:owner/repo[.git] (e.g. git@github.com:org/repo.git)
//
// Local paths (POSIX, Windows drive paths like C:\repo or C:/repo, UNC \\host\share,
// ~/repo, ./repo), git ext::/fd:: helpers, file:// URLs, and inputs with whitespace,
// control characters, backslashes, or leading '-' are strictly rejected.
func ParseGitCloneURL(raw string) (GitCloneURLInfo, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return GitCloneURLInfo{}, false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) || r == '\\' {
			return GitCloneURLInfo{}, false
		}
	}

	if idx := strings.Index(trimmed, "://"); idx > 0 {
		return parseSchemeGitURL(trimmed, strings.ToLower(trimmed[:idx]))
	}
	return parseSCPGitURL(trimmed)
}

func parseSchemeGitURL(trimmed, scheme string) (GitCloneURLInfo, bool) {
	switch scheme {
	case "https", "http", "ssh", "git":
	default:
		return GitCloneURLInfo{}, false
	}

	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return GitCloneURLInfo{}, false
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	hostname := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || hostname == "" || strings.HasPrefix(hostname, "-") {
		return GitCloneURLInfo{}, false
	}
	if !isValidGitHost(hostname) {
		return GitCloneURLInfo{}, false
	}

	// Drop browser fragments (e.g. #readme) on http(s) URLs.
	if (scheme == "https" || scheme == "http") && u.Fragment != "" {
		u.Fragment = ""
		u.RawFragment = ""
	}
	rawPath := strings.TrimSpace(u.Path)
	cleanPath := strings.Trim(rawPath, "/")
	if cleanPath == "" || cleanPath == "." || cleanPath == ".." {
		return GitCloneURLInfo{}, false
	}
	if strings.Contains(cleanPath, "..") {
		for _, seg := range strings.Split(cleanPath, "/") {
			if seg == ".." {
				return GitCloneURLInfo{}, false
			}
		}
	}

	// Normalize trailing slash on CloneURL while preserving explicit .git if given.
	u.Path = "/" + cleanPath
	cloneURL := u.String()

	normPath := stripTrailingGitSuffix(cleanPath)
	if normPath == "" {
		return GitCloneURLInfo{}, false
	}

	canonScheme := scheme
	repoName := extractRepoNameFromGitPath(normPath)
	return GitCloneURLInfo{
		CloneURL:     cloneURL,
		CanonicalKey: canonScheme + "://" + host + "/" + normPath,
		RepoName:     repoName,
		Scheme:       scheme,
		Host:         host,
		Path:         normPath,
	}, true
}

func parseSCPGitURL(trimmed string) (GitCloneURLInfo, bool) {
	// Require explicit user@host:path so Windows drive letters (C:foo), host:port
	// (localhost:8080), and arbitrary local colons are never misclassified as Git URLs.
	atIdx := strings.IndexByte(trimmed, '@')
	if atIdx <= 0 {
		return GitCloneURLInfo{}, false
	}
	user := trimmed[:atIdx]
	rest := trimmed[atIdx+1:]
	colonIdx := strings.IndexByte(rest, ':')
	if colonIdx <= 0 || colonIdx >= len(rest)-1 {
		return GitCloneURLInfo{}, false
	}
	host := strings.ToLower(rest[:colonIdx])
	repoPath := rest[colonIdx+1:]

	if !isValidSCPUser(user) || !isValidGitHost(host) {
		return GitCloneURLInfo{}, false
	}
	if strings.HasPrefix(repoPath, "//") {
		return GitCloneURLInfo{}, false
	}
	cleanPath := strings.Trim(repoPath, "/")
	if cleanPath == "" || cleanPath == "." || cleanPath == ".." {
		return GitCloneURLInfo{}, false
	}
	for _, seg := range strings.Split(cleanPath, "/") {
		if seg == ".." {
			return GitCloneURLInfo{}, false
		}
	}

	normPath := stripTrailingGitSuffix(cleanPath)
	if normPath == "" {
		return GitCloneURLInfo{}, false
	}

	// Preserve leading slash if user explicitly wrote git@host:/srv/git/repo.git.
	normalizedClonePath := strings.TrimRight(repoPath, "/")
	if normalizedClonePath == "" {
		return GitCloneURLInfo{}, false
	}
	cloneURL := user + "@" + rest[:colonIdx] + ":" + normalizedClonePath

	return GitCloneURLInfo{
		CloneURL:     cloneURL,
		CanonicalKey: "ssh://" + host + "/" + normPath,
		RepoName:     extractRepoNameFromGitPath(normPath),
		Scheme:       "scp",
		Host:         host,
		Path:         normPath,
	}, true
}

func isValidSCPUser(user string) bool {
	if user == "" || strings.HasPrefix(user, "-") {
		return false
	}
	for _, r := range user {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

func isValidGitHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "-") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	h := host
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	if strings.Contains(h, ":") {
		return net.ParseIP(h) != nil
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func stripTrailingGitSuffix(path string) string {
	trimmed := strings.Trim(path, "/")
	if strings.EqualFold(trimmed, ".git") {
		return ""
	}
	if len(trimmed) > 4 && strings.EqualFold(trimmed[len(trimmed)-4:], ".git") {
		trimmed = strings.TrimRight(trimmed[:len(trimmed)-4], "/")
	}
	return trimmed
}

func extractRepoNameFromGitPath(normPath string) string {
	parts := strings.Split(strings.Trim(normPath, "/"), "/")
	leaf := ""
	for i := len(parts) - 1; i >= 0; i-- {
		if p := strings.TrimSpace(parts[i]); p != "" {
			leaf = p
			break
		}
	}
	leaf = stripTrailingGitSuffix(leaf)
	if decoded, err := url.PathUnescape(leaf); err == nil && strings.TrimSpace(decoded) != "" {
		leaf = strings.TrimSpace(decoded)
	}
	var b strings.Builder
	for _, r := range leaf {
		switch {
		case r < 0x20 || r == 0x7f || r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Trim(b.String(), ". -")
	if clean == "" || clean == "." || clean == ".." {
		return "repo"
	}
	return clean
}
