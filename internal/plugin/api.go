package plugin

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/plugins/flash"
	whichkey "github.com/xinghe98/skein/plugins/which-key"
	lua "github.com/yuin/gopher-lua"
)

var kvDeleteSentinel = new(struct{})

type luaActionEntry struct {
	id          string
	description string
	fn          *lua.LFunction
}

type luaHookEntry struct {
	event  vim.HookEvent
	filter vim.HookFilter
	fn     *lua.LFunction
}

type ruleSourceLoc struct {
	file string
	line int
}

type vmRuntime struct {
	mgr         *Manager
	L           *lua.LState
	loading     bool
	closed      bool
	activeCalls int

	inBuiltinPlugin bool
	currentPluginID string

	nextKeymapSeq   int
	builtinRules    []vim.BindingRule
	builtinRuleLocs []ruleSourceLoc
	rules           []vim.BindingRule
	ruleLocs        []ruleSourceLoc
	actions         map[string]luaActionEntry
	actionOrder     []string
	actionOwners    map[string]string
	hooks           []luaHookEntry

	flashEnabled    bool
	whichKeyEnabled bool
	flashConfigs    []flash.Config
	whichKeyConfigs []whichkey.Config
	statuses        []PluginStatus

	diags              []config.Diagnostic
	requireSyntaxDiags map[string]config.Diagnostic
	executedFiles      map[string]bool
	kvStage            map[string]any
}

func newVMRuntime(mgr *Manager, L *lua.LState) *vmRuntime {
	return &vmRuntime{
		mgr:                mgr,
		L:                  L,
		loading:            true,
		actions:            make(map[string]luaActionEntry),
		actionOwners:       make(map[string]string),
		flashEnabled:       true,
		whichKeyEnabled:    true,
		requireSyntaxDiags: make(map[string]config.Diagnostic),
		executedFiles:      make(map[string]bool),
		kvStage:            make(map[string]any),
	}
}

func registerSkeinAPI(vm *vmRuntime) {
	L := vm.L
	skeinTbl := L.NewTable()

	keymapTbl := L.NewTable()
	L.SetField(keymapTbl, "set", L.NewFunction(vm.luaKeymapSet))
	L.SetField(keymapTbl, "del", L.NewFunction(vm.luaKeymapDel))
	L.SetField(skeinTbl, "keymap", keymapTbl)

	actionTbl := L.NewTable()
	L.SetField(actionTbl, "register", L.NewFunction(vm.luaActionRegister))
	L.SetField(actionTbl, "exec", L.NewFunction(vm.luaActionExec))
	L.SetField(skeinTbl, "action", actionTbl)

	onFn := L.NewFunction(vm.luaOn)
	L.SetField(skeinTbl, "on", onFn)
	L.SetField(skeinTbl, "autocmd", onFn)

	stateTbl := L.NewTable()
	L.SetField(stateTbl, "mode", L.NewFunction(vm.luaStateMode))
	L.SetField(stateTbl, "context", L.NewFunction(vm.luaStateContext))
	L.SetField(stateTbl, "preset", L.NewFunction(vm.luaStatePreset))
	L.SetField(stateTbl, "leader", L.NewFunction(vm.luaStateLeader))
	L.SetField(stateTbl, "config", L.NewFunction(vm.luaStateConfig))
	L.SetField(stateTbl, "workspace", L.NewFunction(vm.luaStateWorkspace))
	L.SetField(skeinTbl, "state", stateTbl)

	L.SetField(skeinTbl, "notify", L.NewFunction(vm.luaNotify))
	L.SetField(skeinTbl, "log", L.NewFunction(vm.luaLog))

	kvTbl := L.NewTable()
	L.SetField(kvTbl, "get", L.NewFunction(vm.luaKVGet))
	L.SetField(kvTbl, "set", L.NewFunction(vm.luaKVSet))
	L.SetField(skeinTbl, "kv", kvTbl)

	L.SetField(skeinTbl, "clock", L.NewFunction(vm.luaClock))

	flashTbl := L.NewTable()
	L.SetField(flashTbl, "configure", L.NewFunction(vm.luaFlashConfigure))
	L.SetField(skeinTbl, "flash", flashTbl)

	whichKeyTbl := L.NewTable()
	L.SetField(whichKeyTbl, "configure", L.NewFunction(vm.luaWhichKeyConfigure))
	L.SetField(skeinTbl, "whichkey", whichKeyTbl)

	L.SetGlobal("skein", skeinTbl)
}

func (vm *vmRuntime) recordInvalidAPI(L *lua.LState, msg string) int {
	file, line := currentLuaCallerLocation(L)
	if vm.loading {
		vm.diags = append(vm.diags, config.Diagnostic{
			File:    file,
			Line:    line,
			Column:  1,
			Code:    DiagCodeLuaInvalidAPI,
			Message: msg,
		})
	}
	L.Push(lua.LFalse)
	L.Push(lua.LString(msg))
	return 2
}

