package plugin

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/plugins"
	"github.com/xinghe98/skein/plugins/flash"
	whichkey "github.com/xinghe98/skein/plugins/which-key"
	lua "github.com/yuin/gopher-lua"
)

type staticConfigProvider struct {
	snap *config.Snapshot
}

func (p staticConfigProvider) Current() *config.Snapshot {
	return p.snap
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestLoadOrderJailedRequireAndTraversalBlocking(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	mgr := NewManager(Options{HomeDir: home, Engine: eng})
	defer mgr.Close()

	// Missing init.lua and plugins/ is valid and clears state cleanly.
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("empty Reload() = (diags=%+v, err=%v), want nil", diags, err)
	}

	// Write outside secret file to verify traversal & symlink blocking.
	outsideFile := filepath.Join(filepath.Dir(home), "secret.lua")
	writeTestFile(t, outsideFile, `return { leaked = true }`)
	defer func() { _ = os.Remove(outsideFile) }()

	// Shared helper module required by init.lua and also in plugins/ (must run once & cache).
	writeTestFile(t, filepath.Join(home, "plugins", "helpers.lua"), `
local count = (skein.kv.get("helper_loads") or 0) + 1
skein.kv.set("helper_loads", count)
local M = {}
function M.tag()
	return "helper-v1"
end
return M
`)
	writeTestFile(t, filepath.Join(home, "plugins", "sub", "mod.lua"), `
return { value = 42 }
`)
	writeTestFile(t, filepath.Join(home, "plugins", "01_first.lua"), `
local order = skein.kv.get("order") or ""
skein.kv.set("order", order .. "|01")
`)
	writeTestFile(t, filepath.Join(home, "plugins", "02_second.lua"), `
local order = skein.kv.get("order") or ""
local h = require("helpers")
skein.kv.set("order", order .. "|02:" .. h.tag())
`)

	// Optional symlink test inside plugins/ pointing outside plugins/.
	symlinkAttempted := false
	symlinkPath := filepath.Join(home, "plugins", "escape_link.lua")
	if err := os.Symlink(outsideFile, symlinkPath); err == nil {
		symlinkAttempted = true
	}

	writeTestFile(t, filepath.Join(home, "init.lua"), `
local h1 = require("helpers")
local h2 = require("helpers")
assert(h1 == h2, "require must cache module table within VM")
local sub = require("sub.mod")
assert(sub.value == 42, "sub.mod must resolve inside plugins/sub/mod.lua")
skein.kv.set("order", "init:" .. h1.tag() .. ":" .. tostring(sub.value))

local ok1 = pcall(require, "../secret")
assert(not ok1, ".. traversal must be blocked")
local ok2 = pcall(require, "..\\secret")
assert(not ok2, "backslash traversal must be blocked")
local ok3 = pcall(require, "/etc/passwd")
assert(not ok3, "absolute path must be blocked")
local ok4 = pcall(require, "C:\\Windows\\System32\\drivers\\etc\\hosts")
assert(not ok4, "Windows volume path must be blocked")
local ok5 = pcall(require, "sub..mod")
assert(not ok5, "double-dot module name must be blocked")
`)

	if symlinkAttempted {
		// Remove symlink from plugins/ auto-discovery only after testing jailed require on it,
		// or test symlink directly through require first when auto-discovery would block it!
		// Remove it before auto-discovery, and test symlink escape separately below.
		_ = os.Remove(symlinkPath)
	}

	diags, err := mgr.Reload()
	if err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}

	// Verify deterministic load order and single execution of helpers.lua.
	mgr.kvMu.RLock()
	gotOrder := mgr.kv["order"]
	gotHelperLoads := mgr.kv["helper_loads"]
	mgr.kvMu.RUnlock()

	if gotOrder != "init:helper-v1:42|01|02:helper-v1" {
		t.Fatalf("load order = %v, want init:helper-v1:42|01|02:helper-v1", gotOrder)
	}
	if gotHelperLoads != float64(1) {
		t.Fatalf("helpers.lua execution count = %v, want 1", gotHelperLoads)
	}

	// If symlink creation is permitted on this OS/user, test symlink escape rejection in require().
	if symlinkAttempted {
		if err := os.Symlink(outsideFile, symlinkPath); err == nil {
			L := newSandboxedState()
			defer L.Close()
			installJailedRequire(L, filepath.Join(home, "plugins"), nil, nil)
			err := L.DoString(`require("escape_link")`)
			if err == nil || !strings.Contains(err.Error(), "escapes") {
				t.Fatalf("expected symlink escape error, got %v", err)
			}
		}
	}
}

