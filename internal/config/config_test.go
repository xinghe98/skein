package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDefaultsAndHotReloadRollbackWithDiagnostics(t *testing.T) {
	home := t.TempDir()

	mgr, diags, err := config.NewManager(home)
	if err != nil {
		t.Fatalf("NewManager without config.toml: %v (diags=%+v)", err, diags)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for default config, got %+v", diags)
	}

	snap0 := mgr.Current()
	if snap0.Config.Language != "auto" ||
		snap0.Config.Theme != "Dusk Light" ||
		!snap0.Config.VimMode ||
		snap0.Config.Preset != "qwerty-hjkl" ||
		snap0.Config.MatchMode != "logical" ||
		snap0.Config.SubmitFocus != "timeline" ||
		snap0.Config.IMEMode != "remember" ||
		snap0.Config.Editor != "nvim" ||
		snap0.Config.Layout.SidebarWidth != 248 ||
		snap0.Config.Layout.RightPanelWidth != 440 ||
		snap0.Config.Layout.TerminalHeight != 210 ||
		snap0.Config.Layout.Statusbar != "minimal" ||
		snap0.Config.Daemon.LoopbackListen != "127.0.0.1:0" {
		t.Fatalf("unexpected defaults: %+v", snap0.Config)
	}

	var callbackDiags []config.Diagnostic
	callbackCalls := 0
	mgr.OnDiagnostics(func(d []config.Diagnostic) {
		callbackCalls++
		callbackDiags = d
	})

	// 1. Write valid config.toml and reload.
	cfgPath := filepath.Join(home, config.ConfigFileName)
	validTOML := `# skein user config
language = "zh-CN"
theme = "Everforest"
vim_mode = false
preset = "colemak-neui"
ime_mode = "off_on_normal"
editor = "nvim +{line} {file}"

[layout]
sidebar_width = 280.0
right_panel_width = 480.0
terminal_height = 240.0
statusbar = "lualine"
show_tabline = true

[daemon]
loopback_listen = "127.0.0.1:18971"
wss_listen = "100.84.12.9:49280"
wss_public_url = "wss://home.example.net:49280/ws"
relay_url = "https://relay.example.net"
relay_key = "test-reg-key"
relay_auto_bind = true
apns_key_path = "~/.skein/AuthKey_ABC1234567.p8"
apns_key_id = "ABC1234567"
apns_team_id = "TEAM123456"
apns_topic = "io.github.xinghe98.skein"

[harnesses.agy]
binary = "/usr/local/bin/agy"
`
	if err := os.WriteFile(cfgPath, []byte(validTOML), 0o600); err != nil {
		t.Fatalf("write valid config.toml: %v", err)
	}

	snap1, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload valid config failed: err=%v diags=%+v", err, diags)
	}
	if snap1.Config.Language != "zh-CN" || snap1.Config.VimMode || snap1.Config.Preset != "colemak-neui" || snap1.Config.Layout.Statusbar != "lualine" {
		t.Fatalf("unexpected reloaded config: %+v", snap1.Config)
	}
	if snap1.Config.Daemon.RelayURL != "https://relay.example.net" ||
		snap1.Config.Daemon.RelayKey != "test-reg-key" ||
		!snap1.Config.Daemon.RelayAutoBind ||
		snap1.Config.Daemon.WSSPublicURL != "wss://home.example.net:49280/ws" ||
		snap1.Config.Daemon.APNSKeyPath != "~/.skein/AuthKey_ABC1234567.p8" ||
		snap1.Config.Daemon.APNSKeyID != "ABC1234567" ||
		snap1.Config.Daemon.APNSTeamID != "TEAM123456" ||
		snap1.Config.Daemon.APNSTopic != "io.github.xinghe98.skein" {
		t.Fatalf("unexpected daemon relay/wss/apns config: %+v", snap1.Config.Daemon)
	}
	if callbackCalls != 1 || len(callbackDiags) != 0 {
		t.Fatalf("expected clean OnDiagnostics callback, calls=%d diags=%+v", callbackCalls, callbackDiags)
	}

	// 2. Introduce a TOML syntax error at line 3 and verify previous valid Snapshot is retained.
	syntaxErrTOML := `language = "en-US"
theme = "Gruvbox"
preset = [unclosed
`
	if err := os.WriteFile(cfgPath, []byte(syntaxErrTOML), 0o600); err != nil {
		t.Fatalf("write broken syntax config.toml: %v", err)
	}

	snapAfterSyntaxErr, diags, err := mgr.Reload()
	if err == nil {
		t.Fatal("expected error when reloading malformed TOML")
	}
	if len(diags) != 1 {
		t.Fatalf("expected 1 syntax diagnostic, got %+v", diags)
	}
	if diags[0].Line != 3 || diags[0].Column < 1 || diags[0].File != cfgPath {
		t.Fatalf("expected syntax diagnostic on line 3 of %q, got %+v", cfgPath, diags[0])
	}
	if mgr.Current() != snap1 || snapAfterSyntaxErr != snap1 {
		t.Fatal("expected Manager to atomically retain previous valid Snapshot on TOML syntax error")
	}
	if len(callbackDiags) != 1 || callbackDiags[0].Line != 3 {
		t.Fatalf("expected OnDiagnostics to receive line 3 diagnostic, got %+v", callbackDiags)
	}

	// 3. Introduce a semantic enum validation error at line 5 (layout.statusbar) and verify rollback.
	semanticErrTOML := `language = "en-US"
preset = "qwerty-hjkl"

[layout]
statusbar = "rainbow"
`
	if err := os.WriteFile(cfgPath, []byte(semanticErrTOML), 0o600); err != nil {
		t.Fatalf("write invalid enum config.toml: %v", err)
	}

	snapAfterEnumErr, diags, err := mgr.Reload()
	if err == nil {
		t.Fatal("expected semantic validation error for invalid statusbar enum")
	}
	if len(diags) != 1 {
		t.Fatalf("expected 1 enum diagnostic, got %+v", diags)
	}
	if diags[0].Line != 5 || diags[0].Column != 13 || diags[0].Code != config.DiagCodeInvalidEnum {
		t.Fatalf("expected enum diagnostic at line 5 col 13, got %+v", diags[0])
	}
	if mgr.Current().Config.Language != "zh-CN" || snapAfterEnumErr != snap1 {
		t.Fatal("expected Manager to retain previous valid Snapshot on semantic validation failure")
	}
	// 5. Clean reload with ime_mode = "always_off" and valid default_harness/default_env_mode succeeds with 0 diagnostics.
	alwaysOffTOML := `language = "en-US"
theme = "Skein Dark"
preset = "qwerty-hjkl"
ime_mode = "always_off"
default_harness = "omp"
default_env_mode = "worktree"
`
	if err := os.WriteFile(cfgPath, []byte(alwaysOffTOML), 0o600); err != nil {
		t.Fatalf("write always_off config.toml: %v", err)
	}
	snapAlwaysOff, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 || snapAlwaysOff.Config.IMEMode != "always_off" {
		t.Fatalf("Reload always_off config failed: err=%v diags=%+v cfg=%+v", err, diags, snapAlwaysOff.Config)
	}
}