func (vm *vmRuntime) luaKeymapSet(L *lua.LState) int {
	modes, err := parseModeOrModes(L.Get(1))
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}

	keysLV := L.Get(2)
	keysStr, ok := keysLV.(lua.LString)
	if !ok || string(keysStr) == "" {
		return vm.recordInvalidAPI(L, "keymap.set keys must be a non-empty string")
	}
	keys := string(keysStr)

	opts, err := parseKeymapOpts(L.Get(4))
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}

	targetLV := L.Get(3)
	var actionID string
	var actionFn *lua.LFunction
	var rhs string
	var remap bool
	var pipeline []vim.ActionStep

	switch t := targetLV.(type) {
	case *lua.LFunction:
		vm.nextKeymapSeq++
		actionID = fmt.Sprintf("lua.keymap.%d", vm.nextKeymapSeq)
		actionFn = t
	case lua.LString:
		s := string(t)
		if s == "" {
			return vm.recordInvalidAPI(L, "keymap.set target string must not be empty")
		}
		if opts.isRHS {
			rhs = s
			remap = opts.remapVal
		} else {
			actionID = s
		}
	case *lua.LTable:
		steps, pErr := parsePipelineTable(t)
		if pErr != nil {
			return vm.recordInvalidAPI(L, pErr.Error())
		}
		pipeline = steps
	default:
		return vm.recordInvalidAPI(L, "keymap.set target must be a function, action/rhs string, or pipeline array")
	}

	if actionFn != nil {
		desc := opts.desc
		if desc == "" {
			desc = "Lua keymap: " + keys
		}
		vm.registerActionEntry(actionID, desc, actionFn)
	}

	file, line := currentLuaCallerLocation(L)
	newRules := make([]vim.BindingRule, 0, len(modes))
	newLocs := make([]ruleSourceLoc, 0, len(modes))
	for _, m := range modes {
		newRules = append(newRules, vim.BindingRule{
			Mode:        m,
			Context:     opts.ctx,
			Sequence:    keys,
			ActionID:    actionID,
			Args:        cloneStringMap(opts.args),
			Pipeline:    cloneActionSteps(pipeline),
			RHS:         rhs,
			Remap:       remap,
			Description: opts.desc,
		})
		newLocs = append(newLocs, ruleSourceLoc{file: file, line: line})
	}
	if errMsg := vm.appendBindings(newRules, newLocs); errMsg != "" {
		return vm.recordInvalidAPI(L, errMsg)
	}

	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) luaKeymapDel(L *lua.LState) int {
	modes, err := parseModeOrModes(L.Get(1))
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}
	keysStr, ok := L.Get(2).(lua.LString)
	if !ok || string(keysStr) == "" {
		return vm.recordInvalidAPI(L, "keymap.del keys must be a non-empty string")
	}
	opts, err := parseKeymapOpts(L.Get(3))
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}

	file, line := currentLuaCallerLocation(L)
	delRules := make([]vim.BindingRule, 0, len(modes))
	delLocs := make([]ruleSourceLoc, 0, len(modes))
	for _, m := range modes {
		delRules = append(delRules, vim.BindingRule{
			Mode:     m,
			Context:  opts.ctx,
			Sequence: string(keysStr),
			Unbind:   true,
		})
		delLocs = append(delLocs, ruleSourceLoc{file: file, line: line})
	}
	_ = vm.appendBindings(delRules, delLocs)

	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) registerActionEntry(id, desc string, fn *lua.LFunction) {
	_, alreadyInVM := vm.actions[id]
	if !alreadyInVM {
		vm.actionOrder = append(vm.actionOrder, id)
	}
	vm.actions[id] = luaActionEntry{
		id:          id,
		description: desc,
		fn:          fn,
	}
	if !vm.loading {
		vm.mgr.vmMu.Lock()
		defer vm.mgr.vmMu.Unlock()
		if vm.mgr.closed || vm.mgr.active != vm || vm.closed {
			return
		}
		vm.mgr.registerPluginActionLocked(vm.mgr.engine.Registry(), vm, id, desc, fn, alreadyInVM)
	}
}

func (vm *vmRuntime) appendBindings(rules []vim.BindingRule, locs []ruleSourceLoc) string {
	if vm.loading && vm.inBuiltinPlugin {
		vm.builtinRules = append(vm.builtinRules, rules...)
		vm.builtinRuleLocs = append(vm.builtinRuleLocs, locs...)
		return ""
	}
	if !vm.loading {
		candRules := make([]vim.BindingRule, 0, len(vm.builtinRules)+len(vm.rules)+len(rules))
		candRules = append(candRules, vm.builtinRules...)
		candRules = append(candRules, vm.rules...)
		candRules = append(candRules, rules...)
		candLocs := make([]ruleSourceLoc, 0, len(vm.builtinRuleLocs)+len(vm.ruleLocs)+len(locs))
		candLocs = append(candLocs, vm.builtinRuleLocs...)
		candLocs = append(candLocs, vm.ruleLocs...)
		candLocs = append(candLocs, locs...)
		if diags := detectLuaRemapCycles(candRules, candLocs, vm.mgr.engine.Leader()); len(diags) > 0 {
			return diags[0].Message
		}
	}
	vm.rules = append(vm.rules, rules...)
	vm.ruleLocs = append(vm.ruleLocs, locs...)
	if !vm.loading {
		vm.mgr.engine.SetPluginBindings(vm.rules)
	}
	return ""
}