func TestKeymapSetVariantsAndDel(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	var fired []string
	for _, id := range []string{
		vim.ActionNavDown,
		vim.ActionNavUp,
		vim.ActionNavLineStart,
		"step.alpha",
		"step.beta",
	} {
		id := id
		reg.Register(id, id, func(args map[string]string) error {
			fired = append(fired, id+":"+args["tag"]+":"+args["count"])
			return nil
		})
	}

	eng := vim.NewEngine(reg)
	mgr := NewManager(Options{HomeDir: home, Engine: eng})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
-- 1. Lua function target (synthesizes lua.keymap.1)
skein.keymap.set("n", "<Leader>xf", function(args)
	skein.kv.set("fn_called", (args.tag or "") .. ":" .. (args.count or ""))
end, { context = "diff", desc = "Lua func binding", args = { tag = "lua" } })

-- 2. Action ID string with opts.args
skein.keymap.set("n", "<Leader>sa", "step.alpha", { args = { tag = "direct" }, desc = "Alpha direct" })

-- 3. Multi-step pipeline
skein.keymap.set("n", "<Leader>pp", {
	{ action = "step.alpha", args = { tag = "p1" } },
	{ action = "step.beta", args = { tag = "p2" } },
}, { desc = "Pipeline" })

-- 4. RHS noremap (remap = false without explicit rhs=true) & remap=true
skein.keymap.set({"n", "v"}, "H", "0", { remap = false, desc = "Line start" })
skein.keymap.set("n", "Q", "H", { rhs = true, remap = true, desc = "Chain to H" })

-- 5. Unbind preset key 'j' in NORMAL mode
skein.keymap.del("n", "j")
`)

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// 1. Lua function target in CtxDiff with count=4.
	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(now, "4")
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "x")
	act, ok := eng.Dispatch(now, "f")
	if !ok || act != "lua.keymap.1" {
		t.Fatalf("<Leader>xf = (%q, %v), want lua.keymap.1", act, ok)
	}
	mgr.kvMu.RLock()
	fnCalled := mgr.kv["fn_called"]
	mgr.kvMu.RUnlock()
	if fnCalled != "lua:4" {
		t.Fatalf("fn_called = %v, want lua:4", fnCalled)
	}

	// 2. Action ID binding.
	fired = nil
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "s")
	if act, ok := eng.Dispatch(now, "a"); !ok || act != "step.alpha" {
		t.Fatalf("<Leader>sa = (%q, %v), want step.alpha", act, ok)
	}
	if !slices.Equal(fired, []string{"step.alpha:direct:1"}) {
		t.Fatalf("fired after <Leader>sa = %v", fired)
	}

	// 3. Pipeline binding.
	fired = nil
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "p")
	if act, ok := eng.Dispatch(now, "p"); !ok || act != "step.beta" {
		t.Fatalf("<Leader>pp = (%q, %v), want step.beta", act, ok)
	}
	if !slices.Equal(fired, []string{"step.alpha:p1:1", "step.beta:p2:1"}) {
		t.Fatalf("fired after <Leader>pp = %v", fired)
	}

	// 4. Multi-mode array {"n", "v"} + noremap/remap RHS.
	fired = nil
	if act, ok := eng.Dispatch(now, "H"); !ok || act != vim.ActionNavLineStart {
		t.Fatalf("NORMAL H = (%q, %v), want nav.line_start", act, ok)
	}
	if act, ok := eng.Dispatch(now, "Q"); !ok || act != vim.ActionNavLineStart {
		t.Fatalf("NORMAL Q->H = (%q, %v), want nav.line_start", act, ok)
	}
	eng.SetMode(vim.ModeVisual)
	if act, ok := eng.Dispatch(now, "H"); !ok || act != vim.ActionNavLineStart {
		t.Fatalf("VISUAL H = (%q, %v), want nav.line_start", act, ok)
	}

	// 5. Unbound 'j' in NORMAL mode.
	eng.SetMode(vim.ModeNormal)
	if _, ok := eng.Dispatch(now, "j"); ok {
		t.Fatal("expected 'j' unbound in NORMAL mode via skein.keymap.del")
	}
}

func TestActionBidirectionalReentrancyAndHookDepth(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)

	reg.Register(vim.ActionModeInsert, "enter insert", func(map[string]string) error {
		eng.SetMode(vim.ModeInsert)
		return nil
	})
	reg.Register("go.emit_mode", "emit mode", func(args map[string]string) error {
		return eng.EmitHook(vim.HookModeChanged, args)
	})

	mgr := NewManager(Options{HomeDir: home, Engine: eng})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
skein.on("ModeChanged", { mode = "INSERT" }, function(ev)
	skein.kv.set("hook_transition", (ev.prev_mode or "") .. "->" .. ev.mode)
end)

skein.action.register("lua.enter_insert", "Enter insert via Lua", function()
	local ok, err = skein.action.exec("mode.insert")
	if not ok then
		return false, err
	end
	return true
end)

skein.action.register("lua.recurse_hook", "Infinite hook recursion", function()
	local ok, err = skein.action.exec("go.emit_mode", { mode = "NORMAL" })
	if not ok then
		return false, err
	end
end)

skein.on("TurnStarted", function()
	local ok, err = skein.action.exec("lua.recurse_hook")
	if not ok then
		return false, err
	end
end)
`)

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}

	// Synchronous Lua action -> Go action -> Engine.SetMode -> HookModeChanged -> Lua hook (same goroutine).
	if err := reg.Execute("lua.enter_insert", nil); err != nil {
		t.Fatalf("Execute(lua.enter_insert) failed: %v", err)
	}
	if eng.Mode() != vim.ModeInsert {
		t.Fatalf("eng.Mode() = %s, want INSERT", eng.Mode())
	}
	mgr.kvMu.RLock()
	trans := mgr.kv["hook_transition"]
	mgr.kvMu.RUnlock()
	if trans != "NORMAL->INSERT" {
		t.Fatalf("hook_transition = %v, want NORMAL->INSERT", trans)
	}

	// Verify maxHookDepth=8 guard when Lua hook recursively emits ModeChanged!
	// Replace init.lua with a self-recursing ModeChanged hook.
	writeTestFile(t, filepath.Join(home, "init.lua"), `
skein.on("ModeChanged", function(ev)
	local n = (skein.kv.get("depth_hits") or 0) + 1
	skein.kv.set("depth_hits", n)
	local ok, err = skein.action.exec("go.emit_mode", { mode = "NORMAL" })
	if not ok then
		return false, err
	end
end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload recursion script failed: err=%v diags=%+v", err, diags)
	}
	err := eng.EmitHook(vim.HookModeChanged, nil)
	if err == nil || !strings.Contains(err.Error(), "maximum hook recursion depth (8) exceeded") {
		t.Fatalf("expected maxHookDepth=8 error, got %v", err)
	}
	mgr.kvMu.RLock()
	hits := mgr.kv["depth_hits"]
	mgr.kvMu.RUnlock()
	if hits != float64(8) {
		t.Fatalf("depth_hits = %v, want 8", hits)
	}
}

func TestOnHookFilterMatchingMetadataAndAutocmdAlias(t *testing.T) {
	home := t.TempDir()
	eng := vim.NewEngine(nil)
	mgr := NewManager(Options{HomeDir: home, Engine: eng})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
skein.on("ApprovalRequested", { context = "chat", mode = "n", harness = "codex" }, function(ev)
	skein.kv.set("matched", ev.event .. "|" .. ev.mode .. "|" .. ev.context .. "|" .. ev.harness .. "|" .. (ev.tool or ""))
end)

skein.autocmd("DiffUpdated", { context = "*" }, function(ev)
	skein.kv.set("diff_ev", ev.event .. "|" .. ev.harness .. "|" .. (ev.file or ""))
end)
`)

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}

	eng.SetMode(vim.ModeNormal)
	eng.SetContext(vim.CtxChat)

	// Non-matching harness ("claude") should NOT trigger.
	if err := eng.EmitHook(vim.HookApprovalRequested, map[string]string{"harness": "claude", "tool": "bash"}); err != nil {
		t.Fatalf("EmitHook claude: %v", err)
	}
	mgr.kvMu.RLock()
	if _, exists := mgr.kv["matched"]; exists {
		mgr.kvMu.RUnlock()
		t.Fatal("expected claude harness not to match codex filter")
	}
	mgr.kvMu.RUnlock()

	// Matching codex in chat & NORMAL mode triggers with full metadata table.
	if err := eng.EmitHook(vim.HookApprovalRequested, map[string]string{"harness": "codex", "tool": "bash"}); err != nil {
		t.Fatalf("EmitHook codex: %v", err)
	}
	if err := eng.EmitHook(vim.HookDiffUpdated, map[string]string{"file": "main.go"}); err != nil {
		t.Fatalf("EmitHook DiffUpdated: %v", err)
	}

	mgr.kvMu.RLock()
	matched := mgr.kv["matched"]
	diffEv := mgr.kv["diff_ev"]
	mgr.kvMu.RUnlock()

	if matched != "ApprovalRequested|NORMAL|chat|codex|bash" {
		t.Fatalf("matched = %v, want ApprovalRequested|NORMAL|chat|codex|bash", matched)
	}
	if diffEv != "DiffUpdated||main.go" {
		t.Fatalf("diff_ev = %v, want DiffUpdated||main.go", diffEv)
	}
}

