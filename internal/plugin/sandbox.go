package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xinghe98/skein/internal/config"
	lua "github.com/yuin/gopher-lua"
)

const (
	luaCallStackSize = 120
	luaRegistrySize  = 4096
)

// newSandboxedState constructs a pure-Go gopher-lua VM opening only base, table,
// string, and math while stripping unsafe code-loading/module globals.
func newSandboxedState() *lua.LState {
	L := lua.NewState(lua.Options{
		SkipOpenLibs:  true,
		CallStackSize: luaCallStackSize,
		RegistrySize:  luaRegistrySize,
	})

	for _, lib := range []struct {
		name string
		fn   lua.LGFunction
	}{
		{lua.BaseLibName, lua.OpenBase},
		{lua.TabLibName, lua.OpenTable},
		{lua.StringLibName, lua.OpenString},
		{lua.MathLibName, lua.OpenMath},
	} {
		L.Push(L.NewFunction(lib.fn))
		L.Push(lua.LString(lib.name))
		L.Call(1, 0)
	}

	for _, unsafeGlobal := range []string{
		"dofile",
		"loadfile",
		"load",
		"loadstring",
		"module",
		"require",
	} {
		L.SetGlobal(unsafeGlobal, lua.LNil)
	}

	return L
}

type jailedRequireLoader struct {
	pluginsDir  string
	cache       map[string]lua.LValue
	loading     map[string]bool
	onExecuted  func(realPath string)
	onSyntaxErr func(diag config.Diagnostic) string
}

func installJailedRequire(
	L *lua.LState,
	pluginsDir string,
	onExecuted func(realPath string),
	onSyntaxErr func(diag config.Diagnostic) string,
) {
	cleanDir := strings.TrimSpace(pluginsDir)
	if cleanDir != "" {
		cleanDir = filepath.Clean(cleanDir)
	}
	loader := &jailedRequireLoader{
		pluginsDir:  cleanDir,
		cache:       make(map[string]lua.LValue),
		loading:     make(map[string]bool),
		onExecuted:  onExecuted,
		onSyntaxErr: onSyntaxErr,
	}
	L.SetGlobal("require", L.NewFunction(loader.luaRequire))
}

func (j *jailedRequireLoader) luaRequire(L *lua.LState) int {
	mod := L.CheckString(1)
	normKey, targetPath, realPath, err := resolvePluginModule(j.pluginsDir, mod)
	if err != nil {
		L.RaiseError("%s", err.Error())
		return 0
	}

	if cached, ok := j.cache[normKey]; ok {
		L.Push(cached)
		return 1
	}
	if j.loading[normKey] {
		L.RaiseError("loop or previous error loading module %q", mod)
		return 0
	}

	data, err := os.ReadFile(realPath)
	if err != nil {
		L.RaiseError("cannot read module %q: %s", mod, err.Error())
		return 0
	}

	fn, err := L.Load(bytes.NewReader(data), targetPath)
	if err != nil {
		if diag, ok := syntaxErrorDiagnostic(targetPath, data, err); ok && j.onSyntaxErr != nil {
			token := j.onSyntaxErr(diag)
			L.Error(lua.LString(token+": "+diag.Message), 0)
			return 0
		}
		L.RaiseError("%s", err.Error())
		return 0
	}

	j.loading[normKey] = true
	defer delete(j.loading, normKey)

	top := L.GetTop()
	L.Push(fn)
	L.Call(0, 1)

	var ret lua.LValue = lua.LTrue
	if L.GetTop() > top {
		v := L.Get(top + 1)
		if v != lua.LNil {
			ret = v
		}
	}
	L.SetTop(top)

	j.cache[normKey] = ret
	if j.onExecuted != nil {
		j.onExecuted(realPath)
	}
	L.Push(ret)
	return 1
}

