package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/plugins"
	"github.com/xinghe98/skein/plugins/flash"
	whichkey "github.com/xinghe98/skein/plugins/which-key"
	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"
)

const (
	defaultLoadTimeout     = 1 * time.Second
	defaultCallbackTimeout = 250 * time.Millisecond
	luaHookListenerID      = "plugin.lua"

	DiagCodeLuaSyntax     = "ERR_LUA_SYNTAX"
	DiagCodeLuaRuntime    = "ERR_LUA_RUNTIME"
	DiagCodeLuaTimeout    = "ERR_LUA_TIMEOUT"
	DiagCodeLuaInvalidAPI = "ERR_LUA_INVALID_API"
	DiagCodeLuaIO         = "ERR_LUA_IO"
)

// ConfigProvider exposes the active configuration snapshot to skein.state.config().
// *config.Manager satisfies this interface directly.
type ConfigProvider interface {
	Current() *config.Snapshot
}

// Options configures a Lua plugin Manager.
type Options struct {
	HomeDir              string
	DisableDiskDiscovery bool
	Engine               *vim.Engine
	ConfigProvider       ConfigProvider
	WorkspaceSnapshot    func() map[string]any
	FlashRuntime         *flash.Runtime
	WhichKeyRuntime      *whichkey.Runtime
	DisabledPlugins      func() []string
	LoadTimeout          time.Duration
	CallbackTimeout      time.Duration
	OnNotify             func(level, message string)
	OnDiagnostics        func([]config.Diagnostic)
}

// PluginStatus describes the discovery, enablement, and override state of a
// built-in or user-installed Lua plugin.
type PluginStatus struct {
	ID              string
	Name            string
	NameZh          string
	Version         string
	Source          string
	Description     string
	DescriptionZh   string
	ScriptPath      string
	Builtin         bool
	Enabled         bool
	Overridden      bool
	ProvidesActions []string
}

// Manager owns the sandboxed gopher-lua VM lifecycle, atomic hot-reload with
// rollback on validation/runtime failure, and re-entrant callback execution.
type Manager struct {
	homeDir              string
	disableDiskDiscovery bool
	engine               *vim.Engine
	configProvider       ConfigProvider
	workspaceSnapshot    func() map[string]any
	flashRuntime         *flash.Runtime
	whichKeyRuntime      *whichkey.Runtime
	disabledPlugins      func() []string
	loadTimeout          time.Duration
	callbackTimeout      time.Duration
	onNotify             func(level, message string)
	onDiagnostics        func([]config.Diagnostic)

	startTime     time.Time
	startWallNano int64

	reloadMu        sync.Mutex
	vmMu            *reentrantMutex
	active          *vmRuntime
	shadowedActions map[string]vim.ActionSpec
	closed          bool

	kvMu sync.RWMutex
	kv   map[string]any
}

// NewManager initializes a Lua plugin Manager from opts.
func NewManager(opts Options) *Manager {
	eng := opts.Engine
	if eng == nil {
		eng = vim.NewEngine(nil)
	}
	loadTimeout := opts.LoadTimeout
	if loadTimeout <= 0 {
		loadTimeout = defaultLoadTimeout
	}
	callbackTimeout := opts.CallbackTimeout
	if callbackTimeout <= 0 {
		callbackTimeout = defaultCallbackTimeout
	}
	homeDir := strings.TrimSpace(opts.HomeDir)
	if homeDir == "" && opts.ConfigProvider != nil {
		if snap := opts.ConfigProvider.Current(); snap != nil {
			homeDir = strings.TrimSpace(snap.HomeDir)
		}
	}
	if homeDir != "" {
		homeDir = filepath.Clean(homeDir)
	}

	now := time.Now()
	return &Manager{
		homeDir:              homeDir,
		disableDiskDiscovery: opts.DisableDiskDiscovery,
		engine:               eng,
		configProvider:       opts.ConfigProvider,
		workspaceSnapshot:    opts.WorkspaceSnapshot,
		flashRuntime:         opts.FlashRuntime,
		whichKeyRuntime:      opts.WhichKeyRuntime,
		disabledPlugins:      opts.DisabledPlugins,
		loadTimeout:          loadTimeout,
		callbackTimeout:      callbackTimeout,
		onNotify:             opts.OnNotify,
		onDiagnostics:        opts.OnDiagnostics,
		startTime:            now,
		startWallNano:        now.UnixNano(),
		vmMu:                 newReentrantMutex(),
		shadowedActions:      make(map[string]vim.ActionSpec),
		kv:                   make(map[string]any),
	}
}