func TestSandboxIsolationStateNotifyKVClock(t *testing.T) {
	// Direct newSandboxedState isolation check (require must be nil outside Manager).
	rawL := newSandboxedState()
	defer rawL.Close()
	for _, g := range []string{"os", "io", "debug", "package", "channel", "coroutine", "dofile", "loadfile", "load", "loadstring", "module", "require"} {
		if rawL.GetGlobal(g) != lua.LNil {
			t.Fatalf("newSandboxedState global %q = %v, want nil", g, rawL.GetGlobal(g))
		}
	}

	home := t.TempDir()
	eng := vim.NewEngine(nil)
	eng.SetMode(vim.ModeVisual)
	eng.SetContext(vim.CtxDiff)
	eng.SetPreset(vim.PresetColemakNEUI)
	eng.SetLeader(",")

	var notices []string
	cfgSnap := &config.Snapshot{
		HomeDir: home,
		Config: config.AppConfig{
			Language: "zh-CN",
			Theme:    "Everforest",
			Preset:   "colemak-neui",
			IMEMode:  "off_on_normal",
			Editor:   "nvim",
		},
	}

	mgr := NewManager(Options{
		HomeDir:        home,
		Engine:         eng,
		ConfigProvider: staticConfigProvider{snap: cfgSnap},
		OnNotify: func(level, msg string) {
			notices = append(notices, level+":"+msg)
		},
	})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
for _, g in ipairs({"os", "io", "debug", "package", "channel", "coroutine", "dofile", "loadfile", "load", "loadstring", "module"}) do
	assert(_G[g] == nil, "unsafe global must be nil: " .. g)
end
assert(table.insert ~= nil and string.upper ~= nil and math.max ~= nil, "safe stdlib missing")

assert(skein.state.mode() == "VISUAL")
assert(skein.state.context() == "diff")
assert(skein.state.preset() == "colemak-neui")
assert(skein.state.leader() == ",")

local cfg = skein.state.config()
assert(cfg.language == "zh-CN")
assert(cfg.theme == "Everforest")
assert(cfg.preset == "colemak-neui")
assert(cfg.ime_mode == "off_on_normal")
assert(cfg.editor == "nvim")

local roOk = pcall(function() cfg.extra = "nope" end)
assert(not roOk, "skein.state.config() must be read-only")

skein.notify("warn", "heads up")
skein.log("booted")

local t1 = skein.clock()
assert(type(t1) == "number" and t1 > 0)
local t2 = skein.clock()
assert(t2 >= t1)

skein.kv.set("nested", { arr = {1, 2}, flag = true })
local got = skein.kv.get("nested")
assert(got.flag == true and got.arr[2] == 2)
skein.kv.set("temp", "bye")
skein.kv.set("temp", nil)
assert(skein.kv.get("temp") == nil)
`)

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}
	if !slices.Equal(notices, []string{"warn:heads up", "info:booted"}) {
		t.Fatalf("notices = %v, want [warn:heads up info:booted]", notices)
	}
}

func TestTimeoutAbortsAndRollsBackAtomically(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)

	var lastDiags []config.Diagnostic
	mgr := NewManager(Options{
		HomeDir:         home,
		Engine:          eng,
		LoadTimeout:     60 * time.Millisecond,
		CallbackTimeout: 50 * time.Millisecond,
		OnDiagnostics: func(d []config.Diagnostic) {
			lastDiags = d
		},
	})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
skein.kv.set("state", "good")
skein.action.register("alive.act", "Alive action", function()
	skein.kv.set("alive_ran", "yes")
end)
skein.action.register("loop.act", "Callback infinite loop", function()
	while true do end
end)
skein.keymap.set("n", "<Leader>a", "alive.act")
skein.on("TurnCompleted", function()
	skein.kv.set("hook_alive", "yes")
end)
`)

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("initial Reload failed: err=%v diags=%+v", err, diags)
	}

	// Overwrite with infinite loop in init.lua -> ERR_LUA_TIMEOUT + full atomic rollback!
	writeTestFile(t, filepath.Join(home, "init.lua"), `
skein.kv.set("state", "poisoned")
skein.action.register("poison.act", "Poison", function() end)
while true do end
`)
	diags, err := mgr.Reload()
	if err == nil || len(diags) == 0 || diags[0].Code != DiagCodeLuaTimeout {
		t.Fatalf("infinite loop Reload = (diags=%+v, err=%v), want ERR_LUA_TIMEOUT", diags, err)
	}
	if len(lastDiags) == 0 || lastDiags[0].Code != DiagCodeLuaTimeout {
		t.Fatalf("OnDiagnostics = %+v, want ERR_LUA_TIMEOUT", lastDiags)
	}

	// Verify previous VM, actions, bindings, hooks, and KV stage are 100% intact.
	if !reg.Has("alive.act") || reg.Has("poison.act") {
		t.Fatalf("action registry rollback violated: alive=%v poison=%v", reg.Has("alive.act"), reg.Has("poison.act"))
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	_, _ = eng.Dispatch(now, "<Space>")
	act, ok := eng.Dispatch(now, "a")
	if act == "" && ok {
		// <Leader>a is also a prefix of preset <Leader>ay/aa/ad/ap, so timeoutlen disambiguates it.
		act, _, ok = eng.FlushExpiredPending(now.Add(eng.TimeoutLen()))
	}
	if !ok || act != "alive.act" {
		t.Fatalf("previous keymap lost after timeout rollback: (%q, %v)", act, ok)
	}
	if err := eng.EmitHook(vim.HookTurnCompleted, nil); err != nil {
		t.Fatalf("previous hook failed after timeout rollback: %v", err)
	}
	mgr.kvMu.RLock()
	st := mgr.kv["state"]
	ran := mgr.kv["alive_ran"]
	hookAlive := mgr.kv["hook_alive"]
	mgr.kvMu.RUnlock()
	if st != "good" || ran != "yes" || hookAlive != "yes" {
		t.Fatalf("unexpected rollback state: state=%v alive_ran=%v hook_alive=%v", st, ran, hookAlive)
	}

	// Runtime callback infinite loop aborts cleanly under CallbackTimeout.
	if cbErr := reg.Execute("loop.act", nil); cbErr == nil || !strings.Contains(cbErr.Error(), DiagCodeLuaTimeout) {
		t.Fatalf("expected runtime callback ERR_LUA_TIMEOUT, got %v", cbErr)
	}

	// Even pcall-wrapped infinite loop during load must trigger ERR_LUA_TIMEOUT.
	writeTestFile(t, filepath.Join(home, "init.lua"), `
pcall(function() while true do end end)
`)
	diags, err = mgr.Reload()
	if err == nil || len(diags) == 0 || diags[0].Code != DiagCodeLuaTimeout {
		t.Fatalf("pcall-wrapped infinite loop = (diags=%+v, err=%v), want ERR_LUA_TIMEOUT", diags, err)
	}
}

func TestDiagnosticsSyntaxRuntimeInvalidAPIAndRollbackAndClose(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)

	var diagHistory [][]config.Diagnostic
	mgr := NewManager(Options{
		HomeDir: home,
		Engine:  eng,
		OnDiagnostics: func(d []config.Diagnostic) {
			diagHistory = append(diagHistory, d)
		},
	})

	// Seed valid baseline snapshot.
	initPath := filepath.Join(home, "init.lua")
	writeTestFile(t, initPath, `
skein.action.register("base.act", "Base", function() end)
skein.keymap.set("n", "<Leader>b", "base.act")
skein.on("SessionCreated", function() end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("baseline Reload failed: err=%v diags=%+v", err, diags)
	}

	assertBaselineIntact := func(caseName string) {
		t.Helper()
		if !reg.Has("base.act") {
			t.Fatalf("%s: base.act lost", caseName)
		}
		now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
		_, _ = eng.Dispatch(now, "<Space>")
		if act, ok := eng.Dispatch(now, "b"); !ok || act != "base.act" {
			t.Fatalf("%s: <Leader>b lost: (%q, %v)", caseName, act, ok)
		}
	}

	// 1. Syntax error -> ERR_LUA_SYNTAX with File & 1-based Line.
	writeTestFile(t, initPath, "local x = 1\nlocal y = (\n")
	diags, err := mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaSyntax || diags[0].File != initPath || diags[0].Line < 2 {
		t.Fatalf("syntax Reload = (diags=%+v, err=%v)", diags, err)
	}
	assertBaselineIntact("syntax error")

	// 2. Runtime error -> ERR_LUA_RUNTIME with File & exact Line.
	writeTestFile(t, initPath, "local x = 1\nlocal y = 2\nerror('boom on line 3')\n")
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaRuntime || diags[0].File != initPath || diags[0].Line != 3 {
		t.Fatalf("runtime Reload = (diags=%+v, err=%v)", diags, err)
	}
	assertBaselineIntact("runtime error")

	// 3. Invalid API calls -> ERR_LUA_INVALID_API with File & exact Line.
	writeTestFile(t, initPath, `
skein.keymap.set("BOGUS_MODE", "j", "nav.down")
skein.on("NotARealEvent", function() end)
`)
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 2 || diags[0].Code != DiagCodeLuaInvalidAPI || diags[0].File != initPath || diags[0].Line != 2 || diags[1].Line != 3 {
		t.Fatalf("invalid API Reload = (diags=%+v, err=%v)", diags, err)
	}
	assertBaselineIntact("invalid API")

	// 3b. Syntax error inside require() attributes File/Line to required module,
	// while pcall(require, ...) does not taint subsequent runtime errors.
	badModPath := filepath.Join(home, "plugins", "bad_mod.lua")
	writeTestFile(t, badModPath, "local a = 1\nlocal b = (\n")
	writeTestFile(t, initPath, `require("bad_mod")`)
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaSyntax || diags[0].File != badModPath || diags[0].Line < 2 {
		t.Fatalf("require syntax Reload = (diags=%+v, err=%v)", diags, err)
	}
	assertBaselineIntact("require syntax error")

	writeTestFile(t, initPath, "pcall(require, 'bad_mod')\nerror('line 2 runtime')\n")
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaRuntime || diags[0].File != initPath || diags[0].Line != 2 {
		t.Fatalf("pcall(require) + runtime Reload = (diags=%+v, err=%v)", diags, err)
	}
	_ = os.Remove(badModPath)

	// 4. Clean reload clears diagnostics back to nil.
	writeTestFile(t, initPath, `
skein.action.register("base.act", "Base", function() end)
skein.keymap.set("n", "<Leader>b", "base.act")
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("clean Reload failed: err=%v diags=%+v", err, diags)
	}
	if last := diagHistory[len(diagHistory)-1]; last != nil {
		t.Fatalf("expected final OnDiagnostics(nil), got %+v", last)
	}

	// 5. Concurrent Reload + EmitHook safety.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				_, _ = mgr.Reload()
				_ = eng.EmitHook(vim.HookModeChanged, nil)
			}
		}()
	}
	wg.Wait()

	// 6. Close tears down actions, bindings, hook listeners, and VM cleanly.
	mgr.Close()
	if reg.Has("base.act") {
		t.Fatal("expected base.act unregistered after Close()")
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	_, _ = eng.Dispatch(now, "<Space>")
	if _, ok := eng.Dispatch(now, "b"); ok {
		t.Fatal("expected <Leader>b unbound after Close()")
	}
}