func TestResolveHomeDirAndDaemonEndpointAtomicRoundTrip(t *testing.T) {
	customHome := filepath.Join(t.TempDir(), "custom-skein-home")
	t.Setenv("SKEIN_HOME", customHome)

	resolved, err := config.ResolveHomeDir()
	if err != nil {
		t.Fatalf("ResolveHomeDir: %v", err)
	}
	if resolved != customHome {
		t.Fatalf("ResolveHomeDir = %q, want %q", resolved, customHome)
	}

	started := time.Now().UTC().Truncate(time.Millisecond)
	ep1 := protocol.DaemonEndpointFile{
		PID:           4242,
		ListenAddr:    "127.0.0.1:18971",
		WSURL:         "ws://127.0.0.1:18971/ws",
		Token:         "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		DaemonVersion: "0.1.0-wave1",
		SchemaVersion: protocol.SchemaVersion,
		StartedAt:     started,
	}
	if err := config.WriteDaemonEndpoint(resolved, ep1); err != nil {
		t.Fatalf("WriteDaemonEndpoint(1): %v", err)
	}

	// Overwrite atomically a second time to verify Windows/Unix rename replacement.
	ep2 := ep1
	ep2.PID = 9999
	ep2.Token = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	if err := config.WriteDaemonEndpoint(resolved, ep2); err != nil {
		t.Fatalf("WriteDaemonEndpoint(2): %v", err)
	}

	got, err := config.ReadDaemonEndpoint(resolved)
	if err != nil {
		t.Fatalf("ReadDaemonEndpoint: %v", err)
	}
	if got.PID != 9999 || got.Token != ep2.Token || got.WSURL != ep2.WSURL {
		t.Fatalf("ReadDaemonEndpoint mismatch: got %+v, want %+v", got, ep2)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(resolved, config.DaemonEndpointFileName))
		if err != nil {
			t.Fatalf("stat daemon.json: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("daemon.json permissions = %#o, want 0600", perm)
		}
	}
}