func resolvePluginModule(pluginsDir, mod string) (normKey, targetPath, realPath string, err error) {
	if strings.TrimSpace(pluginsDir) == "" {
		return "", "", "", fmt.Errorf("module %q not found: disk plugin discovery is disabled", mod)
	}
	if mod == "" || strings.TrimSpace(mod) != mod || strings.ContainsRune(mod, 0) {
		return "", "", "", fmt.Errorf("invalid module name %q", mod)
	}
	if filepath.IsAbs(mod) || filepath.VolumeName(mod) != "" ||
		strings.HasPrefix(mod, "/") || strings.HasPrefix(mod, "\\") ||
		strings.Contains(mod, "\\") || strings.Contains(mod, ":") ||
		strings.Contains(mod, "..") {
		return "", "", "", fmt.Errorf("module %q escapes plugins directory", mod)
	}

	normalized := strings.ReplaceAll(mod, "/", ".")
	parts := strings.Split(normalized, ".")
	if len(parts) == 0 {
		return "", "", "", fmt.Errorf("invalid module name %q", mod)
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", "", "", fmt.Errorf("invalid module name %q", mod)
		}
	}

	normKey = strings.Join(parts, ".")
	baseClean := filepath.Clean(pluginsDir)

	fileParts := make([]string, len(parts))
	copy(fileParts, parts)
	fileParts[len(fileParts)-1] += ".lua"
	fileCandidate := filepath.Clean(filepath.Join(append([]string{baseClean}, fileParts...)...))
	relCheck, relErr := filepath.Rel(baseClean, fileCandidate)
	if relErr != nil || !isSubPathRel(relCheck) {
		return "", "", "", fmt.Errorf("module %q escapes plugins directory", mod)
	}

	dirPath := filepath.Clean(filepath.Join(append([]string{baseClean}, parts...)...))
	dirInitCandidate := filepath.Clean(filepath.Join(dirPath, "init.lua"))
	dirRelCheck, dirRelErr := filepath.Rel(baseClean, dirInitCandidate)
	if dirRelErr != nil || !isSubPathRel(dirRelCheck) {
		return "", "", "", fmt.Errorf("module %q escapes plugins directory", mod)
	}

	baseReal, err := filepath.EvalSymlinks(baseClean)
	if err != nil {
		return "", "", "", fmt.Errorf("module %q not found: %w", mod, err)
	}

	// 1. Prefer direct file module <pluginsDir>/<a>/<b>.lua inside symlink jail.
	if targetReal, evalErr := filepath.EvalSymlinks(fileCandidate); evalErr == nil {
		realRel, realErr := filepath.Rel(baseReal, targetReal)
		if realErr != nil || !isSubPathRel(realRel) {
			return "", "", "", fmt.Errorf("module %q symlink escapes plugins directory", mod)
		}
		info, statErr := os.Stat(targetReal)
		if statErr != nil || info.IsDir() {
			return "", "", "", errors.New("module is not a readable lua file")
		}
		return normKey, fileCandidate, targetReal, nil
	} else if !errors.Is(evalErr, os.ErrNotExist) {
		return "", "", "", fmt.Errorf("module %q not found: %w", mod, evalErr)
	}

	// 2. Fall back to directory module <pluginsDir>/<a>/<b>/init.lua inside symlink jail.
	dirReal, dirEvalErr := filepath.EvalSymlinks(dirPath)
	if dirEvalErr != nil {
		return "", "", "", fmt.Errorf("module %q not found: %w", mod, dirEvalErr)
	}
	dirRealRel, dirRealErr := filepath.Rel(baseReal, dirReal)
	if dirRealErr != nil || !isSubPathRel(dirRealRel) {
		return "", "", "", fmt.Errorf("module %q symlink escapes plugins directory", mod)
	}

	initReal, initEvalErr := filepath.EvalSymlinks(dirInitCandidate)
	if initEvalErr != nil {
		return "", "", "", fmt.Errorf("module %q not found: %w", mod, initEvalErr)
	}
	initRealRel, initRealErr := filepath.Rel(baseReal, initReal)
	if initRealErr != nil || !isSubPathRel(initRealRel) {
		return "", "", "", fmt.Errorf("module %q symlink escapes plugins directory", mod)
	}

	info, statErr := os.Stat(initReal)
	if statErr != nil || info.IsDir() {
		return "", "", "", errors.New("module is not a readable lua file")
	}

	return normKey, dirInitCandidate, initReal, nil
}

func isSubPathRel(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