func TestReentrantLockExclusionModeAliasesAndExecErrors(t *testing.T) {
	// Verify reentrantMutex allows same-goroutine re-entry and strictly excludes concurrent goroutines.
	rm := newReentrantMutex()
	rm.Lock()
	rm.Lock()
	rm.Unlock()
	rm.Unlock()

	var inside atomic.Int32
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				rm.Lock()
				if inside.Add(1) != 1 {
					overlap.Store(true)
				}
				rm.Lock()
				time.Sleep(50 * time.Microsecond)
				rm.Unlock()
				inside.Add(-1)
				rm.Unlock()
			}
		}()
	}
	wg.Wait()
	if overlap.Load() {
		t.Fatal("reentrantMutex allowed concurrent goroutine overlap")
	}

	// Test circular require in isolated sandboxed VM.
	circDir := t.TempDir()
	writeTestFile(t, filepath.Join(circDir, "circ_a.lua"), `require("circ_b")`)
	writeTestFile(t, filepath.Join(circDir, "circ_b.lua"), `require("circ_a")`)
	circL := newSandboxedState()
	installJailedRequire(circL, circDir, nil, nil)
	if err := circL.DoString(`require("circ_a")`); err == nil || !strings.Contains(err.Error(), "loop") {
		circL.Close()
		t.Fatalf("expected circular require error, got %v", err)
	}
	circL.Close()

	// Test mode aliases i, t, c, o and skein.action.exec errors.
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	var hit []string
	reg.Register("alias.hit", "alias hit", func(args map[string]string) error {
		hit = append(hit, args["m"])
		return nil
	})
	eng := vim.NewEngine(reg)
	mgr := NewManager(Options{HomeDir: home, Engine: eng})
	defer mgr.Close()

	writeTestFile(t, filepath.Join(home, "init.lua"), `
local okMissing, errMissing = skein.action.exec("does.not.exist")
assert(not okMissing and string.find(errMissing, "unknown action", 1, true))

skein.keymap.set("i", "<C-y>", "alias.hit", { args = { m = "i" } })
skein.keymap.set("t", "<C-y>", "alias.hit", { args = { m = "t" } })
skein.keymap.set("c", "<C-y>", "alias.hit", { args = { m = "c" } })
skein.keymap.set("o", "<C-y>", "alias.hit", { args = { m = "o" } })
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload failed: err=%v diags=%+v", err, diags)
	}

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, m := range []vim.Mode{vim.ModeInsert, vim.ModeTerminal, vim.ModeCommand, vim.ModeOpPending} {
		eng.SetMode(m)
		if act, ok := eng.Dispatch(now, "<C-y>"); !ok || act != "alias.hit" {
			t.Fatalf("mode %s <C-y> = (%q, %v), want alias.hit", m, act, ok)
		}
	}
	if !slices.Equal(hit, []string{"i", "t", "c", "o"}) {
		t.Fatalf("alias hits = %v, want [i t c o]", hit)
	}
}

func TestWorkspaceSnapshotAndRemapCycleDetectionRollback(t *testing.T) {
	// 1. Without WorkspaceSnapshot callback, skein.state.workspace() returns a read-only empty table {}.
	emptyHome := t.TempDir()
	emptyMgr := NewManager(Options{HomeDir: emptyHome})
	defer emptyMgr.Close()

	writeTestFile(t, filepath.Join(emptyHome, "init.lua"), `
local ws = skein.state.workspace()
assert(type(ws) == "table", "workspace() must return a table")
assert(next(ws) == nil and #ws == 0, "workspace() without callback must be empty")
local ok = pcall(function() ws.injected = true end)
assert(not ok, "empty workspace() table must be read-only")
`)
	if diags, err := emptyMgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("empty workspace Reload failed: err=%v diags=%+v", err, diags)
	}

	// 2. With WorkspaceSnapshot callback, skein.state.workspace() returns live read-only copies,
	// and remap=true self/mutual cycles emit DiagCodeLuaInvalidAPI while rolling back to the previous VM.
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	var aliveHits int
	reg.Register("go.ping", "ping", func(map[string]string) error {
		aliveHits++
		return nil
	})
	eng := vim.NewEngine(reg)

	var wsMu sync.Mutex
	activeSession := "sess-alpha"
	composerHasDraft := true

	var lastDiags []config.Diagnostic
	mgr := NewManager(Options{
		HomeDir: home,
		Engine:  eng,
		WorkspaceSnapshot: func() map[string]any {
			wsMu.Lock()
			defer wsMu.Unlock()
			return map[string]any{
				"active_session_id":  activeSession,
				"focused_pane":       "timeline",
				"open_panes":         []string{"sidebar", "timeline", "diff"},
				"composer_has_draft": composerHasDraft,
				"turn_count":         3,
				"worktree": map[string]any{
					"branch": "feat/vim",
					"dirty":  true,
				},
			}
		},
		OnDiagnostics: func(d []config.Diagnostic) {
			lastDiags = d
		},
	})
	defer mgr.Close()

	initPath := filepath.Join(home, "init.lua")
	writeTestFile(t, initPath, `
local ws = skein.state.workspace()
assert(ws.active_session_id == "sess-alpha")
assert(ws.focused_pane == "timeline")
assert(ws.composer_has_draft == true)
assert(ws.turn_count == 3)
assert(#ws.open_panes == 3 and ws.open_panes[3] == "diff")
assert(ws.worktree.branch == "feat/vim" and ws.worktree.dirty == true)

local okTop = pcall(function() ws.extra = "nope" end)
assert(not okTop, "top-level workspace snapshot must be read-only")
local okNested = pcall(function() ws.worktree.extra = "nope" end)
assert(not okNested, "nested workspace snapshot table must be read-only")

skein.action.register("ws.check", "Check live workspace", function()
	local cur = skein.state.workspace()
	skein.kv.set("seen_session", cur.active_session_id .. ":" .. tostring(cur.composer_has_draft))
end)
skein.keymap.set("n", "<Leader>w", "ws.check")

-- Valid noremap key swap (remap = false) must NOT be flagged as a cycle
skein.keymap.set("n", "j", "k", { remap = false })
skein.keymap.set("n", "k", "j", { remap = false })
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("baseline workspace Reload failed: err=%v diags=%+v", err, diags)
	}

	// Mutate host state and verify live read via registered Lua action.
	wsMu.Lock()
	activeSession = "sess-beta"
	composerHasDraft = false
	wsMu.Unlock()

	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "w"); !ok || act != "ws.check" {
		t.Fatalf("<Leader>w = (%q, %v), want ws.check", act, ok)
	}
	mgr.kvMu.RLock()
	seenSession := mgr.kv["seen_session"]
	mgr.kvMu.RUnlock()
	if seenSession != "sess-beta:false" {
		t.Fatalf("seen_session = %v, want sess-beta:false", seenSession)
	}

	// 3. Direct self-loop with remap = true must fail with DiagCodeLuaInvalidAPI and roll back atomically.
	writeTestFile(t, initPath, `
skein.action.register("poison.self", "Should not commit", function() end)
skein.keymap.set("n", "Q", "Q", { remap = true })
`)
	diags, err := mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaInvalidAPI || diags[0].File != initPath || diags[0].Line != 3 {
		t.Fatalf("self-loop Reload = (diags=%+v, err=%v), want ERR_LUA_INVALID_API at line 3", diags, err)
	}
	if len(lastDiags) != 1 || lastDiags[0].Code != DiagCodeLuaInvalidAPI {
		t.Fatalf("OnDiagnostics = %+v, want ERR_LUA_INVALID_API", lastDiags)
	}
	if !reg.Has("ws.check") || reg.Has("poison.self") {
		t.Fatalf("VM rollback failed on self-loop: ws.check=%v poison.self=%v", reg.Has("ws.check"), reg.Has("poison.self"))
	}

	// 4. Mutual remap cycle across <Leader> / <Space> expansion must also fail and roll back atomically.
	writeTestFile(t, initPath, `
skein.keymap.set("n", "<Leader>x", "W", { remap = true })
skein.keymap.set("n", "W", "5<Space>x", { remap = true })
`)
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 1 || diags[0].Code != DiagCodeLuaInvalidAPI || diags[0].File != initPath || diags[0].Line != 3 {
		t.Fatalf("mutual cycle Reload = (diags=%+v, err=%v), want ERR_LUA_INVALID_API at line 3", diags, err)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "w"); !ok || act != "ws.check" {
		t.Fatalf("baseline keymap lost after mutual cycle rollback: (%q, %v)", act, ok)
	}

	// 5. Cycle broken before end of reload via keymap.del is accepted cleanly.
	writeTestFile(t, initPath, `
skein.keymap.set("n", "Q", "W", { remap = true })
skein.keymap.set("n", "W", "Q", { remap = true })
skein.keymap.del("n", "W")
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("cycle broken via keymap.del should succeed: err=%v diags=%+v", err, diags)
	}
}

func TestReloadAndClosePreserveOverriddenBuiltinActionSpecs(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()

	var builtinYankHits int
	var builtinSidebarHits int
	reg.Register(vim.ActionTimelineYankMsg, "Built-in yank message", func(map[string]string) error {
		builtinYankHits++
		return nil
	})
	reg.Register(vim.ActionToggleSidebar, "Built-in toggle sidebar", func(map[string]string) error {
		builtinSidebarHits++
		return nil
	})
	reg.Register("builtin.noop", "Built-in nil handler", nil)

	eng := vim.NewEngine(reg)
	mgr := NewManager(Options{HomeDir: home, Engine: eng})

	initPath := filepath.Join(home, "init.lua")

	// Reload 1: override built-in timeline.yank_msg & builtin.noop, and add plugin-only custom.alpha.
	writeTestFile(t, initPath, `
skein.action.register("timeline.yank_msg", "Lua yank v1", function()
	skein.kv.set("yank_ver", "v1")
end)
skein.action.register("builtin.noop", "Lua noop override", function()
	skein.kv.set("noop_ver", "lua")
end)
skein.action.register("custom.alpha", "Plugin-only alpha", function()
	skein.kv.set("alpha_ran", true)
end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload 1 failed: err=%v diags=%+v", err, diags)
	}
	if got := reg.Description(vim.ActionTimelineYankMsg); got != "Lua yank v1" {
		t.Fatalf("Reload 1 description = %q, want Lua yank v1", got)
	}
	if err := reg.Execute(vim.ActionTimelineYankMsg, nil); err != nil {
		t.Fatalf("Execute overridden timeline.yank_msg (v1): %v", err)
	}
	if builtinYankHits != 0 {
		t.Fatalf("builtinYankHits after Lua v1 = %d, want 0", builtinYankHits)
	}

	// Reload 2: still overrides timeline.yank_msg (v2), drops custom.alpha & builtin.noop, adds custom.beta.
	writeTestFile(t, initPath, `
skein.action.register("timeline.yank_msg", "Lua yank v2", function()
	skein.kv.set("yank_ver", "v2")
end)
skein.action.register("custom.beta", "Plugin-only beta", function()
	-- Dynamically override panel.toggle_sidebar at runtime (!vm.loading)
	skein.action.register("panel.toggle_sidebar", "Lua runtime sidebar", function()
		skein.kv.set("runtime_sidebar", "lua")
	end)
end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload 2 failed: err=%v diags=%+v", err, diags)
	}
	if reg.Has("custom.alpha") {
		t.Fatal("expected plugin-only custom.alpha to be unregistered in Reload 2")
	}
	if !reg.Has("builtin.noop") || reg.Description("builtin.noop") != "Built-in nil handler" {
		t.Fatalf("expected builtin.noop restored in Reload 2, has=%v desc=%q", reg.Has("builtin.noop"), reg.Description("builtin.noop"))
	}
	if spec, ok := reg.Spec("builtin.noop"); !ok || spec.Handler != nil {
		t.Fatalf("expected builtin.noop nil Handler restored, ok=%v spec=%+v", ok, spec)
	}
	if err := reg.Execute(vim.ActionTimelineYankMsg, nil); err != nil {
		t.Fatalf("Execute overridden timeline.yank_msg (v2): %v", err)
	}
	mgr.kvMu.RLock()
	yankVer := mgr.kv["yank_ver"]
	mgr.kvMu.RUnlock()
	if yankVer != "v2" || builtinYankHits != 0 {
		t.Fatalf("after Reload 2: yank_ver=%v builtinYankHits=%d", yankVer, builtinYankHits)
	}

	// Trigger runtime (!vm.loading) override of built-in ui.toggle_sidebar via custom.beta.
	if err := reg.Execute("custom.beta", nil); err != nil {
		t.Fatalf("Execute custom.beta: %v", err)
	}
	if got := reg.Description(vim.ActionToggleSidebar); got != "Lua runtime sidebar" {
		t.Fatalf("runtime override description = %q, want Lua runtime sidebar", got)
	}
	if err := reg.Execute(vim.ActionToggleSidebar, nil); err != nil {
		t.Fatalf("Execute runtime overridden ui.toggle_sidebar: %v", err)
	}
	if builtinSidebarHits != 0 {
		t.Fatalf("builtinSidebarHits during runtime override = %d, want 0", builtinSidebarHits)
	}

	// Reload 3: broken Lua syntax must roll back without losing shadowed original ActionSpecs.
	writeTestFile(t, initPath, "local broken = (\n")
	if diags, err := mgr.Reload(); err == nil || len(diags) == 0 {
		t.Fatalf("expected syntax failure in Reload 3, got diags=%+v err=%v", diags, err)
	}

	// Reload 4: script no longer overrides timeline.yank_msg or ui.toggle_sidebar; keeps custom.gamma.
	// Original built-in specs MUST be restored (never deleted!).
	writeTestFile(t, initPath, `
skein.action.register("custom.gamma", "Plugin-only gamma", function() end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload 4 failed: err=%v diags=%+v", err, diags)
	}
	if reg.Has("custom.beta") || !reg.Has("custom.gamma") {
		t.Fatalf("Reload 4 plugin-only actions mismatch: beta=%v gamma=%v", reg.Has("custom.beta"), reg.Has("custom.gamma"))
	}
	if !reg.Has(vim.ActionTimelineYankMsg) || reg.Description(vim.ActionTimelineYankMsg) != "Built-in yank message" {
		t.Fatalf("timeline.yank_msg was not restored in Reload 4: has=%v desc=%q",
			reg.Has(vim.ActionTimelineYankMsg), reg.Description(vim.ActionTimelineYankMsg))
	}
	if err := reg.Execute(vim.ActionTimelineYankMsg, nil); err != nil || builtinYankHits != 1 {
		t.Fatalf("restored timeline.yank_msg failed: err=%v builtinYankHits=%d", err, builtinYankHits)
	}
	if !reg.Has(vim.ActionToggleSidebar) || reg.Description(vim.ActionToggleSidebar) != "Built-in toggle sidebar" {
		t.Fatalf("ui.toggle_sidebar was not restored in Reload 4: has=%v desc=%q",
			reg.Has(vim.ActionToggleSidebar), reg.Description(vim.ActionToggleSidebar))
	}
	if err := reg.Execute(vim.ActionToggleSidebar, nil); err != nil || builtinSidebarHits != 1 {
		t.Fatalf("restored ui.toggle_sidebar failed: err=%v builtinSidebarHits=%d", err, builtinSidebarHits)
	}

	// Reload 5 + Close(): override timeline.yank_msg again, then Close() must restore built-in and remove custom.gamma.
	writeTestFile(t, initPath, `
skein.action.register("timeline.yank_msg", "Lua yank v3", function() end)
skein.action.register("custom.gamma", "Plugin-only gamma", function() end)
`)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload 5 failed: err=%v diags=%+v", err, diags)
	}
	mgr.Close()

	if reg.Has("custom.gamma") {
		t.Fatal("expected custom.gamma unregistered after Close()")
	}
	if !reg.Has(vim.ActionTimelineYankMsg) || reg.Description(vim.ActionTimelineYankMsg) != "Built-in yank message" {
		t.Fatalf("timeline.yank_msg not restored on Close(): has=%v desc=%q",
			reg.Has(vim.ActionTimelineYankMsg), reg.Description(vim.ActionTimelineYankMsg))
	}
	if err := reg.Execute(vim.ActionTimelineYankMsg, nil); err != nil || builtinYankHits != 2 {
		t.Fatalf("restored timeline.yank_msg after Close() failed: err=%v builtinYankHits=%d", err, builtinYankHits)
	}
}

func findEffectiveBinding(bindings []vim.EffectiveBinding, mode vim.Mode, ctx vim.Context, seq string) (vim.EffectiveBinding, bool) {
	for _, b := range bindings {
		if b.Mode == mode && b.Context == ctx && b.Sequence == seq {
			return b, true
		}
	}
	return vim.EffectiveBinding{}, false
}

func TestBuiltinPluginsLoadHeadlessAndTOMLPrecedence(t *testing.T) {
	// Even if a disk dir has broken init.lua, DisableDiskDiscovery: true must skip disk and still load embedded built-ins.
	brokenHome := t.TempDir()
	writeTestFile(t, filepath.Join(brokenHome, "init.lua"), "local broken = (\n")

	reg := vim.NewActionRegistry()
	var flashHits, customHits int
	reg.Register(vim.ActionFlashStart, "Flash jump", func(map[string]string) error {
		flashHits++
		return nil
	})
	reg.Register("custom.s_override", "Custom S", func(map[string]string) error {
		customHits++
		return nil
	})

	eng := vim.NewEngine(reg)
	flashRT := flash.NewRuntime(eng)
	wkRT := whichkey.NewRuntime(eng)

	// Pre-mutate runtimes to prove Reload resets and applies embedded scripts cleanly.
	scFalse := false
	flashRT.Configure(flash.Config{LabelsQwerty: "xyz", SmartCase: &scFalse})
	zeroDelay := 0
	wkRT.Configure(whichkey.Config{DelayMS: &zeroDelay})

	mgr := NewManager(Options{
		HomeDir:              brokenHome,
		DisableDiskDiscovery: true,
		Engine:               eng,
		FlashRuntime:         flashRT,
		WhichKeyRuntime:      wkRT,
	})
	defer mgr.Close()

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("headless Reload() failed: err=%v diags=%+v", err, diags)
	}

	// Verify embedded flash keybinding lives at Layer 2 SourceBuiltinPlugin.
	eb, ok := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s")
	if !ok {
		t.Fatal("expected 's' binding from embedded flash/init.lua")
	}
	if eb.ActionID != vim.ActionFlashStart || eb.Source != vim.SourceBuiltinPlugin {
		t.Fatalf("'s' binding = %+v, want ActionID=%q Source=%q", eb, vim.ActionFlashStart, vim.SourceBuiltinPlugin)
	}

	// Verify FlashRuntime and WhichKeyRuntime received embedded config values.
	if !flashRT.Enabled() {
		t.Fatal("expected flashRuntime enabled")
	}
	fcfg := flashRT.Config()
	if fcfg.LabelsQwerty != flash.DefaultLabelsQwerty || fcfg.LabelsColemak != flash.DefaultLabelsColemak || fcfg.SmartCase == nil || !*fcfg.SmartCase {
		t.Fatalf("unexpected flash config after embedded reload: %+v", fcfg)
	}
	if !wkRT.Enabled() || wkRT.Delay() != 250*time.Millisecond {
		t.Fatalf("unexpected which-key runtime state: enabled=%v delay=%v", wkRT.Enabled(), wkRT.Delay())
	}
	wkCfg := wkRT.Config()
	if spec, exists := wkCfg.Groups["<Leader>a"]; !exists || spec.ID != "approval" || spec.Label != "+approval" {
		t.Fatalf("unexpected which-key <Leader>a group: exists=%v spec=%+v", exists, spec)
	}

	// Verify PluginStatuses and ActionOwnerPlugin.
	statuses := mgr.PluginStatuses()
	if len(statuses) != 2 || statuses[0].ID != "flash" || statuses[1].ID != "which-key" {
		t.Fatalf("PluginStatuses() = %+v, want [flash, which-key]", statuses)
	}
	for _, st := range statuses {
		if !st.Builtin || !st.Enabled || st.Overridden {
			t.Fatalf("unexpected built-in status: %+v", st)
		}
		if st.Name == "" || st.NameZh == "" || st.Description == "" || st.DescriptionZh == "" {
			t.Fatalf("missing bilingual metadata on status: %+v", st)
		}
	}
	if got := mgr.ActionOwnerPlugin(vim.ActionFlashStart); got != "flash" {
		t.Fatalf("ActionOwnerPlugin(nav.flash) = %q, want flash", got)
	}
	if got := mgr.ActionOwnerPlugin(vim.ActionWhichKeyShow); got != "which-key" {
		t.Fatalf("ActionOwnerPlugin(whichkey.show) = %q, want which-key", got)
	}
	if got := mgr.ActionOwnerPlugin(vim.ActionNavDown); got != "" {
		t.Fatalf("ActionOwnerPlugin(nav.down) = %q, want empty", got)
	}

	// Precedence: keymap.toml (Layer 4 SourceTOML) overrides embedded plugins/flash/init.lua (Layer 2).
	if diags, err := eng.LoadTOML([]byte(`
[[bind]]
mode = "n"
context = "global"
keys = "s"
action = "custom.s_override"
desc = "Override s from TOML"
`), nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML override failed: err=%v diags=%+v", err, diags)
	}
	// Reloading plugins again must keep Layer 4 TOML winning over Layer 2 built-in plugin!
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("second Reload() after LoadTOML failed: err=%v diags=%+v", err, diags)
	}
	eb, ok = findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s")
	if !ok || eb.ActionID != "custom.s_override" || eb.Source != vim.SourceTOML {
		t.Fatalf("'s' after TOML override = (%+v, %v), want custom.s_override / SourceTOML", eb, ok)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if act, dispatched := eng.Dispatch(now, "s"); !dispatched || act != "custom.s_override" || customHits != 1 || flashHits != 0 {
		t.Fatalf("Dispatch('s') = (%q, %v) customHits=%d flashHits=%d", act, dispatched, customHits, flashHits)
	}

	// Precedence: keymap.toml unbind = true removes built-in plugin binding cleanly.
	if diags, err := eng.LoadTOML([]byte(`
[[bind]]
mode = "n"
context = "global"
keys = "s"
unbind = true
`), nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML unbind failed: err=%v diags=%+v", err, diags)
	}
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload() after TOML unbind failed: err=%v diags=%+v", err, diags)
	}
	if _, exists := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s"); exists {
		t.Fatal("expected 's' to remain unbound via TOML Layer 4")
	}

	// Empty HomeDir without DisableDiskDiscovery also runs headless without touching OS ~/.skein.
	headlessEng := vim.NewEngine(nil)
	headlessMgr := NewManager(Options{Engine: headlessEng})
	defer headlessMgr.Close()
	if diags, err := headlessMgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("empty HomeDir Reload() failed: err=%v diags=%+v", err, diags)
	}
	if _, exists := findEffectiveBinding(headlessEng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s"); !exists {
		t.Fatal("expected embedded flash binding with empty HomeDir")
	}
	headlessMgr.Close()
	if _, exists := findEffectiveBinding(headlessEng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s"); exists {
		t.Fatal("expected built-in plugin bindings cleared after Close()")
	}
}