func (vm *vmRuntime) luaActionRegister(L *lua.LState) int {
	idStr, ok := L.Get(1).(lua.LString)
	id := strings.TrimSpace(string(idStr))
	if !ok || id == "" {
		return vm.recordInvalidAPI(L, "action.register id must be a non-empty string")
	}

	var desc string
	descLV := L.Get(2)
	switch d := descLV.(type) {
	case lua.LString:
		desc = string(d)
	case *lua.LNilType:
		desc = ""
	default:
		return vm.recordInvalidAPI(L, "action.register description must be a string")
	}

	fn, ok := L.Get(3).(*lua.LFunction)
	if !ok || fn == nil {
		return vm.recordInvalidAPI(L, "action.register handler must be a function")
	}

	vm.registerActionEntry(id, desc, fn)
	if vm.currentPluginID != "" {
		vm.actionOwners[id] = vm.currentPluginID
	}
	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) luaActionExec(L *lua.LState) int {
	idStr, ok := L.Get(1).(lua.LString)
	id := strings.TrimSpace(string(idStr))
	if !ok || id == "" {
		L.Push(lua.LFalse)
		L.Push(lua.LString("action.exec id must be a non-empty string"))
		return 2
	}

	var args map[string]string
	argsLV := L.Get(2)
	if argsLV != lua.LNil {
		tbl, isTbl := argsLV.(*lua.LTable)
		if !isTbl {
			L.Push(lua.LFalse)
			L.Push(lua.LString("action.exec args must be a table"))
			return 2
		}
		var err error
		args, err = tableToStringMap(tbl)
		if err != nil {
			L.Push(lua.LFalse)
			L.Push(lua.LString(err.Error()))
			return 2
		}
	}

	var execErr error
	if vm.loading {
		if entry, exists := vm.actions[id]; exists {
			execErr = callLuaFunction(vm.L, entry.fn, stringMapToTable(vm.L, args), vm.mgr.callbackTimeout)
		} else if !vm.mgr.engine.Registry().Has(id) {
			execErr = fmt.Errorf("vim: unknown action %q", id)
		} else {
			execErr = vm.mgr.engine.Registry().Execute(id, args)
		}
	} else {
		if !vm.mgr.engine.Registry().Has(id) {
			execErr = fmt.Errorf("vim: unknown action %q", id)
		} else {
			execErr = vm.mgr.engine.Registry().Execute(id, args)
		}
	}

	if execErr != nil {
		L.Push(lua.LFalse)
		L.Push(lua.LString(execErr.Error()))
		return 2
	}
	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) luaOn(L *lua.LState) int {
	evStr, ok := L.Get(1).(lua.LString)
	ev := vim.HookEvent(string(evStr))
	if !ok || !vim.IsValidHookEvent(ev) {
		return vm.recordInvalidAPI(L, fmt.Sprintf("unknown hook event %q", L.Get(1).String()))
	}

	var filter vim.HookFilter
	var fn *lua.LFunction

	arg2 := L.Get(2)
	arg3 := L.Get(3)
	if f, isFn := arg2.(*lua.LFunction); isFn && arg3 == lua.LNil {
		fn = f
	} else {
		if arg2 != lua.LNil {
			tbl, isTbl := arg2.(*lua.LTable)
			if !isTbl {
				return vm.recordInvalidAPI(L, "skein.on second argument must be a filter table or callback function")
			}
			var err error
			filter, err = parseHookFilter(tbl)
			if err != nil {
				return vm.recordInvalidAPI(L, err.Error())
			}
		}
		f, isFn := arg3.(*lua.LFunction)
		if !isFn || f == nil {
			return vm.recordInvalidAPI(L, "skein.on callback must be a function")
		}
		fn = f
	}

	vm.hooks = append(vm.hooks, luaHookEntry{
		event:  ev,
		filter: filter,
		fn:     fn,
	})
	if !vm.loading {
		vm.mgr.engine.AddHookListener(luaHookListenerID, vm.mgr.makeHookListener(vm))
	}

	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) luaStateMode(L *lua.LState) int {
	L.Push(lua.LString(vm.mgr.engine.Mode()))
	return 1
}

func (vm *vmRuntime) luaStateContext(L *lua.LState) int {
	L.Push(lua.LString(vm.mgr.engine.Context()))
	return 1
}

func (vm *vmRuntime) luaStatePreset(L *lua.LState) int {
	L.Push(lua.LString(vm.mgr.engine.Preset()))
	return 1
}

func (vm *vmRuntime) luaStateLeader(L *lua.LState) int {
	L.Push(lua.LString(vm.mgr.engine.Leader()))
	return 1
}