func TestLayoutNotificationsAndApprovalConfigDefaultsAndValidation(t *testing.T) {
	home := t.TempDir()
	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}

	def := mgr.Current().Config
	if !def.Layout.InsetCards ||
		def.Layout.WideReading ||
		def.Layout.SidebarView != "projects" ||
		def.Layout.SidebarSort != "updated" ||
		def.Layout.DiffOrder != "smart" ||
		!def.Notifications.SoundEnabled ||
		!def.Notifications.SoundOnDone ||
		!def.Notifications.SoundOnInput ||
		!def.Notifications.SoundOnAttention ||
		def.Approval.Mode != "boundary" ||
		!def.Approval.AutoApproveWorkspaceWrites ||
		!def.Approval.AutoApproveSafeOfficeCommands ||
		!def.Approval.BackupBeforeOfficeOverwrite {
		t.Fatalf("unexpected new config defaults: layout=%+v notif=%+v approval=%+v",
			def.Layout, def.Notifications, def.Approval)
	}

	// Backward compatibility: legacy config.toml omitting all new keys loads cleanly with defaults preserved.
	cfgPath := filepath.Join(home, config.ConfigFileName)
	legacyTOML := `language = "en-US"
theme = "Skein Dark"
preset = "qwerty-hjkl"
ime_mode = "remember"

[layout]
sidebar_width = 260.0
statusbar = "minimal"
`
	if err := os.WriteFile(cfgPath, []byte(legacyTOML), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	snapLegacy, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload legacy config failed: err=%v diags=%+v", err, diags)
	}
	if !snapLegacy.Config.Layout.InsetCards ||
		snapLegacy.Config.Layout.WideReading ||
		snapLegacy.Config.Layout.SidebarView != "projects" ||
		snapLegacy.Config.Layout.SidebarSort != "updated" ||
		snapLegacy.Config.Layout.DiffOrder != "smart" ||
		!snapLegacy.Config.Notifications.SoundEnabled ||
		snapLegacy.Config.Approval.Mode != "boundary" ||
		!snapLegacy.Config.Approval.AutoApproveWorkspaceWrites ||
		!snapLegacy.Config.Approval.AutoApproveSafeOfficeCommands ||
		!snapLegacy.Config.Approval.BackupBeforeOfficeOverwrite {
		t.Fatalf("legacy config lost new defaults: %+v", snapLegacy.Config)
	}

	// Valid explicit overrides for all new sections & fields (including 6-mode sidebar classification & sort).
	for _, view := range []string{"projects", "attention", "status", "host", "harness", "recent"} {
		customTOML := `language = "zh-CN"
preset = "qwerty-hjkl"

[layout]
inset_cards = false
sidebar_view = "` + view + `"
sidebar_sort = "created"
diff_order = "alpha"

[notifications]
sound_enabled = true
sound_on_done = false
sound_on_input = true
sound_on_attention = false

[approval]
mode = "ask_all"
auto_approve_workspace_writes = false
`
		if err := os.WriteFile(cfgPath, []byte(customTOML), 0o600); err != nil {
			t.Fatalf("write custom config (%s): %v", view, err)
		}
		snapMode, modeDiags, modeErr := mgr.Reload()
		if modeErr != nil || len(modeDiags) != 0 {
			t.Fatalf("Reload custom config (%s) failed: err=%v diags=%+v", view, modeErr, modeDiags)
		}
		if snapMode.Config.Layout.SidebarView != view || snapMode.Config.Layout.SidebarSort != "created" {
			t.Fatalf("unexpected sidebar config for %s: %+v", view, snapMode.Config.Layout)
		}
	}

	customTOML := `language = "zh-CN"
preset = "qwerty-hjkl"

[layout]
inset_cards = false
sidebar_view = "attention"
sidebar_sort = "created"
diff_order = "alpha"

[notifications]
sound_enabled = true
sound_on_done = false
sound_on_input = true
sound_on_attention = false

[approval]
mode = "ask_all"
auto_approve_workspace_writes = false
`
	if err := os.WriteFile(cfgPath, []byte(customTOML), 0o600); err != nil {
		t.Fatalf("write custom config: %v", err)
	}
	snapCustom, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload custom config failed: err=%v diags=%+v", err, diags)
	}
	if snapCustom.Config.Layout.InsetCards ||
		snapCustom.Config.Layout.SidebarView != "attention" ||
		snapCustom.Config.Layout.SidebarSort != "created" ||
		snapCustom.Config.Layout.DiffOrder != "alpha" ||
		!snapCustom.Config.Notifications.SoundEnabled ||
		snapCustom.Config.Notifications.SoundOnDone ||
		!snapCustom.Config.Notifications.SoundOnInput ||
		snapCustom.Config.Notifications.SoundOnAttention ||
		snapCustom.Config.Approval.Mode != "ask_all" ||
		snapCustom.Config.Approval.AutoApproveWorkspaceWrites {
		t.Fatalf("unexpected custom config values: %+v", snapCustom.Config)
	}

	// Verify sidebar_sort = "manual" is accepted.
	manualTOML := `language = "en-US"

[layout]
sidebar_sort = "manual"
`
	if err := os.WriteFile(cfgPath, []byte(manualTOML), 0o600); err != nil {
		t.Fatalf("write manual sort config: %v", err)
	}
	snapManual, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 || snapManual.Config.Layout.SidebarSort != "manual" {
		t.Fatalf("expected manual sidebar_sort valid, got sort=%q err=%v diags=%+v", snapManual.Config.Layout.SidebarSort, err, diags)
	}

	// Invalid enum values for sidebar_view, sidebar_sort, diff_order, and approval.mode fail validation & retain snapManual.
	invalidTOML := `language = "en-US"

[layout]
sidebar_view = "kanban"
sidebar_sort = "alphabetical"
diff_order = "random"

[approval]
mode = "yolo"
`
	if err := os.WriteFile(cfgPath, []byte(invalidTOML), 0o600); err != nil {
		t.Fatalf("write invalid enum config: %v", err)
	}
	snapAfterInvalid, diags, err := mgr.Reload()
	if err == nil {
		t.Fatal("expected validation error for invalid layout/approval enums")
	}
	if len(diags) != 4 {
		t.Fatalf("expected 4 enum diagnostics, got %d (%+v)", len(diags), diags)
	}
	if diags[0].Line != 4 || diags[0].Code != config.DiagCodeInvalidEnum ||
		diags[1].Line != 5 || diags[1].Code != config.DiagCodeInvalidEnum ||
		diags[2].Line != 6 || diags[2].Code != config.DiagCodeInvalidEnum ||
		diags[3].Line != 9 || diags[3].Code != config.DiagCodeInvalidEnum {
		t.Fatalf("unexpected enum diagnostic coordinates: %+v", diags)
	}
	if snapAfterInvalid != snapManual || mgr.Current() != snapManual {
		t.Fatal("expected Manager to preserve previous valid Snapshot on invalid new enum fields")
	}
}