// Reload executes enabled built-in embedded plugins plus (unless disk discovery
// is disabled or HomeDir is empty) <HomeDir>/init.lua and deterministically
// sorted <HomeDir>/plugins/*.lua and <HomeDir>/plugins/<dir>/init.lua scripts
// inside a fresh isolated candidate VM. On any syntax, runtime, timeout, IO, or
// API validation error, the previous live VM, actions, keybindings, hooks, and
// built-in plugin runtimes remain completely untouched.
func (m *Manager) Reload() ([]config.Diagnostic, error) {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	m.vmMu.Lock()
	closed := m.closed
	m.vmMu.Unlock()
	if closed {
		return nil, errors.New("plugin: manager is closed")
	}

	builtins, err := plugins.BuiltinPlugins()
	if err != nil {
		diags := []config.Diagnostic{{
			File:    "builtin://plugins",
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaIO,
			Message: err.Error(),
		}}
		m.emitDiagnostics(diags)
		return diags, err
	}

	homeDir := ""
	if !m.disableDiskDiscovery {
		homeDir = m.configuredHomeDir()
	}

	var initScript *discoveredScript
	var userPluginScripts []discoveredScript
	if homeDir != "" {
		scripts, ioDiags := discoverScripts(homeDir)
		if len(ioDiags) > 0 {
			m.emitDiagnostics(ioDiags)
			return ioDiags, fmt.Errorf("plugin: %s (%s)", ioDiags[0].Code, ioDiags[0].Message)
		}
		for _, s := range scripts {
			if s.isInitLua {
				cp := s
				initScript = &cp
			} else {
				userPluginScripts = append(userPluginScripts, s)
			}
		}
	}

	disabledSet := m.disabledPluginSet()

	userScriptsByID := make(map[string][]discoveredScript, len(userPluginScripts))
	for _, s := range userPluginScripts {
		key := strings.ToLower(s.pluginID)
		userScriptsByID[key] = append(userScriptsByID[key], s)
	}

	builtinByID := make(map[string]plugins.BuiltinPlugin, len(builtins))
	for _, bp := range builtins {
		builtinByID[strings.ToLower(bp.Manifest.ID)] = bp
	}

	L := newSandboxedState()
	cand := newVMRuntime(m, L)
	pluginsDir := ""
	if homeDir != "" {
		pluginsDir = filepath.Join(homeDir, "plugins")
	}
	installJailedRequire(
		L,
		pluginsDir,
		func(realPath string) {
			cand.executedFiles[realPath] = true
		},
		func(diag config.Diagnostic) string {
			token := fmt.Sprintf("__skein_req_syntax_%d__", len(cand.requireSyntaxDiags)+1)
			cand.requireSyntaxDiags[token] = diag
			return token
		},
	)
	registerSkeinAPI(cand)

	var execDiags []config.Diagnostic
	cand.flashEnabled = !disabledSet[flash.PluginID]
	cand.whichKeyEnabled = !disabledSet[whichkey.PluginID]

	// 1. Built-in embedded plugins (Layer 2 bindings when not overridden/disabled).
	for _, bp := range builtins {
		idLower := strings.ToLower(bp.Manifest.ID)
		status := PluginStatus{
			ID:              bp.Manifest.ID,
			Name:            bp.Manifest.Name,
			NameZh:          bp.Manifest.NameZh,
			Version:         bp.Manifest.Version,
			Source:          bp.Manifest.Source,
			Description:     bp.Manifest.Description,
			DescriptionZh:   bp.Manifest.DescriptionZh,
			ScriptPath:      bp.ScriptPath,
			Builtin:         true,
			Enabled:         true,
			Overridden:      false,
			ProvidesActions: append([]string(nil), bp.Manifest.ProvidesActions...),
		}

		if disabledSet[idLower] {
			status.Enabled = false
			status.Overridden = false
			cand.statuses = append(cand.statuses, status)
			continue
		}

		for _, act := range bp.Manifest.ProvidesActions {
			if act != "" {
				cand.actionOwners[act] = bp.Manifest.ID
			}
		}

		if overrides := userScriptsByID[idLower]; len(overrides) > 0 {
			status.Enabled = true
			status.Overridden = true
			status.ScriptPath = overrides[len(overrides)-1].path
			cand.statuses = append(cand.statuses, status)
			continue
		}

		cand.statuses = append(cand.statuses, status)
		if len(execDiags) == 0 {
			cand.inBuiltinPlugin = true
			cand.currentPluginID = bp.Manifest.ID
			if diag := m.runScriptSource(cand, bp.ScriptPath, []byte(bp.Script)); diag != nil {
				execDiags = append(execDiags, *diag)
			}
			cand.inBuiltinPlugin = false
			cand.currentPluginID = ""
		}
	}

	// 2. User <homeDir>/init.lua (Layer 5 bindings).
	if len(execDiags) == 0 && initScript != nil {
		if initScript.realPath == "" || !cand.executedFiles[initScript.realPath] {
			cand.inBuiltinPlugin = false
			cand.currentPluginID = ""
			if diag := m.runScript(cand, *initScript); diag != nil {
				execDiags = append(execDiags, *diag)
			} else if initScript.realPath != "" {
				cand.executedFiles[initScript.realPath] = true
			}
		}
	}

	// 3. Discovered user plugins (<homeDir>/plugins/*.lua and <homeDir>/plugins/<dir>/init.lua).
	userOnlyStatusIdx := make(map[string]int)
	for _, script := range userPluginScripts {
		idLower := strings.ToLower(script.pluginID)
		bp, isBuiltin := builtinByID[idLower]
		isDisabled := disabledSet[idLower]

		if !isBuiltin {
			if idx, exists := userOnlyStatusIdx[idLower]; exists {
				cand.statuses[idx].ScriptPath = script.path
			} else {
				userOnlyStatusIdx[idLower] = len(cand.statuses)
				cand.statuses = append(cand.statuses, PluginStatus{
					ID:         script.pluginID,
					Name:       script.pluginID,
					ScriptPath: script.path,
					Builtin:    false,
					Enabled:    !isDisabled,
					Overridden: false,
				})
			}
		}

		if isDisabled || len(execDiags) > 0 {
			continue
		}
		if script.realPath != "" && cand.executedFiles[script.realPath] {
			continue
		}

		ownerID := script.pluginID
		if isBuiltin {
			ownerID = bp.Manifest.ID
		}
		cand.inBuiltinPlugin = false
		cand.currentPluginID = ownerID
		if diag := m.runScript(cand, script); diag != nil {
			execDiags = append(execDiags, *diag)
		} else if script.realPath != "" {
			cand.executedFiles[script.realPath] = true
		}
		cand.currentPluginID = ""
	}

	// Attach actions registered via skein.action.register during named plugins to statuses.
	statusByID := make(map[string]int, len(cand.statuses))
	for i, st := range cand.statuses {
		statusByID[strings.ToLower(st.ID)] = i
	}
	for _, actID := range cand.actionOrder {
		owner := cand.actionOwners[actID]
		if owner == "" {
			continue
		}
		idx, ok := statusByID[strings.ToLower(owner)]
		if !ok {
			continue
		}
		if !stringSliceContains(cand.statuses[idx].ProvidesActions, actID) {
			cand.statuses[idx].ProvidesActions = append(cand.statuses[idx].ProvidesActions, actID)
		}
	}

	allDiags := make([]config.Diagnostic, 0, len(cand.diags)+len(execDiags))
	allDiags = append(allDiags, cand.diags...)
	allDiags = append(allDiags, execDiags...)

	if len(allDiags) == 0 {
		combinedRules := make([]vim.BindingRule, 0, len(cand.builtinRules)+len(cand.rules))
		combinedRules = append(combinedRules, cand.builtinRules...)
		combinedRules = append(combinedRules, cand.rules...)
		combinedLocs := make([]ruleSourceLoc, 0, len(cand.builtinRuleLocs)+len(cand.ruleLocs))
		combinedLocs = append(combinedLocs, cand.builtinRuleLocs...)
		combinedLocs = append(combinedLocs, cand.ruleLocs...)
		if cycleDiags := detectLuaRemapCycles(combinedRules, combinedLocs, m.engine.Leader()); len(cycleDiags) > 0 {
			allDiags = append(allDiags, cycleDiags...)
		}
	}

	if len(allDiags) > 0 {
		L.Close()
		m.emitDiagnostics(allDiags)
		first := allDiags[0]
		return allDiags, fmt.Errorf("plugin: %s at %s:%d: %s", first.Code, first.File, first.Line, first.Message)
	}

	cand.loading = false

	// Atomic commit of candidate snapshot onto Engine, runtimes, and Manager.
	m.vmMu.Lock()
	if m.closed {
		m.vmMu.Unlock()
		L.Close()
		return nil, errors.New("plugin: manager is closed")
	}

	old := m.active
	reg := m.engine.Registry()
	if old != nil {
		for _, id := range old.actionOrder {
			if _, keep := cand.actions[id]; keep {
				continue
			}
			m.releasePluginActionLocked(reg, id)
		}
	}
	for _, id := range cand.actionOrder {
		entry := cand.actions[id]
		wasOwnedByOld := false
		if old != nil {
			_, wasOwnedByOld = old.actions[id]
		}
		m.registerPluginActionLocked(reg, cand, entry.id, entry.description, entry.fn, wasOwnedByOld)
	}

	m.engine.SetBuiltinPluginBindings(cand.builtinRules)
	m.engine.SetPluginBindings(cand.rules)
	if len(cand.hooks) > 0 {
		m.engine.AddHookListener(luaHookListenerID, m.makeHookListener(cand))
	} else {
		m.engine.RemoveHookListener(luaHookListenerID)
	}

	if len(cand.kvStage) > 0 {
		m.kvMu.Lock()
		for k, v := range cand.kvStage {
			if v == kvDeleteSentinel {
				delete(m.kv, k)
			} else {
				m.kv[k] = v
			}
		}
		m.kvMu.Unlock()
	}

	m.active = cand
	if old != nil {
		old.closed = true
		if old.activeCalls == 0 {
			old.L.Close()
		}
	}

	if m.flashRuntime != nil {
		if !cand.flashEnabled {
			m.flashRuntime.SetEnabled(false)
		} else {
			m.flashRuntime.ResetConfig()
			for _, cfg := range cand.flashConfigs {
				m.flashRuntime.Configure(cfg)
			}
			m.flashRuntime.SetEnabled(true)
		}
	}
	if m.whichKeyRuntime != nil {
		if !cand.whichKeyEnabled {
			m.whichKeyRuntime.SetEnabled(false)
		} else {
			m.whichKeyRuntime.ResetConfig()
			for _, cfg := range cand.whichKeyConfigs {
				m.whichKeyRuntime.Configure(cfg)
			}
			m.whichKeyRuntime.SetEnabled(true)
		}
	}

	m.vmMu.Unlock()

	m.emitDiagnostics(nil)
	return nil, nil
}