func (vm *vmRuntime) luaStateConfig(L *lua.LState) int {
	cfg := config.DefaultConfig()
	if vm.mgr.configProvider != nil {
		if snap := vm.mgr.configProvider.Current(); snap != nil {
			cfg = snap.Config
		}
	}
	tbl := L.NewTable()
	L.SetField(tbl, "language", lua.LString(cfg.Language))
	L.SetField(tbl, "theme", lua.LString(cfg.Theme))
	L.SetField(tbl, "preset", lua.LString(cfg.Preset))
	L.SetField(tbl, "match_mode", lua.LString(cfg.MatchMode))
	L.SetField(tbl, "submit_focus", lua.LString(cfg.SubmitFocus))
	L.SetField(tbl, "ime_mode", lua.LString(cfg.IMEMode))
	L.SetField(tbl, "editor", lua.LString(cfg.Editor))

	sealReadOnlyTable(L, tbl, "skein.state.config() snapshot is read-only")

	L.Push(tbl)
	return 1
}

func (vm *vmRuntime) luaStateWorkspace(L *lua.LState) int {
	var snap map[string]any
	if vm.mgr.workspaceSnapshot != nil {
		snap = vm.mgr.workspaceSnapshot()
	}
	tbl := L.NewTable()
	for k, v := range snap {
		L.SetField(tbl, k, goToReadOnlyLuaValue(L, v, "skein.state.workspace() snapshot is read-only"))
	}
	sealReadOnlyTable(L, tbl, "skein.state.workspace() snapshot is read-only")
	L.Push(tbl)
	return 1
}

func sealReadOnlyTable(L *lua.LState, tbl *lua.LTable, errMsg string) {
	mt := L.NewTable()
	L.SetField(mt, "__newindex", L.NewFunction(func(L *lua.LState) int {
		L.RaiseError("%s", errMsg)
		return 0
	}))
	L.SetField(mt, "__metatable", lua.LFalse)
	L.SetMetatable(tbl, mt)
}

func goToReadOnlyLuaValue(L *lua.LState, val any, errMsg string) lua.LValue {
	switch v := val.(type) {
	case nil:
		return lua.LNil
	case bool:
		return lua.LBool(v)
	case int:
		return lua.LNumber(v)
	case int8:
		return lua.LNumber(v)
	case int16:
		return lua.LNumber(v)
	case int32:
		return lua.LNumber(v)
	case int64:
		return lua.LNumber(v)
	case uint:
		return lua.LNumber(v)
	case uint8:
		return lua.LNumber(v)
	case uint16:
		return lua.LNumber(v)
	case uint32:
		return lua.LNumber(v)
	case uint64:
		return lua.LNumber(v)
	case float32:
		return lua.LNumber(v)
	case float64:
		return lua.LNumber(v)
	case string:
		return lua.LString(v)
	case []string:
		tbl := L.NewTable()
		for i, elem := range v {
			tbl.RawSetInt(i+1, lua.LString(elem))
		}
		sealReadOnlyTable(L, tbl, errMsg)
		return tbl
	case []int:
		tbl := L.NewTable()
		for i, elem := range v {
			tbl.RawSetInt(i+1, lua.LNumber(elem))
		}
		sealReadOnlyTable(L, tbl, errMsg)
		return tbl
	case []any:
		tbl := L.NewTable()
		for i, elem := range v {
			tbl.RawSetInt(i+1, goToReadOnlyLuaValue(L, elem, errMsg))
		}
		sealReadOnlyTable(L, tbl, errMsg)
		return tbl
	case map[string]string:
		tbl := L.NewTable()
		for k, elem := range v {
			L.SetField(tbl, k, lua.LString(elem))
		}
		sealReadOnlyTable(L, tbl, errMsg)
		return tbl
	case map[string]any:
		tbl := L.NewTable()
		for k, elem := range v {
			L.SetField(tbl, k, goToReadOnlyLuaValue(L, elem, errMsg))
		}
		sealReadOnlyTable(L, tbl, errMsg)
		return tbl
	default:
		return lua.LNil
	}
}

func (vm *vmRuntime) luaNotify(L *lua.LState) int {
	level := "info"
	var msg string
	if L.GetTop() <= 1 {
		msg = L.CheckString(1)
	} else {
		if lvl := strings.TrimSpace(L.CheckString(1)); lvl != "" {
			level = lvl
		}
		msg = L.CheckString(2)
	}
	if vm.mgr.onNotify != nil {
		vm.mgr.onNotify(level, msg)
	}
	return 0
}

func (vm *vmRuntime) luaLog(L *lua.LState) int {
	v := L.CheckAny(1)
	msg := L.ToStringMeta(v).String()
	if vm.mgr.onNotify != nil {
		vm.mgr.onNotify("info", msg)
	}
	return 0
}

func (vm *vmRuntime) luaKVGet(L *lua.LState) int {
	key := L.CheckString(1)
	if key == "" {
		L.ArgError(1, "kv key must not be empty")
		return 0
	}

	if vm.loading {
		if staged, ok := vm.kvStage[key]; ok {
			if staged == kvDeleteSentinel {
				L.Push(lua.LNil)
				return 1
			}
			L.Push(goToLuaValue(L, staged))
			return 1
		}
	}

	vm.mgr.kvMu.RLock()
	val, ok := vm.mgr.kv[key]
	vm.mgr.kvMu.RUnlock()
	if !ok {
		L.Push(lua.LNil)
		return 1
	}
	L.Push(goToLuaValue(L, val))
	return 1
}