func TestDisableBuiltinAndUserPlugins(t *testing.T) {
	home := t.TempDir()
	eng := vim.NewEngine(nil)
	flashRT := flash.NewRuntime(eng)
	wkRT := whichkey.NewRuntime(eng)

	writeTestFile(t, filepath.Join(home, "plugins", "my_helper.lua"), `
skein.action.register("my_helper.ping", "Ping", function() end)
skein.keymap.set("n", "<Leader>mp", "my_helper.ping")
`)

	var disabledMu sync.Mutex
	disabledList := []string{"flash", "which-key", "my_helper"}

	mgr := NewManager(Options{
		HomeDir:         home,
		Engine:          eng,
		FlashRuntime:    flashRT,
		WhichKeyRuntime: wkRT,
		DisabledPlugins: func() []string {
			disabledMu.Lock()
			defer disabledMu.Unlock()
			return slices.Clone(disabledList)
		},
	})
	defer mgr.Close()

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload with disabled plugins failed: err=%v diags=%+v", err, diags)
	}

	if _, exists := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s"); exists {
		t.Fatal("expected 's' binding absent when flash is disabled")
	}
	if flashRT.Enabled() {
		t.Fatal("expected flashRuntime.Enabled() == false when flash is disabled")
	}
	if wkRT.Enabled() {
		t.Fatal("expected whichKeyRuntime.Enabled() == false when which-key is disabled")
	}
	if eng.Registry().Has("my_helper.ping") {
		t.Fatal("expected disabled user plugin action not registered")
	}
	if got := mgr.ActionOwnerPlugin(vim.ActionFlashStart); got != "" {
		t.Fatalf("ActionOwnerPlugin(nav.flash) while disabled = %q, want empty", got)
	}
	if got := mgr.ActionOwnerPlugin(vim.ActionWhichKeyShow); got != "" {
		t.Fatalf("ActionOwnerPlugin(whichkey.show) while disabled = %q, want empty", got)
	}
	if got := mgr.ActionOwnerPlugin("my_helper.ping"); got != "" {
		t.Fatalf("ActionOwnerPlugin(my_helper.ping) while disabled = %q, want empty", got)
	}

	statuses := mgr.PluginStatuses()
	if len(statuses) != 3 {
		t.Fatalf("len(PluginStatuses) = %d, want 3 (%+v)", len(statuses), statuses)
	}
	if statuses[0].ID != "flash" || statuses[0].Enabled || statuses[0].Overridden {
		t.Fatalf("flash status = %+v, want Enabled=false Overridden=false", statuses[0])
	}
	if statuses[1].ID != "which-key" || statuses[1].Enabled || statuses[1].Overridden {
		t.Fatalf("which-key status = %+v, want Enabled=false Overridden=false", statuses[1])
	}
	if statuses[2].ID != "my_helper" || statuses[2].Builtin || statuses[2].Enabled {
		t.Fatalf("my_helper status = %+v, want Builtin=false Enabled=false", statuses[2])
	}

	// Re-enable all plugins via ConfigProvider fallback (testing ConfigProvider.Current().Config.Plugins.Disabled).
	cfgSnap := &config.Snapshot{
		HomeDir: home,
		Config:  config.DefaultConfig(),
	}
	cfgSnap.Config.Plugins.Disabled = []string{"FLASH"}
	mgrCfg := NewManager(Options{
		HomeDir:         home,
		Engine:          eng,
		ConfigProvider:  staticConfigProvider{snap: cfgSnap},
		FlashRuntime:    flashRT,
		WhichKeyRuntime: wkRT,
	})
	defer mgrCfg.Close()

	if diags, err := mgrCfg.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload with ConfigProvider disabled failed: err=%v diags=%+v", err, diags)
	}
	if flashRT.Enabled() {
		t.Fatal("expected flash disabled via ConfigProvider (case-insensitive)")
	}
	if !wkRT.Enabled() {
		t.Fatal("expected which-key enabled when only flash is in Config.Plugins.Disabled")
	}
	if got := mgrCfg.ActionOwnerPlugin("my_helper.ping"); got != "my_helper" {
		t.Fatalf("ActionOwnerPlugin(my_helper.ping) = %q, want my_helper", got)
	}
}