// Close tears down all Lua hook listeners, built-in & user plugin keybindings,
// registered Lua actions, and the underlying gopher-lua VM cleanly.
func (m *Manager) Close() {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	m.vmMu.Lock()
	if m.closed {
		m.vmMu.Unlock()
		return
	}
	m.closed = true

	old := m.active
	m.active = nil

	if old != nil {
		reg := m.engine.Registry()
		for _, id := range old.actionOrder {
			m.releasePluginActionLocked(reg, id)
		}
	}
	clear(m.shadowedActions)
	m.engine.SetBuiltinPluginBindings(nil)
	m.engine.SetPluginBindings(nil)
	m.engine.RemoveHookListener(luaHookListenerID)

	if old != nil {
		old.closed = true
		if old.activeCalls == 0 {
			old.L.Close()
		}
	}
	m.vmMu.Unlock()
}

// PluginStatuses returns a defensive copy of active plugin statuses (built-in
// plugins first in canonical order, followed by user-only plugins sorted by ID).
func (m *Manager) PluginStatuses() []PluginStatus {
	m.vmMu.Lock()
	defer m.vmMu.Unlock()

	if m.active == nil || len(m.active.statuses) == 0 {
		return nil
	}
	out := make([]PluginStatus, len(m.active.statuses))
	for i, st := range m.active.statuses {
		cp := st
		if len(st.ProvidesActions) > 0 {
			cp.ProvidesActions = make([]string, len(st.ProvidesActions))
			copy(cp.ProvidesActions, st.ProvidesActions)
		}
		out[i] = cp
	}
	return out
}

