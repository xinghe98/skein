package protocol

import "testing"

func TestParseGitCloneURLValidForms(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantScheme   string
		wantRepoName string
		wantCanon    string
		wantCloneURL string
		wantDisplay  string
	}{
		{
			name:         "HTTPS with .git",
			raw:          "https://github.com/xinghe98/skein.git",
			wantScheme:   "https",
			wantRepoName: "skein",
			wantCanon:    "https://github.com/xinghe98/skein",
			wantCloneURL: "https://github.com/xinghe98/skein.git",
			wantDisplay:  "https://github.com/xinghe98/skein.git",
		},
		{
			name:         "HTTPS without .git and trailing slash plus fragment",
			raw:          "  https://GitHub.com/xinghe98/skein/#readme  ",
			wantScheme:   "https",
			wantRepoName: "skein",
			wantCanon:    "https://github.com/xinghe98/skein",
			wantCloneURL: "https://GitHub.com/xinghe98/skein",
			wantDisplay:  "https://GitHub.com/xinghe98/skein",
		},
		{
			name:         "HTTPS with embedded credentials redacts secret in display and canonical key",
			raw:          "https://oauth2:ghp_supersecret@github.com/org/private-repo.git",
			wantScheme:   "https",
			wantRepoName: "private-repo",
			wantCanon:    "https://github.com/org/private-repo",
			wantCloneURL: "https://oauth2:ghp_supersecret@github.com/org/private-repo.git",
			wantDisplay:  "https://github.com/org/private-repo.git",
		},
		{
			name:         "HTTP with custom port",
			raw:          "http://127.0.0.1:8080/team/demo-repo.git",
			wantScheme:   "http",
			wantRepoName: "demo-repo",
			wantCanon:    "http://127.0.0.1:8080/team/demo-repo",
			wantCloneURL: "http://127.0.0.1:8080/team/demo-repo.git",
			wantDisplay:  "http://127.0.0.1:8080/team/demo-repo.git",
		},
		{
			name:         "HTTP with IPv6 loopback",
			raw:          "http://[::1]:8080/demo.git",
			wantScheme:   "http",
			wantRepoName: "demo",
			wantCanon:    "http://[::1]:8080/demo",
			wantCloneURL: "http://[::1]:8080/demo.git",
			wantDisplay:  "http://[::1]:8080/demo.git",
		},
		{
			name:         "SCP SSH syntax",
			raw:          "git@github.com:xinghe98/skein.git",
			wantScheme:   "scp",
			wantRepoName: "skein",
			wantCanon:    "ssh://github.com/xinghe98/skein",
			wantCloneURL: "git@github.com:xinghe98/skein.git",
			wantDisplay:  "git@github.com:xinghe98/skein.git",
		},
		{
			name:         "SCP SSH syntax without .git and nested group",
			raw:          "git@gitlab.example.com:group/sub/my-service/",
			wantScheme:   "scp",
			wantRepoName: "my-service",
			wantCanon:    "ssh://gitlab.example.com/group/sub/my-service",
			wantCloneURL: "git@gitlab.example.com:group/sub/my-service",
			wantDisplay:  "git@gitlab.example.com:group/sub/my-service",
		},
		{
			name:         "SSH URL matches SCP canonical key",
			raw:          "ssh://git@github.com/xinghe98/skein.git",
			wantScheme:   "ssh",
			wantRepoName: "skein",
			wantCanon:    "ssh://github.com/xinghe98/skein",
			wantCloneURL: "ssh://git@github.com/xinghe98/skein.git",
			wantDisplay:  "ssh://git@github.com/xinghe98/skein.git",
		},
		{
			name:         "git:// URL",
			raw:          "git://git.example.org/pub/core.git",
			wantScheme:   "git",
			wantRepoName: "core",
			wantCanon:    "git://git.example.org/pub/core",
			wantCloneURL: "git://git.example.org/pub/core.git",
			wantDisplay:  "git://git.example.org/pub/core.git",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := ParseGitCloneURL(tc.raw)
			if !ok {
				t.Fatalf("ParseGitCloneURL(%q) = false, want true", tc.raw)
			}
			if !IsGitCloneURL(tc.raw) {
				t.Fatalf("IsGitCloneURL(%q) = false, want true", tc.raw)
			}
			if info.Scheme != tc.wantScheme {
				t.Errorf("Scheme = %q, want %q", info.Scheme, tc.wantScheme)
			}
			if info.RepoName != tc.wantRepoName {
				t.Errorf("RepoName = %q, want %q", info.RepoName, tc.wantRepoName)
			}
			if info.CanonicalKey != tc.wantCanon {
				t.Errorf("CanonicalKey = %q, want %q", info.CanonicalKey, tc.wantCanon)
			}
			if info.CloneURL != tc.wantCloneURL {
				t.Errorf("CloneURL = %q, want %q", info.CloneURL, tc.wantCloneURL)
			}
			if got := info.SanitizedDisplayURL(); got != tc.wantDisplay {
				t.Errorf("SanitizedDisplayURL() = %q, want %q", got, tc.wantDisplay)
			}
		})
	}
}

func TestParseGitCloneURLRejectsPathsAndUnsafeInputs(t *testing.T) {
	rejected := []string{
		"",
		"   ",
		"/Users/dev/skein",
		"~/projects/skein",
		"./skein",
		"../skein",
		`C:\Users\dev\skein`,
		"C:/Users/dev/skein",
		"D:repo",
		`\\server\share\repo`,
		"file:///tmp/repo.git",
		"ext::sh -c id",
		"fd::17/repo",
		"--upload-pack=evil https://github.com/org/repo.git",
		"-oProxyCommand=evil@host:org/repo.git",
		"https://github.com/",
		"https://github.com/.git",
		"https://github.com/org/../secret",
		"https://github.com/org/repo with space",
		"git@github.com:org/repo with space.git",
		"git@github.com:",
		"git@github.com:..",
		"git@github.com:a\\b",
		"user@example.com",
		"localhost:8080",
		"https://-badhost/org/repo.git",
		"git@-badhost:org/repo.git",
	}
	for _, raw := range rejected {
		if info, ok := ParseGitCloneURL(raw); ok {
			t.Errorf("ParseGitCloneURL(%q) unexpectedly matched: %+v", raw, info)
		}
	}
}