func TestMatchModeSubmitFocusUnknownKeysHarnessesAndDefaultTemplates(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	// 1. DefaultConfigTOML() writes and reloads cleanly with 0 diagnostics and matches DefaultConfig().
	if err := os.WriteFile(cfgPath, []byte(config.DefaultConfigTOML()), 0o600); err != nil {
		t.Fatalf("write DefaultConfigTOML: %v", err)
	}
	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager with DefaultConfigTOML failed: err=%v diags=%+v", err, diags)
	}
	baseSnap := mgr.Current()
	if baseSnap.Config.MatchMode != "logical" || baseSnap.Config.SubmitFocus != "timeline" {
		t.Fatalf("unexpected DefaultConfigTOML fields: match_mode=%q submit_focus=%q",
			baseSnap.Config.MatchMode, baseSnap.Config.SubmitFocus)
	}

	// Verify DefaultKeymapTOML() and DefaultHooksTOML() are valid TOML with expected schema keys.
	var keymapDoc struct {
		Preset          string `toml:"preset"`
		Leader          string `toml:"leader"`
		WhichKeyDelayMs int    `toml:"which_key_delay_ms"`
		TimeoutLenMs    int    `toml:"timeoutlen_ms"`
		MatchMode       string `toml:"match_mode"`
		Binds           []any  `toml:"bind"`
	}
	kmMD, err := toml.Decode(config.DefaultKeymapTOML(), &keymapDoc)
	if err != nil || len(kmMD.Undecoded()) != 0 {
		t.Fatalf("DefaultKeymapTOML decode failed: err=%v undecoded=%v", err, kmMD.Undecoded())
	}
	if keymapDoc.Preset != "qwerty-hjkl" || keymapDoc.Leader != "<Space>" || keymapDoc.TimeoutLenMs <= 0 || keymapDoc.MatchMode != "logical" {
		t.Fatalf("unexpected DefaultKeymapTOML values: %+v", keymapDoc)
	}

	var hooksDoc struct {
		Hooks []any `toml:"hook"`
	}
	hkMD, err := toml.Decode(config.DefaultHooksTOML(), &hooksDoc)
	if err != nil || len(hkMD.Undecoded()) != 0 {
		t.Fatalf("DefaultHooksTOML decode failed: err=%v undecoded=%v", err, hkMD.Undecoded())
	}

	// 2. Valid match_mode = "physical", submit_focus = "composer", and [harnesses.<name>] map entries.
	validPhysicalTOML := `language = "zh-CN"
preset = "colemak-neui"
match_mode = "physical"
submit_focus = "composer"

[harnesses.agy]
binary = "/opt/agy/bin/agy"

[harnesses.codex]
binary = "/opt/codex/bin/codex"

[harnesses.omp]
`
	if err := os.WriteFile(cfgPath, []byte(validPhysicalTOML), 0o600); err != nil {
		t.Fatalf("write validPhysicalTOML: %v", err)
	}
	snapPhysical, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload validPhysicalTOML failed: err=%v diags=%+v", err, diags)
	}
	if snapPhysical.Config.MatchMode != "physical" || snapPhysical.Config.SubmitFocus != "composer" {
		t.Fatalf("expected physical/composer, got %+v", snapPhysical.Config)
	}
	if got := config.HarnessBinary(snapPhysical.Config, "agy"); got != "/opt/agy/bin/agy" {
		t.Fatalf("HarnessBinary(agy) = %q, want /opt/agy/bin/agy", got)
	}
	if got := config.HarnessBinary(snapPhysical.Config, "antigravity"); got != "/opt/agy/bin/agy" {
		t.Fatalf("HarnessBinary(antigravity fallback) = %q, want /opt/agy/bin/agy", got)
	}
	if got := config.HarnessBinary(snapPhysical.Config, "codex"); got != "/opt/codex/bin/codex" {
		t.Fatalf("HarnessBinary(codex) = %q, want /opt/codex/bin/codex", got)
	}
	if got := config.HarnessBinary(snapPhysical.Config, "opencode"); got != "" {
		t.Fatalf("HarnessBinary(opencode unconfigured) = %q, want empty", got)
	}

	// Verify reverse alias fallback: [harnesses.antigravity] resolves for "agy".
	reverseAliasCfg := config.AppConfig{
		Harnesses: map[string]config.HarnessConfig{
			"antigravity": {Binary: "/custom/antigravity-agy"},
			"factory":     {Binary: "/custom/factory-droid"},
		},
	}
	if got := config.HarnessBinary(reverseAliasCfg, "agy"); got != "/custom/antigravity-agy" {
		t.Fatalf("HarnessBinary(agy from antigravity) = %q, want /custom/antigravity-agy", got)
	}
	if got := config.HarnessBinary(reverseAliasCfg, "droid"); got != "/custom/factory-droid" {
		t.Fatalf("HarnessBinary(droid from factory) = %q, want /custom/factory-droid", got)
	}

	// Verify default_harness = "droid" and [harnesses.droid] parse cleanly.
	droidTOML := `default_harness = "droid"

[harnesses.droid]
binary = "/opt/factory/bin/droid"
`
	if err := os.WriteFile(cfgPath, []byte(droidTOML), 0o600); err != nil {
		t.Fatalf("write droidTOML: %v", err)
	}
	snapDroid, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload droidTOML failed: err=%v diags=%+v", err, diags)
	}
	if snapDroid.Config.DefaultHarness != "droid" {
		t.Fatalf("expected DefaultHarness=droid, got %q", snapDroid.Config.DefaultHarness)
	}
	if got := config.HarnessBinary(snapDroid.Config, "droid"); got != "/opt/factory/bin/droid" {
		t.Fatalf("HarnessBinary(droid) = %q, want /opt/factory/bin/droid", got)
	}
	if got := config.HarnessBinary(snapDroid.Config, "factory"); got != "/opt/factory/bin/droid" {
		t.Fatalf("HarnessBinary(factory alias) = %q, want /opt/factory/bin/droid", got)
	}
	// Restore validPhysicalTOML so subsequent assertions see snapPhysical as the retained snapshot.
	if err := os.WriteFile(cfgPath, []byte(validPhysicalTOML), 0o600); err != nil {
		t.Fatalf("restore validPhysicalTOML: %v", err)
	}
	snapPhysical, diags, err = mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload restored validPhysicalTOML failed: err=%v diags=%+v", err, diags)
	}

	// 3. Invalid match_mode and submit_focus emit DiagCodeInvalidEnum and retain previous snapshot.
	invalidEnumsTOML := `language = "zh-CN"
match_mode = "scancode"
submit_focus = "sidebar"
`
	if err := os.WriteFile(cfgPath, []byte(invalidEnumsTOML), 0o600); err != nil {
		t.Fatalf("write invalidEnumsTOML: %v", err)
	}
	snapAfterEnumErr, diags, err := mgr.Reload()
	if err == nil || len(diags) != 2 {
		t.Fatalf("expected 2 enum diagnostics, got err=%v diags=%+v", err, diags)
	}
	if diags[0].Code != config.DiagCodeInvalidEnum || diags[0].Line != 2 ||
		diags[1].Code != config.DiagCodeInvalidEnum || diags[1].Line != 3 {
		t.Fatalf("unexpected enum diagnostics: %+v", diags)
	}
	if mgr.Current() != snapPhysical || snapAfterEnumErr != snapPhysical {
		t.Fatal("expected atomic rollback to snapPhysical on match_mode/submit_focus enum error")
	}

	// 4. Unknown keys at top-level, [layout], and [harnesses.<name>] emit DiagCodeUnknownKey with exact lines and roll back.
	unknownKeyTOML := `language = "en-US"
matc_mode = "logical"

[layout]
sidebra_width = 300.0

[harnesses.agy]
binray = "/usr/bin/agy"
`
	if err := os.WriteFile(cfgPath, []byte(unknownKeyTOML), 0o600); err != nil {
		t.Fatalf("write unknownKeyTOML: %v", err)
	}
	snapAfterUnknown, diags, err := mgr.Reload()
	if err == nil || len(diags) != 3 {
		t.Fatalf("expected 3 unknown-key diagnostics, got err=%v diags=%+v", err, diags)
	}
	if diags[0].Code != config.DiagCodeUnknownKey || diags[0].Line != 2 ||
		diags[1].Code != config.DiagCodeUnknownKey || diags[1].Line != 5 ||
		diags[2].Code != config.DiagCodeUnknownKey || diags[2].Line != 8 {
		t.Fatalf("unexpected unknown-key diagnostics: %+v", diags)
	}
	if mgr.Current() != snapPhysical || snapAfterUnknown != snapPhysical {
		t.Fatal("expected atomic rollback to snapPhysical on unknown key error")
	}

	// 5. Empty string "" for match_mode and submit_focus is explicitly allowed.
	emptyOptionalEnumTOML := `match_mode = ""
submit_focus = ""
`
	if err := os.WriteFile(cfgPath, []byte(emptyOptionalEnumTOML), 0o600); err != nil {
		t.Fatalf("write emptyOptionalEnumTOML: %v", err)
	}
	if _, diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload empty match_mode/submit_focus failed: err=%v diags=%+v", err, diags)
	}
}