func TestUserDirectoryOverrideAtomicRollbackAndDirectoryRequire(t *testing.T) {
	home := t.TempDir()
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	flashRT := flash.NewRuntime(eng)
	wkRT := whichkey.NewRuntime(eng)

	// User directory override for flash + user directory override for which-key + helper dir module required via require().
	flashOverridePath := filepath.Join(home, "plugins", "flash", "init.lua")
	writeTestFile(t, flashOverridePath, `
skein.flash.configure({
	labels_qwerty = "qwertasdfg",
	smartcase = false,
})
skein.keymap.set("n", "gs", "nav.flash", { context = "global", desc = "Custom Flash jump" })
`)
	writeTestFile(t, filepath.Join(home, "plugins", "which-key", "init.lua"), `
skein.whichkey.configure({
	delay_ms = 120,
	groups = {
		["<Leader>x"] = "+custom",
		["<Leader>z"] = { id = "zen", label = "+zen" },
	},
})
`)
	writeTestFile(t, filepath.Join(home, "plugins", "dirmod", "init.lua"), `
skein.action.register("dirmod.hello", "Hello from dirmod", function() end)
return { tag = "dirmod-ok" }
`)
	writeTestFile(t, filepath.Join(home, "init.lua"), `
local dm = require("dirmod")
assert(dm.tag == "dirmod-ok", "directory module require() must resolve plugins/<name>/init.lua")
`)

	mgr := NewManager(Options{
		HomeDir:         home,
		Engine:          eng,
		FlashRuntime:    flashRT,
		WhichKeyRuntime: wkRT,
	})
	defer mgr.Close()

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("override Reload() failed: err=%v diags=%+v", err, diags)
	}

	// Embedded 's' binding must NOT exist because embedded flash/init.lua was skipped!
	if _, exists := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "s"); exists {
		t.Fatal("expected embedded 's' binding skipped when user plugins/flash/init.lua overrides flash")
	}
	// User's 'gs' binding must exist at Layer 5 SourcePlugin!
	eb, ok := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "gs")
	if !ok || eb.ActionID != vim.ActionFlashStart || eb.Source != vim.SourcePlugin {
		t.Fatalf("'gs' override binding = (%+v, %v), want nav.flash / SourcePlugin", eb, ok)
	}
	fcfg := flashRT.Config()
	if fcfg.LabelsQwerty != "qwertasdfg" || fcfg.LabelsColemak != flash.DefaultLabelsColemak || fcfg.SmartCase == nil || *fcfg.SmartCase {
		t.Fatalf("flash config after user override = %+v", fcfg)
	}
	if !flashRT.Enabled() {
		t.Fatal("expected flashRuntime enabled under user override")
	}
	if wkRT.Delay() != 120*time.Millisecond {
		t.Fatalf("which-key delay = %v, want 120ms", wkRT.Delay())
	}
	wkCfg := wkRT.Config()
	if wkCfg.Groups["<Leader>x"].Label != "+custom" {
		t.Fatalf("<Leader>x group = %+v, want +custom", wkCfg.Groups["<Leader>x"])
	}
	if wkCfg.Groups["<Leader>z"] != (whichkey.GroupSpec{ID: "zen", Label: "+zen"}) {
		t.Fatalf("<Leader>z group = %+v, want {ID:zen Label:+zen}", wkCfg.Groups["<Leader>z"])
	}

	// Verify PluginStatuses marks flash & which-key as Overridden=true and lists dirmod as user-only.
	statuses := mgr.PluginStatuses()
	if len(statuses) != 3 || statuses[0].ID != "flash" || statuses[1].ID != "which-key" || statuses[2].ID != "dirmod" {
		t.Fatalf("PluginStatuses() = %+v", statuses)
	}
	if !statuses[0].Builtin || !statuses[0].Enabled || !statuses[0].Overridden || statuses[0].ScriptPath != flashOverridePath {
		t.Fatalf("flash override status = %+v", statuses[0])
	}
	if !statuses[1].Builtin || !statuses[1].Enabled || !statuses[1].Overridden {
		t.Fatalf("which-key override status = %+v", statuses[1])
	}
	if statuses[2].Builtin || !statuses[2].Enabled || statuses[2].Overridden {
		t.Fatalf("dirmod status = %+v", statuses[2])
	}

	// Atomic rollback 1: syntax error in plugins/flash/init.lua preserves previous FlashRuntime config & bindings!
	writeTestFile(t, flashOverridePath, "skein.flash.configure({\n")
	diags, err := mgr.Reload()
	if err == nil || len(diags) == 0 || diags[0].Code != DiagCodeLuaSyntax {
		t.Fatalf("syntax error Reload = (diags=%+v, err=%v), want ERR_LUA_SYNTAX", diags, err)
	}
	if got := flashRT.Config(); got.LabelsQwerty != "qwertasdfg" || got.SmartCase == nil || *got.SmartCase {
		t.Fatalf("flash config mutated on syntax rollback: %+v", got)
	}
	if eb, exists := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "gs"); !exists || eb.ActionID != vim.ActionFlashStart {
		t.Fatalf("'gs' binding lost on syntax rollback: (%+v, %v)", eb, exists)
	}

	// Atomic rollback 2: ERR_LUA_INVALID_API in flash.configure and whichkey.configure preserves prior state!
	writeTestFile(t, flashOverridePath, `
skein.flash.configure({ labels_qwerty = "should_not_commit", bogus_key = 123 })
skein.whichkey.configure({ delay_ms = -5 })
`)
	diags, err = mgr.Reload()
	if err == nil || len(diags) != 2 || diags[0].Code != DiagCodeLuaInvalidAPI || diags[1].Code != DiagCodeLuaInvalidAPI {
		t.Fatalf("invalid API Reload = (diags=%+v, err=%v), want 2x ERR_LUA_INVALID_API", diags, err)
	}
	if got := flashRT.Config(); got.LabelsQwerty != "qwertasdfg" {
		t.Fatalf("flash config mutated on invalid API rollback: %+v", got)
	}
	if wkRT.Delay() != 120*time.Millisecond {
		t.Fatalf("which-key delay mutated on invalid API rollback: %v", wkRT.Delay())
	}
	if eb, exists := findEffectiveBinding(eng.EffectiveBindings(), vim.ModeNormal, vim.CtxGlobal, "gs"); !exists || eb.ActionID != vim.ActionFlashStart {
		t.Fatalf("'gs' binding lost on invalid API rollback: (%+v, %v)", eb, exists)
	}
}