func (vm *vmRuntime) luaKVSet(L *lua.LState) int {
	key := L.CheckString(1)
	if key == "" {
		L.ArgError(1, "kv key must not be empty")
		return 0
	}
	valLV := L.Get(2)
	if valLV == lua.LNil {
		if vm.loading {
			vm.kvStage[key] = kvDeleteSentinel
		} else {
			vm.mgr.kvMu.Lock()
			delete(vm.mgr.kv, key)
			vm.mgr.kvMu.Unlock()
		}
		return 0
	}

	goVal, err := luaToGoValue(valLV, make(map[*lua.LTable]bool))
	if err != nil {
		L.ArgError(2, err.Error())
		return 0
	}
	if vm.loading {
		vm.kvStage[key] = goVal
	} else {
		vm.mgr.kvMu.Lock()
		vm.mgr.kv[key] = goVal
		vm.mgr.kvMu.Unlock()
	}
	return 0
}

func (vm *vmRuntime) luaClock(L *lua.LState) int {
	elapsed := time.Since(vm.mgr.startTime)
	wallMono := float64(vm.mgr.startWallNano+elapsed.Nanoseconds()) / 1e9
	L.Push(lua.LNumber(wallMono))
	L.Push(lua.LNumber(elapsed.Seconds()))
	return 2
}

func (vm *vmRuntime) luaFlashConfigure(L *lua.LState) int {
	tbl, ok := L.Get(1).(*lua.LTable)
	if !ok {
		return vm.recordInvalidAPI(L, "flash.configure expects a table")
	}

	keys, err := sortedStringTableKeys(tbl, "flash.configure")
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}

	var patch flash.Config
	for _, k := range keys {
		v := tbl.RawGetString(k)
		switch k {
		case "labels_qwerty":
			s, ok := v.(lua.LString)
			if !ok {
				return vm.recordInvalidAPI(L, "flash.configure labels_qwerty must be a string")
			}
			patch.LabelsQwerty = string(s)
		case "labels_colemak":
			s, ok := v.(lua.LString)
			if !ok {
				return vm.recordInvalidAPI(L, "flash.configure labels_colemak must be a string")
			}
			patch.LabelsColemak = string(s)
		case "smartcase":
			b, ok := v.(lua.LBool)
			if !ok {
				return vm.recordInvalidAPI(L, "flash.configure smartcase must be a boolean")
			}
			val := bool(b)
			patch.SmartCase = &val
		default:
			return vm.recordInvalidAPI(L, fmt.Sprintf("flash.configure unknown key %q", k))
		}
	}

	vm.flashConfigs = append(vm.flashConfigs, patch)
	if !vm.loading && vm.mgr.flashRuntime != nil {
		vm.mgr.vmMu.Lock()
		active := !vm.mgr.closed && vm.mgr.active == vm && !vm.closed
		vm.mgr.vmMu.Unlock()
		if active {
			vm.mgr.flashRuntime.Configure(patch)
		}
	}

	L.Push(lua.LTrue)
	return 1
}

func (vm *vmRuntime) luaWhichKeyConfigure(L *lua.LState) int {
	tbl, ok := L.Get(1).(*lua.LTable)
	if !ok {
		return vm.recordInvalidAPI(L, "whichkey.configure expects a table")
	}

	keys, err := sortedStringTableKeys(tbl, "whichkey.configure")
	if err != nil {
		return vm.recordInvalidAPI(L, err.Error())
	}

	var patch whichkey.Config
	for _, k := range keys {
		v := tbl.RawGetString(k)
		switch k {
		case "delay_ms":
			num, ok := v.(lua.LNumber)
			if !ok {
				return vm.recordInvalidAPI(L, "whichkey.configure delay_ms must be a non-negative integer")
			}
			f := float64(num)
			if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f || f > float64(math.MaxInt32) {
				return vm.recordInvalidAPI(L, "whichkey.configure delay_ms must be a non-negative integer")
			}
			d := int(f)
			patch.DelayMS = &d
		case "groups":
			groupsTbl, ok := v.(*lua.LTable)
			if !ok {
				return vm.recordInvalidAPI(L, "whichkey.configure groups must be a table")
			}
			groups, gErr := parseWhichKeyGroups(groupsTbl)
			if gErr != nil {
				return vm.recordInvalidAPI(L, gErr.Error())
			}
			patch.Groups = groups
		default:
			return vm.recordInvalidAPI(L, fmt.Sprintf("whichkey.configure unknown key %q", k))
		}
	}

	vm.whichKeyConfigs = append(vm.whichKeyConfigs, patch)
	if !vm.loading && vm.mgr.whichKeyRuntime != nil {
		vm.mgr.vmMu.Lock()
		active := !vm.mgr.closed && vm.mgr.active == vm && !vm.closed
		vm.mgr.vmMu.Unlock()
		if active {
			vm.mgr.whichKeyRuntime.Configure(patch)
		}
	}

	L.Push(lua.LTrue)
	return 1
}

