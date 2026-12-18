package adapter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestValidateAntigravityUpdateArgsCompliance(t *testing.T) {
	if err := ValidateAntigravityUpdateArgs(AntigravityUpdateArgs(), false); err != nil {
		t.Fatalf("expected default agy update args to pass, got %v", err)
	}
	for _, bad := range [][]string{{"-p"}, {"--print"}, {"--prompt=hi"}, {"update", "-p"}} {
		if err := ValidateAntigravityUpdateArgs(bad, true); err == nil {
			t.Fatalf("expected Antigravity compliance violation for %v", bad)
		}
	}
	if _, err := BuildCustomUpgradePlan(protocol.HarnessAntigravity, []string{"agy", "--print"}); err == nil {
		t.Fatalf("expected BuildCustomUpgradePlan to reject agy --print")
	}
}

func TestParseCLIUpdateCheckOutput(t *testing.T) {
	droidOut := "Droid Update\nCurrent version: 1.17.2\n\nChecking for updates...\n! Update available: 1.37.0\n\nRun `droid update` without --check to install the update.\n"
	res := ParseCLIUpdateCheckOutput("1.17.2", droidOut)
	if res.Status != protocol.HarnessUpdateCheckAvailable || res.LatestVersion != "1.37.0" {
		t.Fatalf("unexpected droid parse: %+v", res)
	}

	ternOut := `C:\Users\mysta\AppData\Local\Tern\omp\bin\omp.exe is installed and kept up to date by Tern; update it from Tern.`
	res = ParseCLIUpdateCheckOutput("omp/19.1.1", ternOut)
	if res.Status != protocol.HarnessUpdateCheckUnsupported {
		t.Fatalf("expected unsupported for Tern-managed omp, got %+v", res)
	}

	upToDateOut := "You are already on the latest version (1.37.0)."
	res = ParseCLIUpdateCheckOutput("1.37.0", upToDateOut)
	if res.Status != protocol.HarnessUpdateCheckUpToDate {
		t.Fatalf("expected up_to_date, got %+v", res)
	}
}

func TestDetectCodexPackageManager(t *testing.T) {
	cases := []struct {
		goos   string
		path   string
		method string
		cmd    string
	}{
		{"windows", `C:\Users\alice\scoop\apps\nodejs-lts\current\bin\codex.cmd`, "npm", "npm"},
		{"windows", `C:\Users\alice\AppData\Roaming\npm\codex.cmd`, "npm", "npm"},
		{"windows", `C:\Users\alice\scoop\shims\codex.exe`, "scoop", "scoop"},
		{"darwin", `/opt/homebrew/bin/codex`, "brew", "brew"},
		{"linux", `/home/alice/.bun/bin/codex`, "bun", "bun"},
		{"linux", `/home/alice/.local/share/pnpm/codex`, "pnpm", "pnpm"},
	}
	for _, tc := range cases {
		m, cmd, _ := DetectCodexPackageManager(tc.goos, tc.path)
		if m != tc.method || cmd != tc.cmd {
			t.Fatalf("DetectCodexPackageManager(%s, %s) = (%s, %s), want (%s, %s)", tc.goos, tc.path, m, cmd, tc.method, tc.cmd)
		}
	}
}

func TestFetchNPMRegistryLatestVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/@openai/codex/latest" {
			_, _ = w.Write([]byte(`{"name":"@openai/codex","version":"0.180.0"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	origURL := npmRegistryBaseURL
	origClient := npmRegistryHTTPClient
	npmRegistryBaseURL = srv.URL
	npmRegistryHTTPClient = srv.Client()
	defer func() {
		npmRegistryBaseURL = origURL
		npmRegistryHTTPClient = origClient
	}()

	ver, err := FetchNPMRegistryLatestVersion(context.Background(), "@openai/codex")
	if err != nil {
		t.Fatalf("FetchNPMRegistryLatestVersion error: %v", err)
	}
	if ver != "0.180.0" {
		t.Fatalf("got version %q, want 0.180.0", ver)
	}
	res := EvaluateRegistryUpdateCheck("0.172.0", ver)
	if res.Status != protocol.HarnessUpdateCheckAvailable || res.LatestVersion != "0.180.0" {
		t.Fatalf("unexpected registry eval: %+v", res)
	}
}