func TestEnsurePluginOverrideScriptNoClobber(t *testing.T) {
	home := t.TempDir()
	mgr := NewManager(Options{HomeDir: home})
	defer mgr.Close()

	// Unknown plugin ID must return error.
	if _, err := mgr.EnsurePluginOverrideScript("does-not-exist"); err == nil {
		t.Fatal("expected error for unknown built-in plugin ID")
	}

	// First call materializes <home>/plugins/flash/init.lua with embedded script contents.
	gotPath, err := mgr.EnsurePluginOverrideScript("FLASH")
	if err != nil {
		t.Fatalf("EnsurePluginOverrideScript(FLASH) error: %v", err)
	}
	wantPath, err := filepath.Abs(filepath.Join(home, "plugins", "flash", "init.lua"))
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	if gotPath != wantPath {
		t.Fatalf("override path = %q, want %q", gotPath, wantPath)
	}

	raw, err := os.ReadFile(gotPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", gotPath, err)
	}
	bp, ok := plugins.LookupBuiltin("flash")
	if !ok {
		t.Fatal("LookupBuiltin(flash) failed")
	}
	if string(raw) != bp.Script {
		t.Fatalf("materialized script mismatch:\ngot:\n%s\nwant:\n%s", string(raw), bp.Script)
	}

	// Customize file and invoke EnsurePluginOverrideScript again: MUST NOT overwrite!
	customContent := "-- user custom flash override\nskein.flash.configure({ smartcase = false })\n"
	writeTestFile(t, gotPath, customContent)

	gotPath2, err := mgr.EnsurePluginOverrideScript("flash")
	if err != nil {
		t.Fatalf("second EnsurePluginOverrideScript(flash) error: %v", err)
	}
	if gotPath2 != wantPath {
		t.Fatalf("second override path = %q, want %q", gotPath2, wantPath)
	}
	raw2, err := os.ReadFile(gotPath2)
	if err != nil {
		t.Fatalf("ReadFile after second call: %v", err)
	}
	if string(raw2) != customContent {
		t.Fatalf("EnsurePluginOverrideScript overwrote existing user customization: got %q", string(raw2))
	}
}