func sortedStringTableKeys(tbl *lua.LTable, apiName string) ([]string, error) {
	var keys []string
	var keyErr error
	tbl.ForEach(func(k, _ lua.LValue) {
		if keyErr != nil {
			return
		}
		ks, ok := k.(lua.LString)
		if !ok {
			keyErr = fmt.Errorf("%s keys must be strings", apiName)
			return
		}
		keys = append(keys, string(ks))
	})
	if keyErr != nil {
		return nil, keyErr
	}
	sort.Strings(keys)
	return keys, nil
}

func parseWhichKeyGroups(tbl *lua.LTable) (map[string]whichkey.GroupSpec, error) {
	keys, err := sortedStringTableKeys(tbl, "whichkey.configure groups")
	if err != nil {
		return nil, err
	}
	out := make(map[string]whichkey.GroupSpec, len(keys))
	for _, seq := range keys {
		if strings.TrimSpace(seq) == "" {
			return nil, errors.New("whichkey.configure groups keys must be non-empty strings")
		}
		val := tbl.RawGetString(seq)
		switch gv := val.(type) {
		case lua.LString:
			label := string(gv)
			if strings.TrimSpace(label) == "" {
				return nil, fmt.Errorf("whichkey.configure group %q label must be a non-empty string", seq)
			}
			out[seq] = whichkey.GroupSpec{Label: label}
		case *lua.LTable:
			fieldKeys, fErr := sortedStringTableKeys(gv, fmt.Sprintf("whichkey.configure group %q", seq))
			if fErr != nil {
				return nil, fErr
			}
			var spec whichkey.GroupSpec
			for _, fk := range fieldKeys {
				fv := gv.RawGetString(fk)
				switch fk {
				case "id":
					s, ok := fv.(lua.LString)
					if !ok {
						return nil, fmt.Errorf("whichkey.configure group %q id must be a string", seq)
					}
					spec.ID = string(s)
				case "label":
					s, ok := fv.(lua.LString)
					if !ok {
						return nil, fmt.Errorf("whichkey.configure group %q label must be a string", seq)
					}
					spec.Label = string(s)
				default:
					return nil, fmt.Errorf("whichkey.configure group %q has unknown key %q", seq, fk)
				}
			}
			if strings.TrimSpace(spec.ID) == "" && strings.TrimSpace(spec.Label) == "" {
				return nil, fmt.Errorf("whichkey.configure group %q must specify id or label", seq)
			}
			out[seq] = spec
		default:
			return nil, fmt.Errorf("whichkey.configure group %q must be a string label or {id, label} table", seq)
		}
	}
	return out, nil
}

type parsedKeymapOpts struct {
	ctx      vim.Context
	desc     string
	args     map[string]string
	isRHS    bool
	remapVal bool
}

func parseKeymapOpts(lv lua.LValue) (parsedKeymapOpts, error) {
	opts := parsedKeymapOpts{
		ctx: vim.CtxGlobal,
	}
	if lv == lua.LNil {
		return opts, nil
	}
	tbl, ok := lv.(*lua.LTable)
	if !ok {
		return opts, errors.New("keymap options must be a table")
	}

	if ctxLV := tbl.RawGetString("context"); ctxLV != lua.LNil {
		ctxStr, ok := ctxLV.(lua.LString)
		if !ok {
			return opts, errors.New("keymap opts.context must be a string")
		}
		if ctxStr != "" {
			ctx := vim.Context(string(ctxStr))
			if !vim.IsValidContext(ctx) {
				return opts, fmt.Errorf("unknown context %q", string(ctxStr))
			}
			opts.ctx = ctx
		}
	}

	if descLV := tbl.RawGetString("desc"); descLV != lua.LNil {
		descStr, ok := descLV.(lua.LString)
		if !ok {
			return opts, errors.New("keymap opts.desc must be a string")
		}
		opts.desc = string(descStr)
	}

	if argsLV := tbl.RawGetString("args"); argsLV != lua.LNil {
		argsTbl, ok := argsLV.(*lua.LTable)
		if !ok {
			return opts, errors.New("keymap opts.args must be a table")
		}
		m, err := tableToStringMap(argsTbl)
		if err != nil {
			return opts, err
		}
		opts.args = m
	}

	if rhsLV := tbl.RawGetString("rhs"); rhsLV != lua.LNil {
		rhsBool, ok := rhsLV.(lua.LBool)
		if !ok {
			return opts, errors.New("keymap opts.rhs must be a boolean")
		}
		if bool(rhsBool) {
			opts.isRHS = true
		}
	}

	if remapLV := tbl.RawGetString("remap"); remapLV != lua.LNil {
		remapBool, ok := remapLV.(lua.LBool)
		if !ok {
			return opts, errors.New("keymap opts.remap must be a boolean")
		}
		opts.isRHS = true
		opts.remapVal = bool(remapBool)
	}

	return opts, nil
}