func TestComposerSelectorConfigFieldsValidationAndNormalization(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}
	if def := mgr.Current().Config; def.DefaultModel != "" || def.DefaultEffort != "" || len(def.StarredModels) != 0 {
		t.Fatalf("expected empty composer defaults, got model=%q effort=%q starred=%v", def.DefaultModel, def.DefaultEffort, def.StarredModels)
	}

	// Valid defaults + deduplication & trimming of starred_models + case normalization of default_effort.
	validTOML := `default_harness = "codex"
default_model = "  gpt-5.3-codex  "
default_effort = " XHIGH "
starred_models = [" gpt-5.3-codex ", "", "anthropic/claude-opus-4-6", "gpt-5.3-codex", "  "]
`
	if err := os.WriteFile(cfgPath, []byte(validTOML), 0o600); err != nil {
		t.Fatalf("write validTOML: %v", err)
	}
	snapValid, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload valid selector config failed: err=%v diags=%+v", err, diags)
	}
	if snapValid.Config.DefaultModel != "gpt-5.3-codex" || snapValid.Config.DefaultEffort != "xhigh" {
		t.Fatalf("unexpected normalized model/effort: %+v", snapValid.Config)
	}
	if len(snapValid.Config.StarredModels) != 2 ||
		snapValid.Config.StarredModels[0] != "gpt-5.3-codex" ||
		snapValid.Config.StarredModels[1] != "anthropic/claude-opus-4-6" {
		t.Fatalf("unexpected normalized starred_models: %#v", snapValid.Config.StarredModels)
	}

	// Verify all documented effort enum values pass validation.
	for _, eff := range []string{"", "off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"} {
		body := "default_effort = \"" + eff + "\"\n"
		if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
			t.Fatalf("write effort %q: %v", eff, err)
		}
		if _, d, err := mgr.Reload(); err != nil || len(d) != 0 {
			t.Fatalf("expected effort %q to be valid, got err=%v diags=%+v", eff, err, d)
		}
	}

	// Invalid default_effort fails validation with exact line and preserves previous snapshot.
	prevSnap := mgr.Current()
	invalidEffortTOML := `default_model = "gpt-5"
default_effort = "turbo"
`
	if err := os.WriteFile(cfgPath, []byte(invalidEffortTOML), 0o600); err != nil {
		t.Fatalf("write invalidEffortTOML: %v", err)
	}
	gotSnap, diags, err := mgr.Reload()
	if err == nil || len(diags) != 1 {
		t.Fatalf("expected 1 diagnostic for invalid default_effort, got err=%v diags=%+v", err, diags)
	}
	if diags[0].Code != config.DiagCodeInvalidEnum || diags[0].Line != 2 {
		t.Fatalf("unexpected invalid effort diagnostic: %+v", diags[0])
	}
	if gotSnap != prevSnap || mgr.Current() != prevSnap {
		t.Fatal("expected atomic rollback to prevSnap on invalid default_effort")
	}
}