func TestFlashWhichKeyConfigureValidationAndDirPluginOwnership(t *testing.T) {
	home := t.TempDir()
	eng := vim.NewEngine(nil)
	flashRT := flash.NewRuntime(eng)
	wkRT := whichkey.NewRuntime(eng)

	writeTestFile(t, filepath.Join(home, "plugins", "dir_ext", "init.lua"), `
local sub = require("dir_ext.sub")
skein.action.register("dir_ext.run", "Run dir_ext", function()
	skein.kv.set("dir_ext_tag", sub.tag)
end)
`)
	writeTestFile(t, filepath.Join(home, "plugins", "dir_ext", "sub.lua"), `
return { tag = "sub-ok" }
`)

	mgr := NewManager(Options{
		HomeDir:         home,
		Engine:          eng,
		FlashRuntime:    flashRT,
		WhichKeyRuntime: wkRT,
	})
	defer mgr.Close()

	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("Reload with dir_ext failed: err=%v diags=%+v", err, diags)
	}
	if got := mgr.ActionOwnerPlugin("dir_ext.run"); got != "dir_ext" {
		t.Fatalf("ActionOwnerPlugin(dir_ext.run) = %q, want dir_ext", got)
	}
	statuses := mgr.PluginStatuses()
	if len(statuses) != 3 || statuses[2].ID != "dir_ext" || !slices.Equal(statuses[2].ProvidesActions, []string{"dir_ext.run"}) {
		t.Fatalf("dir_ext status = %+v", statuses)
	}

	// Verify comprehensive ERR_LUA_INVALID_API validation for skein.flash.configure and skein.whichkey.configure.
	invalidScripts := []struct {
		name string
		code string
	}{
		{name: "flash_non_table", code: `skein.flash.configure("nope")`},
		{name: "flash_bad_qwerty", code: `skein.flash.configure({ labels_qwerty = 42 })`},
		{name: "flash_bad_colemak", code: `skein.flash.configure({ labels_colemak = false })`},
		{name: "flash_bad_smartcase", code: `skein.flash.configure({ smartcase = "true" })`},
		{name: "flash_unknown_key", code: `skein.flash.configure({ extra = true })`},
		{name: "wk_non_table", code: `skein.whichkey.configure(123)`},
		{name: "wk_float_delay", code: `skein.whichkey.configure({ delay_ms = 12.5 })`},
		{name: "wk_negative_delay", code: `skein.whichkey.configure({ delay_ms = -1 })`},
		{name: "wk_bad_groups_type", code: `skein.whichkey.configure({ groups = "nope" })`},
		{name: "wk_empty_group_key", code: `skein.whichkey.configure({ groups = { [""] = "+x" } })`},
		{name: "wk_empty_group_tbl", code: `skein.whichkey.configure({ groups = { ["<Leader>x"] = {} } })`},
		{name: "wk_group_unknown_key", code: `skein.whichkey.configure({ groups = { ["<Leader>x"] = { foo = "bar" } } })`},
		{name: "wk_group_bad_val", code: `skein.whichkey.configure({ groups = { ["<Leader>x"] = 99 } })`},
		{name: "wk_unknown_key", code: `skein.whichkey.configure({ extra = 1 })`},
	}

	initPath := filepath.Join(home, "init.lua")
	for _, tc := range invalidScripts {
		writeTestFile(t, initPath, tc.code+"\n")
		diags, err := mgr.Reload()
		if err == nil || len(diags) == 0 || diags[0].Code != DiagCodeLuaInvalidAPI {
			t.Fatalf("%s: Reload = (diags=%+v, err=%v), want ERR_LUA_INVALID_API", tc.name, diags, err)
		}
	}

	// Clean up init.lua and verify reload recovers cleanly.
	_ = os.Remove(initPath)
	if diags, err := mgr.Reload(); err != nil || len(diags) != 0 {
		t.Fatalf("recovery Reload failed: err=%v diags=%+v", err, diags)
	}

	// If OS permits symlinks, verify directory plugin symlink escape is rejected by discoverScripts and jailed require.
	outsideDir := t.TempDir()
	writeTestFile(t, filepath.Join(outsideDir, "init.lua"), `return { escaped = true }`)
	escapeDirLink := filepath.Join(home, "plugins", "escape_dir")
	if err := os.Symlink(outsideDir, escapeDirLink); err == nil {
		defer func() { _ = os.Remove(escapeDirLink) }()
		diags, reloadErr := mgr.Reload()
		if reloadErr == nil || len(diags) == 0 || diags[0].Code != DiagCodeLuaIO {
			t.Fatalf("expected ERR_LUA_IO for symlinked plugin dir escaping jail, got diags=%+v err=%v", diags, reloadErr)
		}
		L := newSandboxedState()
		defer L.Close()
		installJailedRequire(L, filepath.Join(home, "plugins"), nil, nil)
		if reqErr := L.DoString(`require("escape_dir")`); reqErr == nil || !strings.Contains(reqErr.Error(), "escapes") {
			t.Fatalf("expected jailed require escape error for dir symlink, got %v", reqErr)
		}
	}
}
