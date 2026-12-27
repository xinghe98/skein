package gui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
)

func TestLuaPluginLifecyclePickerCommandHooksAndRollback(t *testing.T) {
	homeDir := t.TempDir()
	pluginsSubDir := filepath.Join(homeDir, "plugins", "sub")
	if err := os.MkdirAll(pluginsSubDir, 0o700); err != nil {
		t.Fatalf("mkdir plugins/sub: %v", err)
	}

	if err := os.WriteFile(filepath.Join(homeDir, "config.toml"), []byte(`
language = "en-US"
theme = "Everforest"
preset = "colemak-neui"
editor = "nvim"
`), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	if err := os.WriteFile(filepath.Join(pluginsSubDir, "helper.lua"), []byte(`
return {
  tag = function(prefix)
    local cfg = skein.state.config()
    return prefix .. ":" .. cfg.theme .. ":" .. skein.state.preset()
  end
}
`), 0o600); err != nil {
		t.Fatalf("write plugins/sub/helper.lua: %v", err)
	}

	initPath := filepath.Join(homeDir, "init.lua")
	validInit := `
local helper = require("sub.helper")

skein.action.register("lua.greet", "Greet from Lua plugin", function(args)
  skein.notify("info", helper.tag("hello"))
end)

skein.action.register("lua.fail", "Failing Lua action", function(args)
  return false, "lua action failed cleanly"
end)

skein.keymap.set("n", "<Leader>lg", "lua.greet", { desc = "Lua greet" })
skein.keymap.set("n", "<Leader>lf", "lua.fail", { desc = "Lua fail" })
skein.keymap.set("n", "<Leader>li", function()
  skein.notify("info", "inline-fn")
end, { desc = "Inline anonymous Lua callback" })
skein.keymap.set("n", "<Cmd-,>", "lua.greet", { desc = "Override settings shortcut" })

skein.on("ModeChanged", function(ev)
  if ev.mode == "INSERT" then
    skein.notify("warn", "entered-insert-hook")
  end
end)
`
	if err := os.WriteFile(initPath, []byte(validInit), 0o600); err != nil {
		t.Fatalf("write init.lua: %v", err)
	}

	// Auto-discovered plugin file loaded after init.lua
	if err := os.WriteFile(filepath.Join(homeDir, "plugins", "01_extra.lua"), []byte(`
skein.action.register("lua.extra", "Extra auto-loaded plugin action", function()
  skein.notify("info", "from-plugins-dir")
end)
`), 0o600); err != nil {
		t.Fatalf("write plugins/01_extra.lua: %v", err)
	}

	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	var openedBin string
	var openedArgs []string
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
		EditorLauncher: func(bin string, args []string) error {
			openedBin = bin
			openedArgs = append([]string(nil), args...)
			return nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if diags := app.Diagnostics(); len(diags) != 0 {
		t.Fatalf("expected zero diagnostics on valid Lua setup, got %+v", diags)
	}

	// 1. Trigger <Leader>lg keymap -> runs Lua action -> displays skein.notify toast with live config/preset.
	tt.Key(0, ui.KeySpace)
	tt.Type("lg")
	if !tt.HasText("hello:Everforest:colemak-neui") {
		t.Fatalf("expected Lua notify toast 'hello:Everforest:colemak-neui'; texts=%v", tt.Texts())
	}

	// 2. Failing Lua action via keymap surfaces error toast cleanly.
	tt.Key(0, ui.KeySpace)
	tt.Type("lf")
	if !tt.HasText("lua action failed cleanly") {
		t.Fatalf("expected failing Lua action toast; texts=%v", tt.Texts())
	}

	// 3. Lua-registered named actions appear in Fuzzy Picker (Actions tab) with active keybinding badge,
	//    internal lua.keymap.* wrappers stay hidden, and executing named actions runs the Lua handler.
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker {
		t.Fatalf("expected ModePicker on Cmd+P, got %s", app.Vim().Mode())
	}
	tt.Type("lua.keymap.")
	for _, txt := range tt.Texts() {
		// MyGo's Tester.Texts() includes the TextInput's typed query ("lua.keymap."),
		// while internal anonymous keymap actions have IDs of the form "lua.keymap.<n>".
		if txt != "lua.keymap." && strings.HasPrefix(txt, "lua.keymap.") {
			t.Fatalf("expected internal anonymous lua.keymap.* actions hidden from Picker, saw %q", txt)
		}
	}
	tt.Key(0, ui.KeyEscape)

	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("lua.extra")
	if !tt.HasText("lua.extra") || !tt.HasText("Extra auto-loaded plugin action") {
		t.Fatalf("expected Lua-registered action lua.extra in Picker; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("from-plugins-dir") {
		t.Fatalf("expected executing lua.extra from Picker to toast 'from-plugins-dir'; texts=%v", tt.Texts())
	}

	// Executing failing Lua action from Picker also surfaces error toast cleanly.
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("lua.fail")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("lua action failed cleanly") {
		t.Fatalf("expected executing lua.fail from Picker to surface error toast; texts=%v", tt.Texts())
	}

	// Also verify lua.greet appears with its active binding badge <Space>lg in Picker.
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("lua.greet")
	if !tt.HasText("lua.greet") || !strings.Contains(strings.Join(tt.Texts(), " "), "<Space>lg") {
		t.Fatalf("expected lua.greet with active binding <Space>lg in Picker; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 4. Executing named Lua actions via :command bar works directly (both success and error toast).
	tt.Type(";") // colemak-neui RHS -> :
	if app.Vim().Mode() != vim.ModeCommand {
		t.Fatalf("expected ModeCommand after ';' in colemak-neui, got %s", app.Vim().Mode())
	}
	tt.Type("lua.extra")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("from-plugins-dir") {
		t.Fatalf("expected :lua.extra command to invoke Lua handler; texts=%v", tt.Texts())
	}

	tt.Type(";")
	tt.Type("lua.fail")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("lua action failed cleanly") {
		t.Fatalf("expected :lua.fail command to surface error toast; texts=%v", tt.Texts())
	}

	// 5. Lua hook skein.on("ModeChanged") fires when entering INSERT mode ('k' in colemak-neui) with warn prefix.
	tt.Type("k")
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected ModeInsert on 'k' in colemak-neui, got %s", app.Vim().Mode())
	}
	if !tt.HasText("⚠ entered-insert-hook") {
		t.Fatalf("expected ModeChanged Lua hook warn toast '⚠ entered-insert-hook'; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 6. Lua <Cmd-,> override wins over default Settings shortcut.
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() {
		t.Fatal("expected Lua <Cmd-,> override to prevent opening Settings")
	}
	if !tt.HasText("hello:Everforest:colemak-neui") {
		t.Fatalf("expected Lua <Cmd-,> override to execute lua.greet; texts=%v", tt.Texts())
	}

	// 7. Hot-reload rollback: write syntax error on line 3 of init.lua.
	brokenInit := "-- line 1\n-- line 2\nlocal broken = + )\n"
	if err := os.WriteFile(initPath, []byte(brokenInit), 0o600); err != nil {
		t.Fatalf("write broken init.lua: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()

	if len(app.Diagnostics()) == 0 {
		t.Fatal("expected ERR_LUA_SYNTAX diagnostic after broken init.lua reload")
	}
	if !tt.HasText("init.lua:3:") {
		t.Fatalf("expected Diagnostic Banner pointing to init.lua:3; texts=%v", tt.Texts())
	}
	// Open in nvim +3 button jumps straight to init.lua line 3 (unoccluded even while toast is active)!
	if err := tt.Click("Open in nvim +3"); err != nil {
		t.Fatalf("click Open in nvim +3: %v", err)
	}
	if openedBin != "nvim" || len(openedArgs) < 2 || openedArgs[0] != "+3" || !strings.HasSuffix(openedArgs[1], "init.lua") {
		t.Fatalf("unexpected editor launch for init.lua diagnostic: bin=%q args=%v", openedBin, openedArgs)
	}

	// Previous valid VM & <Cmd-,> override MUST survive failed reload (atomic rollback + BindRule preservation)!
	tt.Key(ui.Cmd, ui.KeyComma)
	if app.IsSettingsOpen() {
		t.Fatal("expected rolled-back Lua <Cmd-,> override to survive failed hot-reload")
	}

	// 8. Removing init.lua & plugins/ clears diagnostics, unregisters Lua actions, and restores default <Cmd-,> -> Settings.
	if err := os.Remove(initPath); err != nil {
		t.Fatalf("remove init.lua: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(homeDir, "plugins")); err != nil {
		t.Fatalf("remove plugins/: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()

	if diags := app.Diagnostics(); len(diags) != 0 {
		t.Fatalf("expected diagnostics cleared after removing broken Lua scripts, got %+v", diags)
	}
	if app.Vim().Registry().Has("lua.greet") || app.Vim().Registry().Has("lua.extra") {
		t.Fatal("expected Lua actions unregistered after clearing scripts")
	}

	// Default <Cmd-,> now opens Settings again, and Settings -> Shortcuts exposes init.lua quick-open button!
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected default <Cmd-,> to open Settings after removing Lua override")
	}
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("click Shortcuts & Input: %v", err)
	}
	openedBin, openedArgs = "", nil
	if err := tt.Click("init.lua"); err != nil {
		t.Fatalf("click init.lua button in Settings: %v", err)
	}
	if openedBin != "nvim" || len(openedArgs) < 2 || !strings.HasSuffix(openedArgs[1], "init.lua") {
		t.Fatalf("expected Settings init.lua button to open init.lua in nvim; bin=%q args=%v", openedBin, openedArgs)
	}
}