func TestPeerConfigDefaultsValidationAndUnknownKeys(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	// 1. DefaultConfig() and NewManager without config.toml yield confirmed Phase 1+2 defaults.
	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}
	defPeer := mgr.Current().Config.Peer
	if defPeer.Policy != "auto_collaborate" ||
		defPeer.Ambient != "delta" ||
		!defPeer.SteerOnConflict ||
		defPeer.MaxHopDepth != 4 ||
		defPeer.TokenCap != 400 ||
		defPeer.WakeCooldownSec != 5 {
		t.Fatalf("unexpected default PeerConfig: %+v", defPeer)
	}
	if defPeer.ToProtocol() != protocol.DefaultPeerPolicy() {
		t.Fatalf("PeerConfig.ToProtocol() = %+v, want %+v", defPeer.ToProtocol(), protocol.DefaultPeerPolicy())
	}

	// 1b. Starter DefaultConfigTOML() parses cleanly with Peer.Policy == "auto_collaborate".
	if err := os.WriteFile(cfgPath, []byte(config.DefaultConfigTOML()), 0o600); err != nil {
		t.Fatalf("write DefaultConfigTOML: %v", err)
	}
	snapTpl, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload DefaultConfigTOML failed: err=%v diags=%+v", err, diags)
	}
	if snapTpl.Config.Peer.Policy != "auto_collaborate" || snapTpl.Config.Peer != defPeer {
		t.Fatalf("DefaultConfigTOML PeerConfig = %+v, want %+v", snapTpl.Config.Peer, defPeer)
	}

	// 2. Empty [peer] section is allowed via isAllowedKnownContainerKey and preserves defaults.
	emptyPeerTOML := `[peer]
`
	if err := os.WriteFile(cfgPath, []byte(emptyPeerTOML), 0o600); err != nil {
		t.Fatalf("write empty [peer] config: %v", err)
	}
	snapEmpty, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload empty [peer] failed: err=%v diags=%+v", err, diags)
	}
	if snapEmpty.Config.Peer != defPeer {
		t.Fatalf("empty [peer] mutated defaults: got %+v, want %+v", snapEmpty.Config.Peer, defPeer)
	}

	// 3. Valid custom overrides across all enums and boundary values.
	validPeerTOML := `[peer]
policy = "ask_on_wake"
ambient = "off"
steer_on_conflict = false
max_hop_depth = 8
token_cap = 128
wake_cooldown_sec = 0
`
	if err := os.WriteFile(cfgPath, []byte(validPeerTOML), 0o600); err != nil {
		t.Fatalf("write valid [peer] config: %v", err)
	}
	snapValid, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload valid [peer] failed: err=%v diags=%+v", err, diags)
	}
	if snapValid.Config.Peer.Policy != "ask_on_wake" ||
		snapValid.Config.Peer.Ambient != "off" ||
		snapValid.Config.Peer.SteerOnConflict ||
		snapValid.Config.Peer.MaxHopDepth != 8 ||
		snapValid.Config.Peer.TokenCap != 128 ||
		snapValid.Config.Peer.WakeCooldownSec != 0 {
		t.Fatalf("unexpected custom PeerConfig: %+v", snapValid.Config.Peer)
	}

	// Verify all valid policy enum values reload cleanly.
	for _, policy := range []string{"off", "ambient_read", "ask_on_wake", "auto_collaborate"} {
		body := "[peer]\npolicy = \"" + policy + "\"\n"
		if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
			t.Fatalf("write peer policy %q: %v", policy, err)
		}
		if _, d, err := mgr.Reload(); err != nil || len(d) != 0 {
			t.Fatalf("expected peer.policy=%q to be valid, got err=%v diags=%+v", policy, err, d)
		}
	}

	// 4. Invalid enum & out-of-range integer values emit exact line/column diagnostics and roll back.
	prevSnap := mgr.Current()
	invalidPeerTOML := `[peer]
policy = "broadcast_all"
ambient = "full"
max_hop_depth = 0
token_cap = 2001
wake_cooldown_sec = -1
`
	if err := os.WriteFile(cfgPath, []byte(invalidPeerTOML), 0o600); err != nil {
		t.Fatalf("write invalid [peer] config: %v", err)
	}
	gotSnap, diags, err := mgr.Reload()
	if err == nil || len(diags) != 5 {
		t.Fatalf("expected 5 diagnostics for invalid [peer], got err=%v diags=%+v", err, diags)
	}
	wantDiags := []struct {
		line int
		code string
	}{
		{2, config.DiagCodeInvalidEnum},
		{3, config.DiagCodeInvalidEnum},
		{4, config.DiagCodeInvalidRange},
		{5, config.DiagCodeInvalidRange},
		{6, config.DiagCodeInvalidRange},
	}
	for i, want := range wantDiags {
		if diags[i].Line != want.line || diags[i].Column < 1 || diags[i].Code != want.code {
			t.Fatalf("diag[%d] = %+v, want line=%d code=%s", i, diags[i], want.line, want.code)
		}
	}
	if gotSnap != prevSnap || mgr.Current() != prevSnap {
		t.Fatal("expected atomic rollback to prevSnap on invalid [peer] config")
	}

	// Upper/lower bound check for max_hop_depth > 8, token_cap < 128, wake_cooldown_sec > 300.
	invalidBoundsTOML := `[peer]
max_hop_depth = 9
token_cap = 127
wake_cooldown_sec = 301
`
	if err := os.WriteFile(cfgPath, []byte(invalidBoundsTOML), 0o600); err != nil {
		t.Fatalf("write invalidBoundsTOML: %v", err)
	}
	_, diags, err = mgr.Reload()
	if err == nil || len(diags) != 3 {
		t.Fatalf("expected 3 range diagnostics, got err=%v diags=%+v", err, diags)
	}
	if diags[0].Line != 2 || diags[0].Code != config.DiagCodeInvalidRange ||
		diags[1].Line != 3 || diags[1].Code != config.DiagCodeInvalidRange ||
		diags[2].Line != 4 || diags[2].Code != config.DiagCodeInvalidRange {
		t.Fatalf("unexpected bound diagnostics: %+v", diags)
	}

	// 5. Unknown key inside [peer] and unknown nested table [peer.extra] emit DiagCodeUnknownKey.
	unknownPeerKeyTOML := `[peer]
policy = "ambient_read"
unknown_knob = true

[peer.extra]
foo = "bar"
`
	if err := os.WriteFile(cfgPath, []byte(unknownPeerKeyTOML), 0o600); err != nil {
		t.Fatalf("write unknownPeerKeyTOML: %v", err)
	}
	_, diags, err = mgr.Reload()
	if err == nil || len(diags) < 2 {
		t.Fatalf("expected unknown key diagnostics under [peer], got err=%v diags=%+v", err, diags)
	}
	foundUnknownKnob := false
	for _, d := range diags {
		if d.Code != config.DiagCodeUnknownKey {
			t.Fatalf("expected DiagCodeUnknownKey, got %+v", d)
		}
		if d.Line == 3 {
			foundUnknownKnob = true
		}
	}
	if !foundUnknownKnob {
		t.Fatalf("expected unknown_knob diagnostic on line 3, got %+v", diags)
	}

	// 6. DefaultHooksTOML documents PeerMessageReceived and FileOverlapDetected.
	hooksTpl := config.DefaultHooksTOML()
	if !containsAll(hooksTpl, "PeerMessageReceived", "FileOverlapDetected") {
		t.Fatalf("DefaultHooksTOML missing peer hook events: %s", hooksTpl)
	}
}

