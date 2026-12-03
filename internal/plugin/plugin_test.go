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
	if act, ok := eng.Dispatch(now, "a"); !ok || act != "alive.act" {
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