// ActionOwnerPlugin returns the owning plugin ID when actionID is provided by
// an enabled built-in plugin's ProvidesActions or was registered via
// skein.action.register during a named plugin script; returns "" otherwise.
func (m *Manager) ActionOwnerPlugin(actionID string) string {
	id := strings.TrimSpace(actionID)
	if id == "" {
		return ""
	}
	m.vmMu.Lock()
	defer m.vmMu.Unlock()

	if m.active == nil {
		return ""
	}
	return m.active.actionOwners[id]
}

// EnsurePluginOverrideScript ensures <homeDir>/plugins/<id>/init.lua exists for
// a built-in plugin ID (such as "flash" or "which-key"), seeding it with the
// embedded script only when absent (never overwriting an existing user file),
// and returns its absolute path.
func (m *Manager) EnsurePluginOverrideScript(id string) (string, error) {
	bp, ok := plugins.LookupBuiltin(id)
	if !ok {
		return "", fmt.Errorf("plugin: unknown built-in plugin %q", id)
	}

	homeDir, err := m.resolveHomeDirForWrite()
	if err != nil {
		return "", err
	}

	pluginDir := filepath.Join(homeDir, "plugins", bp.Manifest.ID)
	if err := os.MkdirAll(pluginDir, 0o700); err != nil {
		return "", fmt.Errorf("plugin: create override dir %q: %w", pluginDir, err)
	}

	scriptPath := filepath.Join(pluginDir, "init.lua")
	absPath, err := filepath.Abs(scriptPath)
	if err != nil {
		return "", fmt.Errorf("plugin: resolve override path %q: %w", scriptPath, err)
	}

	f, err := os.OpenFile(absPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			st, stErr := os.Stat(absPath)
			if stErr != nil {
				return "", fmt.Errorf("plugin: stat override script %q: %w", absPath, stErr)
			}
			if st.IsDir() {
				return "", fmt.Errorf("plugin: override script path %q is a directory", absPath)
			}
			return absPath, nil
		}
		return "", fmt.Errorf("plugin: create override script %q: %w", absPath, err)
	}

	_, writeErr := f.WriteString(bp.Script)
	closeErr := f.Close()
	if writeErr != nil {
		return "", fmt.Errorf("plugin: write override script %q: %w", absPath, writeErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("plugin: close override script %q: %w", absPath, closeErr)
	}
	return absPath, nil
}

type discoveredScript struct {
	pluginID  string
	isDir     bool
	isInitLua bool
	path      string
	realPath  string
}

func (m *Manager) configuredHomeDir() string {
	if m.homeDir != "" {
		return m.homeDir
	}
	if m.configProvider != nil {
		if snap := m.configProvider.Current(); snap != nil {
			if dir := strings.TrimSpace(snap.HomeDir); dir != "" {
				return filepath.Clean(dir)
			}
		}
	}
	return ""
}

func (m *Manager) resolveHomeDirForWrite() (string, error) {
	if dir := m.configuredHomeDir(); dir != "" {
		return dir, nil
	}
	return config.ResolveHomeDir()
}

func (m *Manager) disabledPluginSet() map[string]bool {
	var raw []string
	if m.disabledPlugins != nil {
		raw = m.disabledPlugins()
	} else if m.configProvider != nil {
		if snap := m.configProvider.Current(); snap != nil {
			raw = snap.Config.Plugins.Disabled
		}
	}
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]bool, len(raw))
	for _, item := range raw {
		if norm := strings.ToLower(strings.TrimSpace(item)); norm != "" {
			out[norm] = true
		}
	}
	return out
}