func TestPluginsConfigParsingNormalizationAndDefaultTemplate(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	// 1. DefaultConfigTOML includes commented [plugins] example and loads with 0 diagnostics.
	tpl := config.DefaultConfigTOML()
	if !containsAll(tpl, "# [plugins]", "# disabled =") {
		t.Fatalf("DefaultConfigTOML missing commented [plugins] example:\n%s", tpl)
	}
	if err := os.WriteFile(cfgPath, []byte(tpl), 0o600); err != nil {
		t.Fatalf("write DefaultConfigTOML: %v", err)
	}
	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager(DefaultConfigTOML): err=%v diags=%+v", err, diags)
	}
	if len(mgr.Current().Config.Plugins.Disabled) != 0 {
		t.Fatalf("expected empty default Plugins.Disabled, got %#v", mgr.Current().Config.Plugins.Disabled)
	}

	// 2. Empty [plugins] section is allowed without DiagCodeUnknownKey.
	if err := os.WriteFile(cfgPath, []byte("[plugins]\n"), 0o600); err != nil {
		t.Fatalf("write empty [plugins]: %v", err)
	}
	if snap, diags, err := mgr.Reload(); err != nil || len(diags) != 0 || len(snap.Config.Plugins.Disabled) != 0 {
		t.Fatalf("Reload empty [plugins] failed: err=%v diags=%+v disabled=%#v", err, diags, snap.Config.Plugins.Disabled)
	}

	// 3. [plugins] disabled normalizes: trim, lowercase, deduplicate, drop empty entries.
	pluginsTOML := `[plugins]
disabled = [" Flash ", "", "WHICH-KEY", "  ", "flash", "which-key", "Custom_Plugin "]
`
	if err := os.WriteFile(cfgPath, []byte(pluginsTOML), 0o600); err != nil {
		t.Fatalf("write pluginsTOML: %v", err)
	}
	snap, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload pluginsTOML failed: err=%v diags=%+v", err, diags)
	}
	want := []string{"flash", "which-key", "custom_plugin"}
	if len(snap.Config.Plugins.Disabled) != len(want) {
		t.Fatalf("Plugins.Disabled = %#v, want %#v", snap.Config.Plugins.Disabled, want)
	}
	for i := range want {
		if snap.Config.Plugins.Disabled[i] != want[i] {
			t.Fatalf("Plugins.Disabled[%d] = %q, want %q (all=%#v)", i, snap.Config.Plugins.Disabled[i], want[i], snap.Config.Plugins.Disabled)
		}
	}

	// 4. All-empty disabled entries normalize to nil.
	if err := os.WriteFile(cfgPath, []byte("[plugins]\ndisabled = [\"\", \"   \"]\n"), 0o600); err != nil {
		t.Fatalf("write blank disabled: %v", err)
	}
	if snapBlank, diags, err := mgr.Reload(); err != nil || len(diags) != 0 || snapBlank.Config.Plugins.Disabled != nil {
		t.Fatalf("Reload blank disabled failed: err=%v diags=%+v disabled=%#v", err, diags, snapBlank.Config.Plugins.Disabled)
	}

	// 5. Unknown key inside [plugins] triggers DiagCodeUnknownKey and preserves previous snapshot.
	prevSnap := mgr.Current()
	if err := os.WriteFile(cfgPath, []byte("[plugins]\nunknown_opt = true\n"), 0o600); err != nil {
		t.Fatalf("write unknown [plugins] key: %v", err)
	}
	gotSnap, diags, err := mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != config.DiagCodeUnknownKey || diags[0].Line != 2 {
		t.Fatalf("expected DiagCodeUnknownKey at line 2 for [plugins].unknown_opt, got err=%v diags=%+v", err, diags)
	}
	if gotSnap != prevSnap || mgr.Current() != prevSnap {
		t.Fatal("expected atomic rollback on unknown [plugins] key")
	}
}

func TestOfficeLayoutAndApprovalConfigRoundTrip(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}

	def := mgr.Current().Config
	if def.Layout.WideReading {
		t.Fatalf("expected default layout.wide_reading=false, got true")
	}
	if !def.Approval.AutoApproveSafeOfficeCommands || !def.Approval.BackupBeforeOfficeOverwrite {
		t.Fatalf("expected office approval defaults true, got %+v", def.Approval)
	}

	// Modify the 3 office fields, encode via BurntSushi/toml, write to config.toml, and reload cleanly.
	modified := def
	modified.Layout.WideReading = true
	modified.Approval.AutoApproveSafeOfficeCommands = false
	modified.Approval.BackupBeforeOfficeOverwrite = false

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(modified); err != nil {
		t.Fatalf("encode TOML: %v", err)
	}
	if err := os.WriteFile(cfgPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write encoded config.toml: %v", err)
	}

	snap1, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload encoded config failed (unknown keys?): err=%v diags=%+v\nTOML:\n%s", err, diags, buf.String())
	}
	if !snap1.Config.Layout.WideReading ||
		snap1.Config.Approval.AutoApproveSafeOfficeCommands ||
		snap1.Config.Approval.BackupBeforeOfficeOverwrite {
		t.Fatalf("round-trip mismatch after Reload: layout=%+v approval=%+v", snap1.Config.Layout, snap1.Config.Approval)
	}

	// Re-encode snap1.Config and reload again to confirm idempotent round-trip.
	buf.Reset()
	if err := toml.NewEncoder(&buf).Encode(snap1.Config); err != nil {
		t.Fatalf("re-encode TOML: %v", err)
	}
	if err := os.WriteFile(cfgPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("rewrite encoded config.toml: %v", err)
	}
	snap2, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("second Reload failed: err=%v diags=%+v", err, diags)
	}
	if !snap2.Config.Layout.WideReading ||
		snap2.Config.Approval.AutoApproveSafeOfficeCommands ||
		snap2.Config.Approval.BackupBeforeOfficeOverwrite {
		t.Fatalf("second round-trip mismatch: layout=%+v approval=%+v", snap2.Config.Layout, snap2.Config.Approval)
	}
}

