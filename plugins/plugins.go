// Package plugins embeds and exposes the canonical built-in ported Lua plugins
// (such as flash and which-key) alongside their bilingual manifests so the
// plugin runtime can load them deterministically without external disk files.
package plugins

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

//go:embed flash/plugin.toml flash/init.lua which-key/plugin.toml which-key/init.lua
var builtinFS embed.FS

var builtinDirs = []string{
	"flash",
	"which-key",
}

// Manifest describes metadata parsed from a built-in plugin's plugin.toml.
type Manifest struct {
	ID              string   `toml:"id"`
	Name            string   `toml:"name"`
	NameZh          string   `toml:"name_zh"`
	Version         string   `toml:"version"`
	Source          string   `toml:"source"`
	Description     string   `toml:"description"`
	DescriptionZh   string   `toml:"description_zh"`
	DefaultEnabled  bool     `toml:"default_enabled"`
	Entry           string   `toml:"entry"`
	ProvidesActions []string `toml:"provides_actions"`
}

// BuiltinPlugin bundles a built-in plugin's parsed Manifest with its embedded
// Lua entry script and virtual source path.
type BuiltinPlugin struct {
	Manifest   Manifest
	Script     string // full contents of init.lua
	ScriptPath string // virtual path like "builtin://plugins/flash/init.lua"
}

var (
	builtinOnce sync.Once
	builtinList []BuiltinPlugin
	builtinErr  error
)

func loadBuiltins() ([]BuiltinPlugin, error) {
	builtinOnce.Do(func() {
		loaded := make([]BuiltinPlugin, 0, len(builtinDirs))
		seenIDs := make(map[string]bool, len(builtinDirs))

		for _, dir := range builtinDirs {
			manifestFile := path.Join(dir, "plugin.toml")
			rawManifest, err := builtinFS.ReadFile(manifestFile)
			if err != nil {
				builtinErr = fmt.Errorf("plugins: read %s: %w", manifestFile, err)
				return
			}

			var m Manifest
			md, err := toml.Decode(string(rawManifest), &m)
			if err != nil {
				builtinErr = fmt.Errorf("plugins: parse %s: %w", manifestFile, err)
				return
			}
			if undecoded := md.Undecoded(); len(undecoded) > 0 {
				builtinErr = fmt.Errorf("plugins: unknown key %q in %s", undecoded[0].String(), manifestFile)
				return
			}

			m.ID = strings.TrimSpace(m.ID)
			if m.ID == "" {
				builtinErr = fmt.Errorf("plugins: %s missing required id", manifestFile)
				return
			}
			idLower := strings.ToLower(m.ID)
			if seenIDs[idLower] {
				builtinErr = fmt.Errorf("plugins: duplicate built-in plugin id %q", m.ID)
				return
			}
			seenIDs[idLower] = true

			m.Entry = strings.TrimSpace(m.Entry)
			if m.Entry == "" {
				builtinErr = fmt.Errorf("plugins: %s missing required entry", manifestFile)
				return
			}
			cleanEntry := path.Clean(strings.ReplaceAll(m.Entry, "\\", "/"))
			if cleanEntry == "." || cleanEntry == ".." || strings.HasPrefix(cleanEntry, "/") || strings.HasPrefix(cleanEntry, "../") {
				builtinErr = fmt.Errorf("plugins: %s has invalid entry %q", manifestFile, m.Entry)
				return
			}
			m.Entry = cleanEntry

			scriptEmbedPath := path.Join(dir, cleanEntry)
			rawScript, err := builtinFS.ReadFile(scriptEmbedPath)
			if err != nil {
				builtinErr = fmt.Errorf("plugins: read entry %s: %w", scriptEmbedPath, err)
				return
			}

			loaded = append(loaded, BuiltinPlugin{
				Manifest:   m,
				Script:     string(rawScript),
				ScriptPath: "builtin://plugins/" + scriptEmbedPath,
			})
		}

		sort.Slice(loaded, func(i, j int) bool {
			li := strings.ToLower(loaded[i].Manifest.ID)
			lj := strings.ToLower(loaded[j].Manifest.ID)
			if li != lj {
				return li < lj
			}
			return loaded[i].Manifest.ID < loaded[j].Manifest.ID
		})

		builtinList = loaded
	})

	return builtinList, builtinErr
}

func cloneBuiltinPlugin(bp BuiltinPlugin) BuiltinPlugin {
	out := bp
	if len(bp.Manifest.ProvidesActions) > 0 {
		out.Manifest.ProvidesActions = make([]string, len(bp.Manifest.ProvidesActions))
		copy(out.Manifest.ProvidesActions, bp.Manifest.ProvidesActions)
	}
	return out
}

// BuiltinPlugins returns defensive copies of all embedded built-in plugins,
// deterministically sorted by Manifest.ID.
func BuiltinPlugins() ([]BuiltinPlugin, error) {
	list, err := loadBuiltins()
	if err != nil {
		return nil, err
	}
	out := make([]BuiltinPlugin, len(list))
	for i, bp := range list {
		out[i] = cloneBuiltinPlugin(bp)
	}
	return out, nil
}

// LookupBuiltin performs a case-insensitive lookup of an embedded built-in
// plugin by ID.
func LookupBuiltin(id string) (BuiltinPlugin, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return BuiltinPlugin{}, false
	}
	list, err := loadBuiltins()
	if err != nil {
		return BuiltinPlugin{}, false
	}
	for _, bp := range list {
		if strings.EqualFold(bp.Manifest.ID, target) {
			return cloneBuiltinPlugin(bp), true
		}
	}
	return BuiltinPlugin{}, false
}
