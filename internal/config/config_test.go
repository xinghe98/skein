package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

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
		snap0.Config.Theme != "T3 Dark" ||
		snap0.Config.Preset != "qwerty-hjkl" ||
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
relay_url = "wss://relay.example.net/v1/route"
relay_auto_bind = true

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
	if snap1.Config.Language != "zh-CN" || snap1.Config.Preset != "colemak-neui" || snap1.Config.Layout.Statusbar != "lualine" {
		t.Fatalf("unexpected reloaded config: %+v", snap1.Config)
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
	// 5. Clean reload with ime_mode = "always_off" succeeds with 0 diagnostics.
	alwaysOffTOML := `language = "en-US"
theme = "T3 Dark"
preset = "qwerty-hjkl"
ime_mode = "always_off"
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
		def.Layout.SidebarView != "attention" ||
		def.Layout.DiffOrder != "smart" ||
		!def.Notifications.SoundEnabled ||
		!def.Notifications.SoundOnDone ||
		!def.Notifications.SoundOnInput ||
		!def.Notifications.SoundOnAttention ||
		def.Approval.Mode != "boundary" ||
		!def.Approval.AutoApproveWorkspaceWrites {
		t.Fatalf("unexpected new config defaults: layout=%+v notif=%+v approval=%+v",
			def.Layout, def.Notifications, def.Approval)
	}

	// Backward compatibility: legacy config.toml omitting all new keys loads cleanly with defaults preserved.
	cfgPath := filepath.Join(home, config.ConfigFileName)
	legacyTOML := `language = "en-US"
theme = "T3 Dark"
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
		snapLegacy.Config.Layout.SidebarView != "attention" ||
		snapLegacy.Config.Layout.DiffOrder != "smart" ||
		!snapLegacy.Config.Notifications.SoundEnabled ||
		snapLegacy.Config.Approval.Mode != "boundary" ||
		!snapLegacy.Config.Approval.AutoApproveWorkspaceWrites {
		t.Fatalf("legacy config lost new defaults: %+v", snapLegacy.Config)
	}

	// Valid explicit overrides for all new sections & fields.
	customTOML := `language = "zh-CN"
preset = "qwerty-hjkl"

[layout]
inset_cards = false
sidebar_view = "projects"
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
		snapCustom.Config.Layout.SidebarView != "projects" ||
		snapCustom.Config.Layout.DiffOrder != "alpha" ||
		!snapCustom.Config.Notifications.SoundEnabled ||
		snapCustom.Config.Notifications.SoundOnDone ||
		!snapCustom.Config.Notifications.SoundOnInput ||
		snapCustom.Config.Notifications.SoundOnAttention ||
		snapCustom.Config.Approval.Mode != "ask_all" ||
		snapCustom.Config.Approval.AutoApproveWorkspaceWrites {
		t.Fatalf("unexpected custom config values: %+v", snapCustom.Config)
	}

	// Invalid enum values for sidebar_view, diff_order, and approval.mode fail validation & retain snapCustom.
	invalidTOML := `language = "en-US"

[layout]
sidebar_view = "kanban"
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
	if len(diags) != 3 {
		t.Fatalf("expected 3 enum diagnostics, got %d (%+v)", len(diags), diags)
	}
	if diags[0].Line != 4 || diags[0].Code != config.DiagCodeInvalidEnum ||
		diags[1].Line != 5 || diags[1].Code != config.DiagCodeInvalidEnum ||
		diags[2].Line != 8 || diags[2].Code != config.DiagCodeInvalidEnum {
		t.Fatalf("unexpected enum diagnostic coordinates: %+v", diags)
	}
	if snapAfterInvalid != snapCustom || mgr.Current() != snapCustom {
		t.Fatal("expected Manager to preserve previous valid Snapshot on invalid new enum fields")
	}
}