func TestDesktopNotificationsConfigDefaultsBackwardCompatAndOverrides(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}

	def := mgr.Current().Config.Notifications
	if !def.DesktopEnabled ||
		!def.NotifyOnApproval ||
		!def.NotifyOnInput ||
		!def.NotifyOnDone ||
		!def.NotifyOnError ||
		!def.NotifyOnPeerAlert {
		t.Fatalf("expected all desktop notification defaults to be true, got %+v", def)
	}

	// Legacy [notifications] omitting desktop_* / notify_on_* keys loads cleanly with defaults preserved.
	legacyTOML := `[notifications]
sound_enabled = false
sound_on_done = true
`
	if err := os.WriteFile(cfgPath, []byte(legacyTOML), 0o600); err != nil {
		t.Fatalf("write legacy notifications config: %v", err)
	}
	snapLegacy, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload legacy notifications config failed: err=%v diags=%+v", err, diags)
	}
	if snapLegacy.Config.Notifications.SoundEnabled ||
		!snapLegacy.Config.Notifications.DesktopEnabled ||
		!snapLegacy.Config.Notifications.NotifyOnApproval ||
		!snapLegacy.Config.Notifications.NotifyOnInput ||
		!snapLegacy.Config.Notifications.NotifyOnDone ||
		!snapLegacy.Config.Notifications.NotifyOnError ||
		!snapLegacy.Config.Notifications.NotifyOnPeerAlert {
		t.Fatalf("legacy notifications config lost defaults: %+v", snapLegacy.Config.Notifications)
	}

	// Explicit overrides & TOML encode/reload round-trip with 0 unknown-key diagnostics.
	customTOML := `[notifications]
sound_enabled = true
desktop_enabled = false
notify_on_approval = true
notify_on_input = false
notify_on_done = false
notify_on_error = true
notify_on_peer_alert = false
`
	if err := os.WriteFile(cfgPath, []byte(customTOML), 0o600); err != nil {
		t.Fatalf("write custom notifications config: %v", err)
	}
	snapCustom, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload custom notifications config failed: err=%v diags=%+v", err, diags)
	}
	got := snapCustom.Config.Notifications
	if got.DesktopEnabled || !got.NotifyOnApproval || got.NotifyOnInput || got.NotifyOnDone || !got.NotifyOnError || got.NotifyOnPeerAlert {
		t.Fatalf("unexpected custom notifications config: %+v", got)
	}

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(snapCustom.Config); err != nil {
		t.Fatalf("encode TOML: %v", err)
	}
	if err := os.WriteFile(cfgPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("rewrite encoded TOML: %v", err)
	}
	snapRT, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("round-trip Reload failed: err=%v diags=%+v", err, diags)
	}
	if snapRT.Config.Notifications != got {
		t.Fatalf("notifications round-trip mismatch: got %+v, want %+v", snapRT.Config.Notifications, got)
	}
}

func TestAttentionPolicyAndApprovalPeekConfigDefaultsRoundTripAndTypos(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, config.ConfigFileName)

	mgr, diags, err := config.NewManager(home)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager default: err=%v diags=%+v", err, diags)
	}

	def := mgr.Current().Config
	if !def.Notifications.DoneInSightQuiet ||
		!def.Notifications.EscalationEnabled ||
		!def.Notifications.ChattyMutePrompt {
		t.Fatalf("expected new NotificationsConfig policy defaults true, got %+v", def.Notifications)
	}
	if def.Approval.AutoSummonPeek {
		t.Fatalf("expected Approval.AutoSummonPeek default false, got true")
	}

	// Backward compatibility: legacy config omitting the 4 new keys keeps defaults.
	legacyTOML := `[notifications]
desktop_enabled = true

[approval]
mode = "boundary"
`
	if err := os.WriteFile(cfgPath, []byte(legacyTOML), 0o600); err != nil {
		t.Fatalf("write legacy TOML: %v", err)
	}
	snapLegacy, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload legacy TOML failed: err=%v diags=%+v", err, diags)
	}
	if !snapLegacy.Config.Notifications.DoneInSightQuiet ||
		!snapLegacy.Config.Notifications.EscalationEnabled ||
		!snapLegacy.Config.Notifications.ChattyMutePrompt ||
		snapLegacy.Config.Approval.AutoSummonPeek {
		t.Fatalf("legacy config lost new defaults: notif=%+v approval=%+v",
			snapLegacy.Config.Notifications, snapLegacy.Config.Approval)
	}

	// Explicit overrides + TOML encode/reload round-trip with 0 diagnostics.
	overrideTOML := `[notifications]
done_in_sight_quiet = false
escalation_enabled = false
chatty_mute_prompt = false

[approval]
auto_summon_peek = true
`
	if err := os.WriteFile(cfgPath, []byte(overrideTOML), 0o600); err != nil {
		t.Fatalf("write override TOML: %v", err)
	}
	snapCustom, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload override TOML failed: err=%v diags=%+v", err, diags)
	}
	if snapCustom.Config.Notifications.DoneInSightQuiet ||
		snapCustom.Config.Notifications.EscalationEnabled ||
		snapCustom.Config.Notifications.ChattyMutePrompt ||
		!snapCustom.Config.Approval.AutoSummonPeek {
		t.Fatalf("unexpected override values: notif=%+v approval=%+v",
			snapCustom.Config.Notifications, snapCustom.Config.Approval)
	}

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(snapCustom.Config); err != nil {
		t.Fatalf("encode TOML: %v", err)
	}
	if err := os.WriteFile(cfgPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write encoded TOML: %v", err)
	}
	snapRT, diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("round-trip Reload failed: err=%v diags=%+v", err, diags)
	}
	if snapRT.Config.Notifications != snapCustom.Config.Notifications ||
		snapRT.Config.Approval != snapCustom.Config.Approval {
		t.Fatalf("round-trip mismatch: notif=%+v approval=%+v", snapRT.Config.Notifications, snapRT.Config.Approval)
	}

	// Typos in the new keys are rejected with DiagCodeUnknownKey and preserve previous valid Snapshot.
	typoTOML := `[notifications]
done_in_sight_quitet = true
escalation_enabld = true
chatty_mute_promt = true

[approval]
auto_summon_pek = true
`
	if err := os.WriteFile(cfgPath, []byte(typoTOML), 0o600); err != nil {
		t.Fatalf("write typo TOML: %v", err)
	}
	gotSnap, diags, err := mgr.Reload()
	if err == nil || len(diags) != 4 {
		t.Fatalf("expected 4 unknown-key diagnostics for typos, got err=%v diags=%+v", err, diags)
	}
	wantLines := []int{2, 3, 4, 7}
	for i, wantLine := range wantLines {
		if diags[i].Code != config.DiagCodeUnknownKey || diags[i].Line != wantLine {
			t.Fatalf("typo diag[%d] = %+v, want DiagCodeUnknownKey at line %d", i, diags[i], wantLine)
		}
	}
	if gotSnap != snapRT || mgr.Current() != snapRT {
		t.Fatal("expected atomic rollback to snapRT on notification/approval key typos")
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, n := range needles {
		found := false
		for i := 0; i+len(n) <= len(haystack); i++ {
			if haystack[i:i+len(n)] == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