func stringSliceContains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func discoverScripts(homeDir string) ([]discoveredScript, []config.Diagnostic) {
	var scripts []discoveredScript

	initPath := filepath.Join(homeDir, "init.lua")
	info, err := os.Stat(initPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, []config.Diagnostic{{
				File:    initPath,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: err.Error(),
			}}
		}
	} else if info.IsDir() {
		return nil, []config.Diagnostic{{
			File:    initPath,
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaIO,
			Message: fmt.Sprintf("%s is a directory", initPath),
		}}
	} else {
		realInit, realErr := filepath.EvalSymlinks(initPath)
		if realErr != nil {
			realInit = initPath
		}
		scripts = append(scripts, discoveredScript{
			isInitLua: true,
			path:      initPath,
			realPath:  realInit,
		})
	}

	pluginsDir := filepath.Join(homeDir, "plugins")
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return scripts, nil
		}
		return nil, []config.Diagnostic{{
			File:    pluginsDir,
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaIO,
			Message: err.Error(),
		}}
	}

	baseReal, baseErr := filepath.EvalSymlinks(pluginsDir)
	if baseErr != nil {
		baseReal = filepath.Clean(pluginsDir)
	}

	var pluginScripts []discoveredScript
	for _, entry := range entries {
		name := entry.Name()
		full := filepath.Join(pluginsDir, name)

		if strings.HasSuffix(name, ".lua") {
			st, stErr := os.Stat(full)
			if stErr != nil {
				return nil, []config.Diagnostic{{
					File:    full,
					Line:    1,
					Column:  1,
					Code:    DiagCodeLuaIO,
					Message: stErr.Error(),
				}}
			}
			if st.IsDir() {
				continue
			}
			realFile, realErr := filepath.EvalSymlinks(full)
			if realErr != nil {
				return nil, []config.Diagnostic{{
					File:    full,
					Line:    1,
					Column:  1,
					Code:    DiagCodeLuaIO,
					Message: realErr.Error(),
				}}
			}
			rel, relErr := filepath.Rel(baseReal, realFile)
			if relErr != nil || !isSubPathRel(rel) {
				return nil, []config.Diagnostic{{
					File:    full,
					Line:    1,
					Column:  1,
					Code:    DiagCodeLuaIO,
					Message: fmt.Sprintf("plugin symlink %q escapes plugins directory", full),
				}}
			}
			pluginScripts = append(pluginScripts, discoveredScript{
				pluginID: strings.TrimSuffix(name, ".lua"),
				isDir:    false,
				path:     full,
				realPath: realFile,
			})
			continue
		}

		st, stErr := os.Stat(full)
		if stErr != nil {
			if errors.Is(stErr, os.ErrNotExist) {
				continue
			}
			return nil, []config.Diagnostic{{
				File:    full,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: stErr.Error(),
			}}
		}
		if !st.IsDir() {
			continue
		}

		dirInit := filepath.Join(full, "init.lua")
		initSt, initErr := os.Stat(dirInit)
		if initErr != nil {
			if errors.Is(initErr, os.ErrNotExist) {
				continue
			}
			return nil, []config.Diagnostic{{
				File:    dirInit,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: initErr.Error(),
			}}
		}
		if initSt.IsDir() {
			return nil, []config.Diagnostic{{
				File:    dirInit,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: fmt.Sprintf("%s is a directory", dirInit),
			}}
		}

		realDir, realDirErr := filepath.EvalSymlinks(full)
		if realDirErr != nil {
			return nil, []config.Diagnostic{{
				File:    full,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: realDirErr.Error(),
			}}
		}
		dirRel, dirRelErr := filepath.Rel(baseReal, realDir)
		if dirRelErr != nil || !isSubPathRel(dirRel) {
			return nil, []config.Diagnostic{{
				File:    dirInit,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: fmt.Sprintf("plugin symlink %q escapes plugins directory", dirInit),
			}}
		}

		realInit, realInitErr := filepath.EvalSymlinks(dirInit)
		if realInitErr != nil {
			return nil, []config.Diagnostic{{
				File:    dirInit,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: realInitErr.Error(),
			}}
		}
		initRel, initRelErr := filepath.Rel(baseReal, realInit)
		if initRelErr != nil || !isSubPathRel(initRel) {
			return nil, []config.Diagnostic{{
				File:    dirInit,
				Line:    1,
				Column:  1,
				Code:    DiagCodeLuaIO,
				Message: fmt.Sprintf("plugin symlink %q escapes plugins directory", dirInit),
			}}
		}

		pluginScripts = append(pluginScripts, discoveredScript{
			pluginID: name,
			isDir:    true,
			path:     dirInit,
			realPath: realInit,
		})
	}

	sort.Slice(pluginScripts, func(i, j int) bool {
		li := strings.ToLower(pluginScripts[i].pluginID)
		lj := strings.ToLower(pluginScripts[j].pluginID)
		if li != lj {
			return li < lj
		}
		if pluginScripts[i].pluginID != pluginScripts[j].pluginID {
			return pluginScripts[i].pluginID < pluginScripts[j].pluginID
		}
		if pluginScripts[i].isDir != pluginScripts[j].isDir {
			return !pluginScripts[i].isDir
		}
		return pluginScripts[i].path < pluginScripts[j].path
	})

	scripts = append(scripts, pluginScripts...)
	return scripts, nil
}

func (m *Manager) runScript(cand *vmRuntime, script discoveredScript) *config.Diagnostic {
	data, err := os.ReadFile(script.path)
	if err != nil {
		return &config.Diagnostic{
			File:    script.path,
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaIO,
			Message: err.Error(),
		}
	}
	return m.runScriptSource(cand, script.path, data)
}

func (m *Manager) runScriptSource(cand *vmRuntime, sourceName string, data []byte) *config.Diagnostic {
	fn, err := cand.L.Load(bytes.NewReader(data), sourceName)
	if err != nil {
		if diag, ok := syntaxErrorDiagnostic(sourceName, data, err); ok {
			return &diag
		}
		return &config.Diagnostic{
			File:    sourceName,
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaSyntax,
			Message: strings.TrimSpace(err.Error()),
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), m.loadTimeout)
	cand.L.SetContext(ctx)
	defer func() {
		cancel()
		cand.L.RemoveContext()
	}()

	top := cand.L.GetTop()
	defer cand.L.SetTop(top)

	cand.L.Push(fn)
	runErr := cand.L.PCall(0, 0, nil)
	if runErr == nil && ctx.Err() == nil {
		return nil
	}

	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(runErr, context.DeadlineExceeded) {
		file, line := extractRuntimeDiagnosticLocation(runErr, sourceName)
		return &config.Diagnostic{
			File:    file,
			Line:    line,
			Column:  1,
			Code:    DiagCodeLuaTimeout,
			Message: fmt.Sprintf("script execution timed out after %s", m.loadTimeout),
		}
	}

	if diag, ok := matchRequireSyntaxDiag(cand.requireSyntaxDiags, runErr); ok {
		return &diag
	}

	diag := runtimeErrorDiagnostic(sourceName, runErr)
	return &diag
}