func parseModeOrModes(lv lua.LValue) ([]vim.Mode, error) {
	switch v := lv.(type) {
	case lua.LString:
		m, ok := parseModeName(string(v))
		if !ok {
			return nil, fmt.Errorf("unknown mode %q", string(v))
		}
		return []vim.Mode{m}, nil
	case *lua.LTable:
		n := v.Len()
		if n == 0 {
			return nil, errors.New("mode list must not be empty")
		}
		var badKey bool
		v.ForEach(func(k, _ lua.LValue) {
			num, ok := k.(lua.LNumber)
			idx := int(num)
			if !ok || lua.LNumber(idx) != num || idx < 1 || idx > n {
				badKey = true
			}
		})
		if badKey {
			return nil, errors.New("mode list must be a 1-based array of mode strings")
		}
		modes := make([]vim.Mode, 0, n)
		seen := make(map[vim.Mode]bool, n)
		for i := 1; i <= n; i++ {
			elem, ok := v.RawGetInt(i).(lua.LString)
			if !ok {
				return nil, fmt.Errorf("mode list entry %d must be a string", i)
			}
			m, valid := parseModeName(string(elem))
			if !valid {
				return nil, fmt.Errorf("unknown mode %q in mode list", string(elem))
			}
			if !seen[m] {
				seen[m] = true
				modes = append(modes, m)
			}
		}
		return modes, nil
	default:
		return nil, errors.New("mode must be a mode string or array of mode strings")
	}
}

func parseModeName(s string) (vim.Mode, bool) {
	switch s {
	case "n":
		return vim.ModeNormal, true
	case "i":
		return vim.ModeInsert, true
	case "v":
		return vim.ModeVisual, true
	case "t":
		return vim.ModeTerminal, true
	case "c":
		return vim.ModeCommand, true
	case "o":
		return vim.ModeOpPending, true
	}
	m := vim.Mode(s)
	if vim.IsValidMode(m) {
		return m, true
	}
	return "", false
}

func parsePipelineTable(tbl *lua.LTable) ([]vim.ActionStep, error) {
	n := tbl.Len()
	if n == 0 {
		return nil, errors.New("keymap pipeline array must not be empty")
	}
	var badKey bool
	tbl.ForEach(func(k, _ lua.LValue) {
		num, ok := k.(lua.LNumber)
		idx := int(num)
		if !ok || lua.LNumber(idx) != num || idx < 1 || idx > n {
			badKey = true
		}
	})
	if badKey {
		return nil, errors.New("keymap pipeline must be a 1-based array of {action=..., args=...} steps")
	}

	steps := make([]vim.ActionStep, 0, n)
	for i := 1; i <= n; i++ {
		stepTbl, ok := tbl.RawGetInt(i).(*lua.LTable)
		if !ok {
			return nil, fmt.Errorf("pipeline step %d must be a table", i)
		}
		actStr, ok := stepTbl.RawGetString("action").(lua.LString)
		act := strings.TrimSpace(string(actStr))
		if !ok || act == "" {
			return nil, fmt.Errorf("pipeline step %d must have a non-empty action string", i)
		}
		var stepArgs map[string]string
		if argsLV := stepTbl.RawGetString("args"); argsLV != lua.LNil {
			argsTbl, ok := argsLV.(*lua.LTable)
			if !ok {
				return nil, fmt.Errorf("pipeline step %d args must be a table", i)
			}
			var err error
			stepArgs, err = tableToStringMap(argsTbl)
			if err != nil {
				return nil, fmt.Errorf("pipeline step %d args: %w", i, err)
			}
		}
		steps = append(steps, vim.ActionStep{
			Action: act,
			Args:   stepArgs,
		})
	}
	return steps, nil
}

func parseHookFilter(tbl *lua.LTable) (vim.HookFilter, error) {
	var f vim.HookFilter

	if ctxLV := tbl.RawGetString("context"); ctxLV != lua.LNil {
		ctxStr, ok := ctxLV.(lua.LString)
		if !ok {
			return f, errors.New("hook filter.context must be a string")
		}
		s := string(ctxStr)
		if s != "" && s != "*" && !vim.IsValidContext(vim.Context(s)) {
			return f, fmt.Errorf("unknown hook filter.context %q", s)
		}
		f.Context = s
	}

	if modeLV := tbl.RawGetString("mode"); modeLV != lua.LNil {
		modeStr, ok := modeLV.(lua.LString)
		if !ok {
			return f, errors.New("hook filter.mode must be a string")
		}
		s := string(modeStr)
		if s != "" && s != "*" {
			m, valid := parseModeName(s)
			if !valid {
				return f, fmt.Errorf("unknown hook filter.mode %q", s)
			}
			s = string(m)
		}
		f.Mode = s
	}

	if harnessLV := tbl.RawGetString("harness"); harnessLV != lua.LNil {
		hStr, ok := harnessLV.(lua.LString)
		if !ok {
			return f, errors.New("hook filter.harness must be a string")
		}
		f.Harness = string(hStr)
	}

	return f, nil
}

