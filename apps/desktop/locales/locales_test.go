package locales_test

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/xinghe98/skein/apps/desktop/locales"
)

func TestCatalogKeyParityAndNonEmpty(t *testing.T) {
	enKeys := readCatalogKeys(t, "en-US.json")
	zhKeys := readCatalogKeys(t, "zh-CN.json")

	for k, v := range enKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("en-US.json key %q has empty message", k)
		}
		if _, ok := zhKeys[k]; !ok {
			t.Errorf("zh-CN.json is missing key %q present in en-US.json", k)
		}
	}

	var extra []string
	for k, v := range zhKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("zh-CN.json key %q has empty message", k)
		}
		if _, ok := enKeys[k]; !ok {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Errorf("zh-CN.json contains extra keys not in en-US.json: %v", extra)
	}
}

func TestGeneratedCatalogSwitching(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	if got := en.SidebarSettings(); got != "Settings" {
		t.Fatalf("en-US SidebarSettings = %q, want %q", got, "Settings")
	}
	if got := zh.SidebarSettings(); got != "设置" {
		t.Fatalf("zh-CN SidebarSettings = %q, want %q", got, "设置")
	}
	if got := en.SettingsRowEditorCmdDesc(); !strings.Contains(got, "{file}") || !strings.Contains(got, "{line}") {
		t.Fatalf("en-US SettingsRowEditorCmdDesc = %q, want literal {file} and {line}", got)
	}
	if got := zh.SettingsRowEditorCmdDesc(); !strings.Contains(got, "{file}") || !strings.Contains(got, "{line}") {
		t.Fatalf("zh-CN SettingsRowEditorCmdDesc = %q, want literal {file} and {line}", got)
	}
	if got := en.TimelineFilesChangedChip(2, 138, 7); !strings.Contains(got, "2 files changed") {
		t.Fatalf("en-US plural formatting unexpected: %q", got)
	}
	if got := zh.TimelineFilesChangedChip(2, 138, 7); !strings.Contains(got, "2 个文件变更") {
		t.Fatalf("zh-CN plural formatting unexpected: %q", got)
	}
	if got := zh.ErrWorktreeConflict("feat/wss"); !strings.Contains(got, "feat/wss") {
		t.Fatalf("zh-CN ErrWorktreeConflict unexpected: %q", got)
	}
	if got := en.ImeCapsuleGuard(); !strings.Contains(got, "ASCII") {
		t.Fatalf("en-US ImeCapsuleGuard unexpected: %q", got)
	}
	if got := en.DiagBannerTitle("config.toml", 4, 12, "bad enum"); !strings.Contains(got, "config.toml:4:12") {
		t.Fatalf("en-US DiagBannerTitle unexpected: %q", got)
	}
	if got := zh.DiagBannerTitle("config.toml", 4, 12, "bad enum"); !strings.Contains(got, "config.toml:4:12") {
		t.Fatalf("zh-CN DiagBannerTitle unexpected: %q", got)
	}
	if got := en.SecurityModalTitle(); got == "" || zh.SecurityModalTitle() == "" {
		t.Fatalf("expected non-empty security modal titles")
	}
	if got := en.RemoteChannelRelayFallback(); !strings.Contains(got, "E2EE") {
		t.Fatalf("en-US RemoteChannelRelayFallback unexpected: %q", got)
	}
	if got := zh.FlashPrompt("ssh", 0); !strings.Contains(got, "0 个匹配") {
		t.Fatalf("zh-CN FlashPrompt unexpected: %q", got)
	}
	if got := en.FlashPrompt("ssh", 1); !strings.Contains(got, "1 match") {
		t.Fatalf("en-US FlashPrompt unexpected: %q", got)
	}
	if got := zh.HeaderOpenEditor("cursor"); !strings.Contains(got, "cursor") {
		t.Fatalf("zh-CN HeaderOpenEditor unexpected: %q", got)
	}
}

func TestCatalogContainsNoTelemetryMarketingCopy(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)(telemetry|0tel|零遥测|无遥测)`)
	for _, filename := range []string{"en-US.json", "zh-CN.json"} {
		keys := readCatalogKeys(t, filename)
		for k, v := range keys {
			if forbidden.MatchString(v) {
				t.Errorf("%s key %q contains forbidden telemetry marketing copy: %q", filename, k, v)
			}
		}
	}
}

func readCatalogKeys(t *testing.T, filename string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read %s: %v", filename, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal %s: %v", filename, err)
	}
	out := make(map[string]string, len(doc))
	for k, v := range doc {
		if strings.HasPrefix(k, "@") {
			continue
		}
		var msg string
		if err := json.Unmarshal(v, &msg); err != nil {
			t.Fatalf("%s key %q is not a string message: %v", filename, k, err)
		}
		out[k] = msg
	}
	return out
}