func matchRequireSyntaxDiag(table map[string]config.Diagnostic, err error) (config.Diagnostic, bool) {
	if len(table) == 0 || err == nil {
		return config.Diagnostic{}, false
	}
	var apiErr *lua.ApiError
	text := err.Error()
	if errors.As(err, &apiErr) {
		text = apiErr.Object.String()
	}
	for token, diag := range table {
		if strings.HasPrefix(text, token+":") {
			return diag, true
		}
	}
	return config.Diagnostic{}, false
}

func (m *Manager) registerPluginActionLocked(
	reg *vim.ActionRegistry,
	vm *vmRuntime,
	id, desc string,
	fn *lua.LFunction,
	alreadyOwnedByPlugin bool,
) {
	if !alreadyOwnedByPlugin {
		if _, shadowed := m.shadowedActions[id]; !shadowed {
			if origSpec, exists := reg.Spec(id); exists {
				m.shadowedActions[id] = origSpec
			}
		}
	}
	reg.Register(id, desc, m.makeActionHandler(vm, fn))
}

func (m *Manager) releasePluginActionLocked(reg *vim.ActionRegistry, id string) {
	if origSpec, shadowed := m.shadowedActions[id]; shadowed {
		reg.Register(origSpec.ID, origSpec.Description, origSpec.Handler)
		delete(m.shadowedActions, id)
		return
	}
	reg.Unregister(id)
}

func (m *Manager) makeActionHandler(snap *vmRuntime, fn *lua.LFunction) vim.ActionFunc {
	return func(args map[string]string) error {
		m.vmMu.Lock()
		if m.closed || m.active != snap || snap.closed {
			m.vmMu.Unlock()
			return errors.New("plugin: lua action belongs to an inactive or closed VM")
		}
		snap.activeCalls++
		defer func() {
			snap.activeCalls--
			if snap.closed && snap.activeCalls == 0 {
				snap.L.Close()
			}
			m.vmMu.Unlock()
		}()

		argTbl := stringMapToTable(snap.L, args)
		return callLuaFunction(snap.L, fn, argTbl, m.callbackTimeout)
	}
}

func (m *Manager) makeHookListener(snap *vmRuntime) vim.HookCallback {
	return func(event vim.HookEvent, meta map[string]string) error {
		m.vmMu.Lock()
		if m.closed || m.active != snap || snap.closed {
			m.vmMu.Unlock()
			return nil
		}
		snap.activeCalls++
		defer func() {
			snap.activeCalls--
			if snap.closed && snap.activeCalls == 0 {
				snap.L.Close()
			}
			m.vmMu.Unlock()
		}()

		actualCtx := meta["context"]
		if actualCtx == "" {
			actualCtx = string(m.engine.Context())
		}
		actualMode := meta["mode"]
		if actualMode == "" {
			actualMode = string(m.engine.Mode())
		}
		actualHarness := meta["harness"]

		var matched []luaHookEntry
		for _, h := range snap.hooks {
			if h.event == event && h.filter.Matches(actualCtx, actualMode, actualHarness) {
				matched = append(matched, h)
			}
		}
		if len(matched) == 0 {
			return nil
		}

		for _, h := range matched {
			evTbl := snap.L.NewTable()
			for k, v := range meta {
				snap.L.SetField(evTbl, k, lua.LString(v))
			}
			snap.L.SetField(evTbl, "event", lua.LString(string(event)))
			snap.L.SetField(evTbl, "mode", lua.LString(actualMode))
			snap.L.SetField(evTbl, "context", lua.LString(actualCtx))
			snap.L.SetField(evTbl, "harness", lua.LString(actualHarness))

			if err := callLuaFunction(snap.L, h.fn, evTbl, m.callbackTimeout); err != nil {
				return err
			}
		}
		return nil
	}
}

func callLuaFunction(L *lua.LState, fn *lua.LFunction, arg lua.LValue, timeout time.Duration) error {
	prevCtx := L.Context()
	parentCtx := prevCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	L.SetContext(ctx)
	defer func() {
		cancel()
		if prevCtx != nil {
			L.SetContext(prevCtx)
		} else {
			L.RemoveContext()
		}
	}()

	top := L.GetTop()
	defer L.SetTop(top)

	err := L.CallByParam(lua.P{
		Fn:      fn,
		NRet:    2,
		Protect: true,
	}, arg)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%s: %w", DiagCodeLuaTimeout, context.DeadlineExceeded)
		}
		return err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", DiagCodeLuaTimeout, ctx.Err())
	}

	ret1 := L.Get(top + 1)
	ret2 := L.Get(top + 2)
	if ret1 == lua.LFalse {
		if ret2 != lua.LNil {
			return errors.New(ret2.String())
		}
		return errors.New("plugin: lua callback returned false")
	}
	return nil
}

func (m *Manager) emitDiagnostics(diags []config.Diagnostic) {
	if m.onDiagnostics == nil {
		return
	}
	if len(diags) == 0 {
		m.onDiagnostics(nil)
		return
	}
	copied := make([]config.Diagnostic, len(diags))
	copy(copied, diags)
	m.onDiagnostics(copied)
}