func tableToStringMap(tbl *lua.LTable) (map[string]string, error) {
	if tbl == nil {
		return nil, nil
	}
	out := make(map[string]string)
	var convErr error
	tbl.ForEach(func(k, v lua.LValue) {
		if convErr != nil {
			return
		}
		keyStr, ok := k.(lua.LString)
		if !ok {
			convErr = errors.New("table keys must be strings")
			return
		}
		switch val := v.(type) {
		case lua.LString:
			out[string(keyStr)] = string(val)
		case lua.LNumber:
			out[string(keyStr)] = val.String()
		case lua.LBool:
			out[string(keyStr)] = val.String()
		default:
			convErr = fmt.Errorf("value for key %q must be string, number, or boolean", string(keyStr))
		}
	})
	if convErr != nil {
		return nil, convErr
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func stringMapToTable(L *lua.LState, m map[string]string) *lua.LTable {
	tbl := L.NewTable()
	for k, v := range m {
		L.SetField(tbl, k, lua.LString(v))
	}
	return tbl
}

func luaToGoValue(lv lua.LValue, seen map[*lua.LTable]bool) (any, error) {
	switch v := lv.(type) {
	case *lua.LNilType:
		return nil, nil
	case lua.LBool:
		return bool(v), nil
	case lua.LNumber:
		return float64(v), nil
	case lua.LString:
		return string(v), nil
	case *lua.LTable:
		if seen[v] {
			return nil, errors.New("cyclic table cannot be stored in skein.kv")
		}
		seen[v] = true
		defer delete(seen, v)

		arrLen := v.Len()
		isArray := arrLen > 0
		var count int
		var err error
		v.ForEach(func(k, _ lua.LValue) {
			count++
			if !isArray {
				return
			}
			num, ok := k.(lua.LNumber)
			idx := int(num)
			if !ok || lua.LNumber(idx) != num || idx < 1 || idx > arrLen {
				isArray = false
			}
		})
		if isArray && count == arrLen {
			arr := make([]any, arrLen)
			for i := 1; i <= arrLen; i++ {
				elem, elemErr := luaToGoValue(v.RawGetInt(i), seen)
				if elemErr != nil {
					return nil, elemErr
				}
				arr[i-1] = elem
			}
			return arr, nil
		}

		obj := make(map[string]any, count)
		v.ForEach(func(k, val lua.LValue) {
			if err != nil {
				return
			}
			var key string
			switch ks := k.(type) {
			case lua.LString:
				key = string(ks)
			case lua.LNumber:
				key = ks.String()
			default:
				err = errors.New("table keys in skein.kv must be string or number")
				return
			}
			elem, elemErr := luaToGoValue(val, seen)
			if elemErr != nil {
				err = elemErr
				return
			}
			obj[key] = elem
		})
		if err != nil {
			return nil, err
		}
		return obj, nil
	default:
		return nil, fmt.Errorf("unsupported skein.kv value type %s", lv.Type().String())
	}
}

func goToLuaValue(L *lua.LState, val any) lua.LValue {
	switch v := val.(type) {
	case nil:
		return lua.LNil
	case bool:
		return lua.LBool(v)
	case float64:
		return lua.LNumber(v)
	case string:
		return lua.LString(v)
	case []any:
		tbl := L.NewTable()
		for i, elem := range v {
			tbl.RawSetInt(i+1, goToLuaValue(L, elem))
		}
		return tbl
	case map[string]any:
		tbl := L.NewTable()
		for k, elem := range v {
			L.SetField(tbl, k, goToLuaValue(L, elem))
		}
		return tbl
	default:
		return lua.LNil
	}
}

func currentLuaCallerLocation(L *lua.LState) (string, int) {
	for lvl := 1; lvl <= 4; lvl++ {
		where := strings.TrimSpace(L.Where(lvl))
		if where == "" || strings.HasPrefix(where, "[G]") {
			continue
		}
		if file, line, ok := parseFileLinePrefix(where); ok {
			return file, line
		}
	}
	return "init.lua", 1
}

// parseFileLinePrefix extracts `<file>:<line>:` safely on both Windows (`C:\...`)
// and POSIX paths by requiring `:<digits>:` (ignoring drive letters like `C:\`).
func parseFileLinePrefix(text string) (string, int, bool) {
	for i := 0; i < len(text); i++ {
		if text[i] != ':' {
			continue
		}
		j := i + 1
		if j >= len(text) || text[j] < '0' || text[j] > '9' {
			continue
		}
		for j < len(text) && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j < len(text) && text[j] == ':' && i > 0 {
			line, err := strconv.Atoi(text[i+1 : j])
			if err == nil && line > 0 {
				file := strings.TrimSpace(text[:i])
				if file != "" && file != "[G]" {
					return file, line, true
				}
			}
		}
	}
	return "", 0, false
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneActionSteps(src []vim.ActionStep) []vim.ActionStep {
	if len(src) == 0 {
		return nil
	}
	out := make([]vim.ActionStep, len(src))
	for i, s := range src {
		out[i] = vim.ActionStep{
			Action: s.Action,
			Args:   cloneStringMap(s.Args),
		}
	}
	return out
}