func syntaxErrorDiagnostic(fallbackFile string, src []byte, err error) (config.Diagnostic, bool) {
	var apiErr *lua.ApiError
	var pe *parse.Error
	if errors.As(err, &apiErr) && apiErr.Cause != nil {
		if errors.As(apiErr.Cause, &pe) {
			return parseErrorToDiagnostic(fallbackFile, src, pe), true
		}
	}
	if errors.As(err, &pe) {
		return parseErrorToDiagnostic(fallbackFile, src, pe), true
	}
	if apiErr != nil && apiErr.Type == lua.ApiErrorSyntax {
		return config.Diagnostic{
			File:    fallbackFile,
			Line:    1,
			Column:  1,
			Code:    DiagCodeLuaSyntax,
			Message: strings.TrimSpace(apiErr.Error()),
		}, true
	}
	return config.Diagnostic{}, false
}

func parseErrorToDiagnostic(fallbackFile string, src []byte, pe *parse.Error) config.Diagnostic {
	file := pe.Pos.Source
	if file == "" {
		file = fallbackFile
	}
	line := pe.Pos.Line
	if line <= 0 {
		line = max(1, bytes.Count(src, []byte("\n"))+1)
	}
	col := pe.Pos.Column
	if col <= 0 {
		col = 1
	}
	msg := strings.TrimSpace(pe.Message)
	if pe.Token != "" {
		msg = fmt.Sprintf("syntax error near %q: %s", pe.Token, msg)
	}
	if msg == "" {
		msg = strings.TrimSpace(pe.Error())
	}
	return config.Diagnostic{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    DiagCodeLuaSyntax,
		Message: msg,
	}
}

func runtimeErrorDiagnostic(fallbackFile string, err error) config.Diagnostic {
	file, line := extractRuntimeDiagnosticLocation(err, fallbackFile)
	msg := "lua runtime error"
	if err != nil {
		var apiErr *lua.ApiError
		if errors.As(err, &apiErr) {
			rawObj := strings.TrimSpace(apiErr.Object.String())
			if rawObj != "" {
				msg = stripFileLinePrefix(rawObj)
			}
		} else {
			msg = stripFileLinePrefix(strings.TrimSpace(err.Error()))
		}
	}
	if msg == "" {
		msg = "lua runtime error"
	}
	return config.Diagnostic{
		File:    file,
		Line:    line,
		Column:  1,
		Code:    DiagCodeLuaRuntime,
		Message: msg,
	}
}

func extractRuntimeDiagnosticLocation(err error, fallbackFile string) (string, int) {
	if err == nil {
		return fallbackFile, 1
	}
	var apiErr *lua.ApiError
	if errors.As(err, &apiErr) {
		if file, line, ok := parseFileLinePrefix(strings.TrimSpace(apiErr.Object.String())); ok {
			return file, line
		}
		for _, traceLine := range strings.Split(apiErr.StackTrace, "\n") {
			trimmed := strings.TrimSpace(traceLine)
			if trimmed == "" || strings.HasPrefix(trimmed, "stack traceback:") || strings.HasPrefix(trimmed, "[G]") {
				continue
			}
			if file, line, ok := parseFileLinePrefix(trimmed); ok {
				return file, line
			}
		}
	}
	if file, line, ok := parseFileLinePrefix(err.Error()); ok {
		return file, line
	}
	return fallbackFile, 1
}

func stripFileLinePrefix(msg string) string {
	firstLine := msg
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		firstLine = msg[:idx]
	}
	if _, _, ok := parseFileLinePrefix(firstLine); ok {
		for i := 0; i < len(firstLine); i++ {
			if firstLine[i] != ':' {
				continue
			}
			j := i + 1
			if j < len(firstLine) && firstLine[j] >= '0' && firstLine[j] <= '9' {
				for j < len(firstLine) && firstLine[j] >= '0' && firstLine[j] <= '9' {
					j++
				}
				if j < len(firstLine) && firstLine[j] == ':' {
					rest := strings.TrimSpace(firstLine[j+1:])
					if rest != "" {
						return rest
					}
				}
			}
		}
	}
	return strings.TrimSpace(firstLine)
}

type effectiveRuleNode struct {
	ruleIdx int
	rule    vim.BindingRule
	loc     ruleSourceLoc
	tokens  []string
	key     string
}

func detectLuaRemapCycles(rules []vim.BindingRule, locs []ruleSourceLoc, leader string) []config.Diagnostic {
	if len(rules) == 0 {
		return nil
	}

	var modes []vim.Mode
	seenModes := make(map[vim.Mode]bool)
	for _, r := range rules {
		if !seenModes[r.Mode] {
			seenModes[r.Mode] = true
			modes = append(modes, r.Mode)
		}
	}

	var diags []config.Diagnostic
	reportedCycles := make(map[string]bool)

	for _, mode := range modes {
		contexts := []vim.Context{vim.CtxGlobal}
		seenCtx := map[vim.Context]bool{vim.CtxGlobal: true}
		for _, r := range rules {
			if r.Mode == mode && r.Context != "" && !seenCtx[r.Context] {
				seenCtx[r.Context] = true
				contexts = append(contexts, r.Context)
			}
		}

		for _, ctx := range contexts {
			effective := make(map[string]effectiveRuleNode)
			applyCtx := func(targetCtx vim.Context) {
				for idx, r := range rules {
					ruleCtx := r.Context
					if ruleCtx == "" {
						ruleCtx = vim.CtxGlobal
					}
					if r.Mode != mode || ruleCtx != targetCtx {
						continue
					}
					toks := tokenizeKeySequence(r.Sequence, leader)
					if len(toks) == 0 {
						continue
					}
					key := strings.Join(toks, "\x00")
					var loc ruleSourceLoc
					if idx < len(locs) {
						loc = locs[idx]
					}
					if loc.file == "" {
						loc.file = "init.lua"
					}
					if loc.line <= 0 {
						loc.line = 1
					}
					effective[key] = effectiveRuleNode{
						ruleIdx: idx,
						rule:    r,
						loc:     loc,
						tokens:  toks,
						key:     key,
					}
				}
			}

			applyCtx(vim.CtxGlobal)
			if ctx != vim.CtxGlobal {
				applyCtx(ctx)
			}

			var active []effectiveRuleNode
			var remapNodes []effectiveRuleNode
			for _, node := range effective {
				if node.rule.Unbind {
					continue
				}
				active = append(active, node)
				if node.rule.Remap && node.rule.RHS != "" {
					remapNodes = append(remapNodes, node)
				}
			}
			if len(remapNodes) == 0 {
				continue
			}

			sort.Slice(active, func(i, j int) bool {
				if len(active[i].tokens) != len(active[j].tokens) {
					return len(active[i].tokens) > len(active[j].tokens)
				}
				return active[i].ruleIdx > active[j].ruleIdx
			})
			sort.Slice(remapNodes, func(i, j int) bool {
				return remapNodes[i].ruleIdx < remapNodes[j].ruleIdx
			})

			adj := make(map[string][]string, len(remapNodes))
			for _, u := range remapNodes {
				rhsToks := tokenizeKeySequence(u.rule.RHS, leader)
				var edges []string
				seenEdge := make(map[string]bool)
				for pos := 0; pos < len(rhsToks); {
					matched := false
					for _, cand := range active {
						if hasTokenPrefix(rhsToks[pos:], cand.tokens) {
							if cand.rule.Remap && cand.rule.RHS != "" && !seenEdge[cand.key] {
								seenEdge[cand.key] = true
								edges = append(edges, cand.key)
							}
							pos += len(cand.tokens)
							matched = true
							break
						}
					}
					if !matched {
						pos++
					}
				}
				adj[u.key] = edges
			}

			state := make(map[string]int, len(remapNodes))
			var stack []string

			var dfs func(uKey string)
			dfs = func(uKey string) {
				state[uKey] = 1
				stack = append(stack, uKey)
				for _, vKey := range adj[uKey] {
					switch state[vKey] {
					case 0:
						dfs(vKey)
					case 1:
						startIdx := -1
						for i := len(stack) - 1; i >= 0; i-- {
							if stack[i] == vKey {
								startIdx = i
								break
							}
						}
						if startIdx >= 0 {
							cycleKeys := stack[startIdx:]
							indices := make([]int, len(cycleKeys))
							culprit := effective[cycleKeys[0]]
							labels := make([]string, 0, len(cycleKeys)+1)
							for i, ck := range cycleKeys {
								node := effective[ck]
								indices[i] = node.ruleIdx
								labels = append(labels, node.rule.Sequence)
								if node.ruleIdx > culprit.ruleIdx {
									culprit = node
								}
							}
							labels = append(labels, effective[vKey].rule.Sequence)
							sort.Ints(indices)
							var sigBuilder strings.Builder
							sigBuilder.WriteString(string(mode))
							for _, ri := range indices {
								sigBuilder.WriteByte(':')
								sigBuilder.WriteString(strconv.Itoa(ri))
							}
							sig := sigBuilder.String()
							if !reportedCycles[sig] {
								reportedCycles[sig] = true
								diags = append(diags, config.Diagnostic{
									File:    culprit.loc.file,
									Line:    culprit.loc.line,
									Column:  1,
									Code:    DiagCodeLuaInvalidAPI,
									Message: fmt.Sprintf("keymap remap cycle detected in mode %s (%s): %s", mode, ctx, strings.Join(labels, " -> ")),
								})
							}
						}
					}
				}
				stack = stack[:len(stack)-1]
				state[uKey] = 2
			}

			for _, node := range remapNodes {
				if state[node.key] == 0 {
					dfs(node.key)
				}
			}
		}
	}

	return diags
}

func hasTokenPrefix(tokens, prefix []string) bool {
	if len(prefix) == 0 || len(tokens) < len(prefix) {
		return false
	}
	for i := range prefix {
		if tokens[i] != prefix[i] {
			return false
		}
	}
	return true
}

func tokenizeKeySequence(seq, leader string) []string {
	if strings.TrimSpace(leader) == "" {
		leader = "<Space>"
	}
	return tokenizeKeySequenceInner(seq, leader, true)
}

func tokenizeKeySequenceInner(seq, leader string, expandLeader bool) []string {
	var tokens []string
	for i := 0; i < len(seq); {
		if seq[i] == '<' {
			if endRel := strings.IndexByte(seq[i+1:], '>'); endRel > 0 {
				rawTok := seq[i : i+1+endRel+1]
				i += endRel + 2
				if expandLeader && strings.EqualFold(rawTok, "<Leader>") {
					tokens = append(tokens, tokenizeKeySequenceInner(leader, leader, false)...)
					continue
				}
				tokens = append(tokens, canonicalizeKeyToken(rawTok))
				continue
			}
		}
		r, w := utf8.DecodeRuneInString(seq[i:])
		if w <= 0 {
			break
		}
		i += w
		if r == ' ' {
			tokens = append(tokens, "<space>")
		} else {
			tokens = append(tokens, string(r))
		}
	}
	return tokens
}

func canonicalizeKeyToken(tok string) string {
	lower := strings.ToLower(strings.TrimSpace(tok))
	switch lower {
	case "<cr>", "<return>", "<enter>":
		return "<enter>"
	case "<esc>", "<escape>":
		return "<esc>"
	case "<bs>", "<backspace>":
		return "<bs>"
	default:
		return lower
	}
}
