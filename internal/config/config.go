// Package config manages ~/.skein/ directory layout, config.toml hot-reload
// with atomic fallback on validation failure, and 0600 credential files.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BurntSushi/toml"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	ConfigFileName         = "config.toml"
	DaemonEndpointFileName = "daemon.json"

	DiagCodeTOMLSyntax  = "ERR_CONFIG_TOML_SYNTAX"
	DiagCodeTOMLDecode  = "ERR_CONFIG_TOML_DECODE"
	DiagCodeUnknownKey   = "ERR_CONFIG_UNKNOWN_KEY"
	DiagCodeInvalidEnum  = "ERR_CONFIG_INVALID_ENUM"
	DiagCodeInvalidDim   = "ERR_CONFIG_INVALID_DIMENSION"
	DiagCodeInvalidRange = "ERR_CONFIG_INVALID_RANGE"
	DiagCodeInvalidURL   = "ERR_CONFIG_INVALID_URL"
	DiagCodeIO           = "ERR_CONFIG_IO"
)

// Diagnostic describes a syntax or semantic configuration issue with 1-based
// source coordinates so thin clients can offer "[Open in $EDITOR +<line>]".
type Diagnostic struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AppConfig mirrors ~/.skein/config.toml.
type AppConfig struct {
	Language       string                   `toml:"language" json:"language"`
	Theme          string                   `toml:"theme" json:"theme"`
	VimMode        bool                     `toml:"vim_mode" json:"vim_mode"`
	Preset         string                   `toml:"preset" json:"preset"`
	MatchMode      string                   `toml:"match_mode" json:"match_mode"`
	SubmitFocus    string                   `toml:"submit_focus" json:"submit_focus"`
	IMEMode        string                   `toml:"ime_mode" json:"ime_mode"`
	Editor         string                   `toml:"editor" json:"editor"`
	DefaultHarness string                   `toml:"default_harness" json:"default_harness,omitempty"`
	DefaultModel   string                   `toml:"default_model" json:"default_model,omitempty"`
	DefaultEffort  string                   `toml:"default_effort" json:"default_effort,omitempty"`
	StarredModels  []string                 `toml:"starred_models" json:"starred_models,omitempty"`
	DefaultEnvMode string                   `toml:"default_env_mode" json:"default_env_mode,omitempty"`
	Layout         LayoutConfig             `toml:"layout" json:"layout"`
	Daemon         DaemonConfig             `toml:"daemon" json:"daemon"`
	Notifications  NotificationsConfig      `toml:"notifications" json:"notifications"`
	Approval       ApprovalConfig           `toml:"approval" json:"approval"`
	Peer           PeerConfig               `toml:"peer" json:"peer"`
	Plugins        PluginsConfig            `toml:"plugins" json:"plugins"`
	Harnesses      map[string]HarnessConfig `toml:"harnesses" json:"harnesses,omitempty"`
	Roles          map[string]RoleConfig    `toml:"roles" json:"roles,omitempty"`
}

// RoleTarget specifies one concrete (harness, model, effort) binding inside a role's fallback chain.
type RoleTarget struct {
	Harness string `toml:"harness" json:"harness"`
	Model   string `toml:"model" json:"model,omitempty"`
	Effort  string `toml:"effort" json:"effort,omitempty"`
}

// RoleConfig mirrors a `[roles.<name>]` table in ~/.skein/config.toml.
type RoleConfig struct {
	Harness    string       `toml:"harness" json:"harness,omitempty"`
	Model      string       `toml:"model" json:"model,omitempty"`
	Effort     string       `toml:"effort" json:"effort,omitempty"`
	AccessMode string       `toml:"access_mode" json:"access_mode,omitempty"`
	When       string       `toml:"when" json:"when,omitempty"`
	Ephemeral  *bool        `toml:"ephemeral" json:"ephemeral,omitempty"`
	Fallback   []RoleTarget `toml:"fallback" json:"fallback,omitempty"`
}

// ToProtocol converts RoleConfig into its canonical protocol.ModelRoleConfig representation.
func (r RoleConfig) ToProtocol() protocol.ModelRoleConfig {
	var ep *bool
	if r.Ephemeral != nil {
		v := *r.Ephemeral
		ep = &v
	}
	var fallbacks []protocol.ModelRoleTarget
	if len(r.Fallback) > 0 {
		fallbacks = make([]protocol.ModelRoleTarget, 0, len(r.Fallback))
		for _, fb := range r.Fallback {
			fallbacks = append(fallbacks, protocol.ModelRoleTarget{
				Harness: protocol.HarnessKind(fb.Harness),
				Model:   fb.Model,
				Effort:  fb.Effort,
			}.Normalized())
		}
	}
	return protocol.ModelRoleConfig{
		Harness:    protocol.HarnessKind(r.Harness),
		Model:      r.Model,
		Effort:     r.Effort,
		AccessMode: protocol.AccessMode(r.AccessMode),
		When:       r.When,
		Ephemeral:  ep,
		Fallback:   fallbacks,
	}.Normalized()
}

// ToProtocolRoles converts AppConfig.Roles (reconciled with legacy default_harness/model/effort
// and legacy "fast" -> "task" role migration) into a canonical protocol role configuration map.
func (c AppConfig) ToProtocolRoles() map[string]protocol.ModelRoleConfig {
	raw := make(map[string]protocol.ModelRoleConfig, len(c.Roles))
	for rawName, rc := range c.Roles {
		name := protocol.NormalizeRoleName(rawName)
		if name == "" {
			continue
		}
		raw[name] = rc.ToProtocol()
	}
	out := protocol.NormalizeRoleConfigMap(raw)
	if def, ok := out[protocol.BuiltinRoleDefault]; (!ok || !def.HasTarget()) && strings.TrimSpace(c.DefaultHarness) != "" {
		def.Harness = protocol.HarnessKind(strings.ToLower(strings.TrimSpace(c.DefaultHarness)))
		def.Model = strings.TrimSpace(c.DefaultModel)
		def.Effort = strings.ToLower(strings.TrimSpace(c.DefaultEffort))
		out[protocol.BuiltinRoleDefault] = def.Normalized()
	}
	return out
}

// PluginsConfig configures built-in and user plugin enablement.
type PluginsConfig struct {
	Disabled []string `toml:"disabled" json:"disabled,omitempty"`
}

// LayoutConfig configures panel dimensions, view defaults, and chrome visibility.
type LayoutConfig struct {
	SidebarWidth    float64 `toml:"sidebar_width" json:"sidebar_width"`
	RightPanelWidth float64 `toml:"right_panel_width" json:"right_panel_width"`
	TerminalHeight  float64 `toml:"terminal_height" json:"terminal_height"`
	Statusbar       string  `toml:"statusbar" json:"statusbar"`
	ShowTabline     bool    `toml:"show_tabline" json:"show_tabline"`
	InsetCards      bool    `toml:"inset_cards" json:"inset_cards"`
	WideReading     bool    `toml:"wide_reading" json:"wide_reading"`
	SidebarView     string  `toml:"sidebar_view" json:"sidebar_view"`
	SidebarSort     string  `toml:"sidebar_sort" json:"sidebar_sort"`
	DiffOrder       string  `toml:"diff_order" json:"diff_order"`
}

// NotificationsConfig configures audio cues and desktop OS notifications for
// attention, approval, input, completion, error, and peer alert events.
type NotificationsConfig struct {
	SoundEnabled      bool `toml:"sound_enabled" json:"sound_enabled"`
	SoundOnDone       bool `toml:"sound_on_done" json:"sound_on_done"`
	SoundOnInput      bool `toml:"sound_on_input" json:"sound_on_input"`
	SoundOnAttention  bool `toml:"sound_on_attention" json:"sound_on_attention"`
	DesktopEnabled    bool `toml:"desktop_enabled" json:"desktop_enabled"`
	NotifyOnApproval  bool `toml:"notify_on_approval" json:"notify_on_approval"`
	NotifyOnInput     bool `toml:"notify_on_input" json:"notify_on_input"`
	NotifyOnDone      bool `toml:"notify_on_done" json:"notify_on_done"`
	NotifyOnError     bool `toml:"notify_on_error" json:"notify_on_error"`
	NotifyOnPeerAlert bool `toml:"notify_on_peer_alert" json:"notify_on_peer_alert"`
	DoneInSightQuiet  bool `toml:"done_in_sight_quiet" json:"done_in_sight_quiet"`
	EscalationEnabled bool `toml:"escalation_enabled" json:"escalation_enabled"`
	ChattyMutePrompt  bool `toml:"chatty_mute_prompt" json:"chatty_mute_prompt"`
}

// ApprovalConfig configures risk-boundary approval handling.
type ApprovalConfig struct {
	Mode                          string `toml:"mode" json:"mode"`
	AutoApproveWorkspaceWrites    bool   `toml:"auto_approve_workspace_writes" json:"auto_approve_workspace_writes"`
	AutoApproveSafeOfficeCommands bool   `toml:"auto_approve_safe_office_commands" json:"auto_approve_safe_office_commands"`
	BackupBeforeOfficeOverwrite   bool   `toml:"backup_before_office_overwrite" json:"backup_before_office_overwrite"`
	AutoSummonPeek                bool   `toml:"auto_summon_peek" json:"auto_summon_peek"`
}

// PeerConfig configures workspace peer awareness, collision handling, and messaging guardrails.
type PeerConfig struct {
	Policy          string `toml:"policy" json:"policy"`                       // "off" | "ambient_read" | "ask_on_wake" | "auto_collaborate"
	Ambient         string `toml:"ambient" json:"ambient"`                     // "off" | "delta"
	SteerOnConflict bool   `toml:"steer_on_conflict" json:"steer_on_conflict"`
	MaxHopDepth     int    `toml:"max_hop_depth" json:"max_hop_depth"`         // default 4, range [1, 8]
	TokenCap        int    `toml:"token_cap" json:"token_cap"`                 // default 400, range [128, 2000]
	WakeCooldownSec int    `toml:"wake_cooldown_sec" json:"wake_cooldown_sec"` // default 5, range [0, 300]
}

// ToProtocol converts PeerConfig into its canonical protocol.PeerPolicy representation.
func (c PeerConfig) ToProtocol() protocol.PeerPolicy {
	return protocol.PeerPolicy{
		Policy:          protocol.PeerPolicyMode(c.Policy),
		Ambient:         protocol.PeerAmbientMode(c.Ambient),
		SteerOnConflict: c.SteerOnConflict,
		MaxHopDepth:     c.MaxHopDepth,
		TokenCap:        c.TokenCap,
		WakeCooldownSec: c.WakeCooldownSec,
	}
}

// DaemonConfig configures local loopback, optional direct WSS, E2EE Relay,
// optional direct Apple APNs push credentials, and optional self-hosted app
// update package distribution directory / LAN Web OTA URL.
type DaemonConfig struct {
	LoopbackListen string `toml:"loopback_listen" json:"loopback_listen"`
	WSSListen      string `toml:"wss_listen" json:"wss_listen"`
	WSSPublicURL   string `toml:"wss_public_url" json:"wss_public_url,omitempty"`
	RelayURL       string `toml:"relay_url" json:"relay_url"`
	RelayKey       string `toml:"relay_key" json:"relay_key,omitempty"`
	RelayAutoBind  bool   `toml:"relay_auto_bind" json:"relay_auto_bind"`
	UpdatesDir     string `toml:"updates_dir" json:"updates_dir,omitempty"`
	UpdatesURL     string `toml:"updates_url" json:"updates_url,omitempty"`
	APNSKeyPath    string `toml:"apns_key_path" json:"apns_key_path,omitempty"`
	APNSKeyID      string `toml:"apns_key_id" json:"apns_key_id,omitempty"`
	APNSTeamID     string `toml:"apns_team_id" json:"apns_team_id,omitempty"`
	APNSTopic      string `toml:"apns_topic" json:"apns_topic,omitempty"`
}

// HarnessConfig holds per-harness binary path and optional upgrade command overrides.
// Note: Antigravity arguments are locked by internal/adapter to `acp --stdio --disable-telemetry`
// (and `update` for explicit upgrades; `-p`/`--print` is unconditionally forbidden).
type HarnessConfig struct {
	Binary         string   `toml:"binary" json:"binary"`
	UpgradeCommand []string `toml:"upgrade_command" json:"upgrade_command,omitempty"`
}

// DefaultConfig returns the baseline AppConfig used when ~/.skein/config.toml
// is absent or omits optional fields.
func DefaultConfig() AppConfig {
	return AppConfig{
		Language:       "auto",
		Theme:          "Dusk Light",
		VimMode:        true,
		Preset:         "qwerty-hjkl",
		MatchMode:      "logical",
		SubmitFocus:    "timeline",
		IMEMode:        "remember",
		Editor:         "nvim",
		DefaultHarness: "",
		DefaultEnvMode: "local",
		Layout: LayoutConfig{
			SidebarWidth:    248.0,
			RightPanelWidth: 440.0,
			TerminalHeight:  210.0,
			Statusbar:       "minimal",
			ShowTabline:     false,
			InsetCards:      true,
			WideReading:     false,
			SidebarView:     "projects",
			SidebarSort:     "updated",
			DiffOrder:       "smart",
		},
		Daemon: DaemonConfig{
			LoopbackListen: "127.0.0.1:0",
			WSSListen:      "",
			WSSPublicURL:   "",
			RelayURL:       "",
			RelayKey:       "",
			RelayAutoBind:  false,
		},
		Notifications: NotificationsConfig{
			SoundEnabled:      true,
			SoundOnDone:       true,
			SoundOnInput:      true,
			SoundOnAttention:  true,
			DesktopEnabled:    true,
			NotifyOnApproval:  true,
			NotifyOnInput:     true,
			NotifyOnDone:      true,
			NotifyOnError:     true,
			NotifyOnPeerAlert: true,
			DoneInSightQuiet:  true,
			EscalationEnabled: true,
			ChattyMutePrompt:  true,
		},
		Approval: ApprovalConfig{
			Mode:                          "boundary",
			AutoApproveWorkspaceWrites:    true,
			AutoApproveSafeOfficeCommands: true,
			BackupBeforeOfficeOverwrite:   true,
			AutoSummonPeek:                false,
		},
		Peer: PeerConfig{
			Policy:          string(protocol.PeerPolicyAutoCollaborate),
			Ambient:         string(protocol.PeerAmbientDelta),
			SteerOnConflict: true,
			MaxHopDepth:     protocol.PeerDefaultMaxHopDepth,
			TokenCap:        protocol.PeerDefaultTokenCap,
			WakeCooldownSec: protocol.PeerDefaultWakeCooldownSec,
		},
		Harnesses: map[string]HarnessConfig{},
		Roles:     map[string]RoleConfig{},
	}
}

// HarnessBinary resolves the configured binary override for kind from cfg.Harnesses,
// treating "agy" and "antigravity" as mutual fallback aliases.
// It returns "" when no override is configured.
func HarnessBinary(cfg AppConfig, kind string) string {
	if len(cfg.Harnesses) == 0 {
		return ""
	}
	key := strings.ToLower(strings.TrimSpace(kind))
	if key == "" {
		return ""
	}
	lookup := func(target string) string {
		if hc, ok := cfg.Harnesses[target]; ok {
			if b := strings.TrimSpace(hc.Binary); b != "" {
				return b
			}
		}
		for k, hc := range cfg.Harnesses {
			if strings.EqualFold(strings.TrimSpace(k), target) {
				if b := strings.TrimSpace(hc.Binary); b != "" {
					return b
				}
			}
		}
		return ""
	}
	if b := lookup(key); b != "" {
		return b
	}
	canon := protocol.NormalizeHarnessKind(key)
	if canon != "" && string(canon) != key {
		if b := lookup(string(canon)); b != "" {
			return b
		}
	}
	for _, alias := range protocol.HarnessAliases(canon) {
		if alias != key {
			if b := lookup(alias); b != "" {
				return b
			}
		}
	}
	return ""
}

// HarnessUpgradeCommand resolves an optional configured upgrade argv override for kind
// from cfg.Harnesses, supporting all aliases registered in protocol.HarnessRegistry.
func HarnessUpgradeCommand(cfg AppConfig, kind string) []string {
	if len(cfg.Harnesses) == 0 {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(kind))
	if key == "" {
		return nil
	}
	cleanCmd := func(raw []string) []string {
		if len(raw) == 0 {
			return nil
		}
		out := make([]string, 0, len(raw))
		for _, tok := range raw {
			if t := strings.TrimSpace(tok); t != "" {
				out = append(out, t)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	lookup := func(target string) []string {
		if hc, ok := cfg.Harnesses[target]; ok {
			if cmd := cleanCmd(hc.UpgradeCommand); len(cmd) > 0 {
				return cmd
			}
		}
		for k, hc := range cfg.Harnesses {
			if strings.EqualFold(strings.TrimSpace(k), target) {
				if cmd := cleanCmd(hc.UpgradeCommand); len(cmd) > 0 {
					return cmd
				}
			}
		}
		return nil
	}
	if cmd := lookup(key); len(cmd) > 0 {
		return cmd
	}
	canon := protocol.NormalizeHarnessKind(key)
	if canon != "" && string(canon) != key {
		if cmd := lookup(string(canon)); len(cmd) > 0 {
			return cmd
		}
	}
	for _, alias := range protocol.HarnessAliases(canon) {
		if alias != key {
			if cmd := lookup(alias); len(cmd) > 0 {
				return cmd
			}
		}
	}
	return nil
}

func normalizeHarnesses(harnesses map[string]HarnessConfig) {
	if len(harnesses) == 0 {
		return
	}
	syncAlias := func(a, b string) {
		ca := harnesses[a]
		cb := harnesses[b]
		binA := HarnessBinary(AppConfig{Harnesses: harnesses}, a)
		binB := HarnessBinary(AppConfig{Harnesses: harnesses}, b)
		if binA != "" && strings.TrimSpace(cb.Binary) == "" {
			cb.Binary = binA
		}
		if binB != "" && strings.TrimSpace(ca.Binary) == "" {
			ca.Binary = binB
		}
		cmdA := HarnessUpgradeCommand(AppConfig{Harnesses: harnesses}, a)
		cmdB := HarnessUpgradeCommand(AppConfig{Harnesses: harnesses}, b)
		if len(cmdA) > 0 && len(cb.UpgradeCommand) == 0 {
			cb.UpgradeCommand = cmdA
		}
		if len(cmdB) > 0 && len(ca.UpgradeCommand) == 0 {
			ca.UpgradeCommand = cmdB
		}
		if ca.Binary != "" || len(ca.UpgradeCommand) > 0 {
			harnesses[a] = ca
		}
		if cb.Binary != "" || len(cb.UpgradeCommand) > 0 {
			harnesses[b] = cb
		}
	}
	for _, desc := range protocol.StructuredHarnessDescriptors() {
		for _, alias := range desc.Aliases {
			syncAlias(string(desc.Kind), alias)
		}
	}
}

func normalizeStarredModels(models []string) []string {
	if len(models) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(models))
	out := make([]string, 0, len(models))
	for _, raw := range models {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeDisabledPlugins(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// DefaultConfigTOML returns a starter ~/.skein/config.toml template with concise
// bilingual (zh-CN / en-US) comments that parses cleanly without diagnostics.
func DefaultConfigTOML() string {
	return `# skein configuration (~/.skein/config.toml)
# 界面语言 / UI locale: "auto" | "zh-CN" | "en-US"
language = "auto"

# 主题名称 / Theme name: "Skein Dark" | "Everforest" | "Gruvbox" | "Skein Light" | "Dusk Dark" | "Dusk Light" or custom themes/*.toml
theme = "Dusk Light"

# Vim 模式开关 / Enable Vim modal editing & navigation: true (Vim) | false (Standard)
vim_mode = true

# 键位预设 / Keymap preset: "qwerty-hjkl" | "colemak-neui"
preset = "qwerty-hjkl"

# 按键匹配模式 / Key matching mode: "logical" (OS layout) | "physical" (scan code)
match_mode = "logical"

# 发送后焦点落点 / Focus target after prompt submit: "timeline" | "composer"
submit_focus = "timeline"

# 输入法策略 / Per-session IME policy: "remember" | "off_on_normal" | "always_off"
ime_mode = "remember"

# 外部编辑器 / External editor (supports {file} and {line} placeholders)
editor = "nvim"

[layout]
sidebar_width = 248.0
right_panel_width = 440.0
terminal_height = 210.0
# 状态栏样式 / Statusbar style: "minimal" | "lualine" | "hidden"
statusbar = "minimal"
show_tabline = false

[daemon]
loopback_listen = "127.0.0.1:0"
wss_listen = ""
wss_public_url = ""
relay_url = ""
relay_key = ""
relay_auto_bind = false
# 可选直连 Apple APNs（iOS 后台通知与灵动岛实时更新，直连/Relay 模式均可用）
# Optional direct Apple APNs (.p8 ES256 key) for iOS background alerts & Dynamic Island Live Activities:
# apns_key_path = "~/.skein/AuthKey_XXXXXXXXXX.p8"
# apns_key_id = "XXXXXXXXXX"
# apns_team_id = "YYYYYYYYYY"
# apns_topic = "io.github.xinghe98.skein"

[peer]
# 多会话协作策略 / Peer collaboration policy: "off" | "ambient_read" | "ask_on_wake" | "auto_collaborate"
policy = "auto_collaborate"
# 无感态势注入 / Ambient workspace peer context: "off" | "delta"
ambient = "delta"
steer_on_conflict = true
max_hop_depth = 4
token_cap = 400
wake_cooldown_sec = 5

# 可选插件开关 / Optional built-in or user plugins to disable:
# [plugins]
# disabled = ["flash", "which-key"]

# 可选模型角色映射（跨 Harness 子 Agent 省 Token 路由） / Optional cross-harness model roles:
# [roles.task]
# harness = "omp"
# model = "deepseek/deepseek-chat"
# effort = "low"
# when = "Routine/repetitive coding, tests, searches, summaries (parent judges complexity)"
# ephemeral = true
# fallback = [{ harness = "agy", model = "gemini-3-flash", effort = "low" }]
#
# [roles.review]
# harness = "codex"
# model = "gpt-5.3-codex"
# effort = "medium"
# access_mode = "plan"
# when = "Independent read-only code and diff review"
#
# 可选 Harness 可执行文件路径覆盖 / Optional harness binary overrides:
# [harnesses.agy]
# binary = "agy" # Antigravity args are locked to: acp --stdio --disable-telemetry
#
# [harnesses.codex]
# binary = "codex"
#
# [harnesses.droid]
# binary = "droid"
`
}

// DefaultKeymapTOML returns a starter ~/.skein/keymap.toml template with concise
// bilingual (zh-CN / en-US) comments for on-demand desktop initialization.
func DefaultKeymapTOML() string {
	return `# skein keymap (~/.skein/keymap.toml)
# 预设键位 / Base preset: "qwerty-hjkl" | "colemak-neui"
preset = "qwerty-hjkl"

# 前导键 / Leader key
leader = "<Space>"

# which-key 提示延迟毫秒数 / Delay before which-key popup (ms)
which_key_delay_ms = 250

# 多键序列超时毫秒数 / Multi-key chord timeout (ms)
timeoutlen_ms = 500

# 按键匹配模式 / Key matching mode: "logical" | "physical"
match_mode = "logical"

# 示例：绑定自定义快捷键（支持模式简写 n/i/v/t/c/o 或完整名称）
# Example: Custom keybinding (supports short aliases n/i/v/t/c/o or canonical mode names)
# [[bind]]
# mode = "n"
# context = "global"
# keys = "<Leader>pf"
# action = "picker.open"
# desc = "Pick files"
# args = { category = "files" }
`
}

// DefaultHooksTOML returns a starter ~/.skein/hooks.toml template with concise
// bilingual (zh-CN / en-US) comments for on-demand desktop initialization.
func DefaultHooksTOML() string {
	return `# skein lifecycle hooks (~/.skein/hooks.toml)
# 支持事件 / Events: SessionCreated, TurnStarted, TurnCompleted, ApprovalRequested, DiffUpdated, ModeChanged, PeerMessageReceived, FileOverlapDetected
#
# 示例：Diff 更新时在 NORMAL 模式下自动展开右侧面板
# Example: Toggle right panel when DiffUpdated fires in NORMAL mode
# [[hook]]
# event = "DiffUpdated"
# [hook.filter]
# context = "*"
# mode = "NORMAL"
# [[hook.pipeline]]
# action = "panel.toggle_right_panel"
`
}

// Snapshot is an immutable point-in-time configuration state swapped atomically by Manager.
type Snapshot struct {
	HomeDir string
	Config  AppConfig
}

// Manager holds the active configuration Snapshot behind an atomic pointer.
// Failed Reload attempts preserve the last known-good Snapshot.
type Manager struct {
	homeDir string
	current atomic.Pointer[Snapshot]

	mu     sync.RWMutex
	onDiag func([]Diagnostic)
}

// ResolveHomeDir resolves the skein state/config directory ($SKEIN_HOME if non-empty,
// else ~/.skein) and ensures it exists with 0700 permissions.
func ResolveHomeDir() (string, error) {
	if envHome := strings.TrimSpace(os.Getenv("SKEIN_HOME")); envHome != "" {
		clean := filepath.Clean(envHome)
		if err := ensureSecureDir(clean); err != nil {
			return "", fmt.Errorf("config: ensure SKEIN_HOME %q: %w", clean, err)
		}
		return clean, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve user home: %w", err)
	}
	dir := filepath.Join(userHome, ".skein")
	if err := ensureSecureDir(dir); err != nil {
		return "", fmt.Errorf("config: ensure home dir %q: %w", dir, err)
	}
	return dir, nil
}

// NewManager initializes a Manager rooted at homeDir (resolving default homeDir when empty),
// seeds a valid default Snapshot, and performs the initial load of config.toml.
func NewManager(homeDir string) (*Manager, []Diagnostic, error) {
	var err error
	if strings.TrimSpace(homeDir) == "" {
		homeDir, err = ResolveHomeDir()
		if err != nil {
			return nil, nil, err
		}
	} else {
		homeDir = filepath.Clean(homeDir)
		if err := ensureSecureDir(homeDir); err != nil {
			return nil, nil, fmt.Errorf("config: ensure home dir %q: %w", homeDir, err)
		}
	}

	m := &Manager{homeDir: homeDir}
	m.current.Store(&Snapshot{
		HomeDir: homeDir,
		Config:  DefaultConfig(),
	})

	_, diags, reloadErr := m.Reload()
	if reloadErr != nil {
		return m, diags, reloadErr
	}
	return m, diags, nil
}

// OnDiagnostics registers an optional callback invoked whenever Reload completes.
func (m *Manager) OnDiagnostics(fn func([]Diagnostic)) {
	m.mu.Lock()
	m.onDiag = fn
	m.mu.Unlock()
}

// Current returns the active valid configuration Snapshot without locking.
func (m *Manager) Current() *Snapshot {
	return m.current.Load()
}

// Reload parses and validates <homeDir>/config.toml.
// If parsing or semantic validation fails, the previous valid Snapshot is retained
// atomically and returned alongside structured diagnostics and a non-nil error.
func (m *Manager) Reload() (*Snapshot, []Diagnostic, error) {
	cfgPath := filepath.Join(m.homeDir, ConfigFileName)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			snap := &Snapshot{
				HomeDir: m.homeDir,
				Config:  DefaultConfig(),
			}
			m.current.Store(snap)
			m.emitDiagnostics(nil)
			return snap, nil, nil
		}
		diags := []Diagnostic{{
			File:    cfgPath,
			Line:    1,
			Column:  1,
			Code:    DiagCodeIO,
			Message: err.Error(),
		}}
		m.emitDiagnostics(diags)
		return m.Current(), diags, fmt.Errorf("config: read %s: %w", cfgPath, err)
	}

	raw := string(data)
	cfg := DefaultConfig()
	md, decErr := toml.Decode(raw, &cfg)
	if decErr != nil {
		diag := buildTOMLDiagnostic(cfgPath, raw, decErr)
		diags := []Diagnostic{diag}
		m.emitDiagnostics(diags)
		return m.Current(), diags, fmt.Errorf("config: parse %s:%d:%d: %w", cfgPath, diag.Line, diag.Column, decErr)
	}

	if cfg.Harnesses == nil {
		cfg.Harnesses = map[string]HarnessConfig{}
	}
	normalizeHarnesses(cfg.Harnesses)
	cfg.DefaultModel = strings.TrimSpace(cfg.DefaultModel)
	cfg.DefaultEffort = strings.ToLower(strings.TrimSpace(cfg.DefaultEffort))
	cfg.Roles = normalizeRoles(cfg.Roles, &cfg)
	cfg.StarredModels = normalizeStarredModels(cfg.StarredModels)
	cfg.Plugins.Disabled = normalizeDisabledPlugins(cfg.Plugins.Disabled)
	if normURL, err := protocol.NormalizeUpdatesURL(cfg.Daemon.UpdatesURL); err == nil {
		cfg.Daemon.UpdatesURL = normURL
	} else {
		cfg.Daemon.UpdatesURL = strings.TrimSpace(cfg.Daemon.UpdatesURL)
	}

	diags := validateUndecodedKeys(cfgPath, raw, md)
	diags = append(diags, validateAppConfig(cfgPath, raw, cfg)...)
	if len(diags) > 0 {
		m.emitDiagnostics(diags)
		first := diags[0]
		return m.Current(), diags, fmt.Errorf("config: validation failed at %s:%d:%d (%s): %s",
			first.File, first.Line, first.Column, first.Code, first.Message)
	}

	snap := &Snapshot{
		HomeDir: m.homeDir,
		Config:  cfg,
	}
	m.current.Store(snap)
	m.emitDiagnostics(nil)
	return snap, nil, nil
}

func (m *Manager) emitDiagnostics(diags []Diagnostic) {
	m.mu.RLock()
	fn := m.onDiag
	m.mu.RUnlock()
	if fn == nil {
		return
	}
	if len(diags) == 0 {
		fn(nil)
		return
	}
	copied := make([]Diagnostic, len(diags))
	copy(copied, diags)
	fn(copied)
}

func buildTOMLDiagnostic(file, raw string, err error) Diagnostic {
	var parseErr toml.ParseError
	if errors.As(err, &parseErr) {
		line := parseErr.Position.Line
		if line <= 0 {
			line = parseErr.Line
		}
		if line <= 0 {
			line = 1
		}
		col := parseErr.Position.Col
		if col <= 0 {
			col = 1
		}
		msg := strings.TrimSpace(parseErr.Message)
		if msg == "" {
			msg = parseErr.Error()
		}
		return Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeTOMLSyntax,
			Message: msg,
		}
	}
	line, col := 1, 1
	// Attempt to locate key mentioned in type-mismatch errors (e.g. "toml: line X (last key \"layout.sidebar_width\"): ...").
	errText := err.Error()
	if idx := strings.Index(errText, "line "); idx >= 0 {
		var parsedLine int
		_, _ = fmt.Sscanf(errText[idx:], "line %d", &parsedLine)
		if parsedLine > 0 {
			line = parsedLine
		}
	}
	_ = raw
	return Diagnostic{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    DiagCodeTOMLDecode,
		Message: errText,
	}
}

func validateAppConfig(file, raw string, cfg AppConfig) []Diagnostic {
	var diags []Diagnostic

	switch cfg.Language {
	case "auto", "zh-CN", "en-US":
	default:
		line, col := findKeyLineCol(raw, "", "language")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid language %q (allowed: auto, zh-CN, en-US)", cfg.Language),
		})
	}

	switch cfg.Preset {
	case "qwerty-hjkl", "colemak-neui":
	default:
		line, col := findKeyLineCol(raw, "", "preset")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid preset %q (allowed: qwerty-hjkl, colemak-neui)", cfg.Preset),
		})
	}

	switch cfg.MatchMode {
	case "", "logical", "physical":
	default:
		line, col := findKeyLineCol(raw, "", "match_mode")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid match_mode %q (allowed: logical, physical)", cfg.MatchMode),
		})
	}

	switch cfg.SubmitFocus {
	case "", "timeline", "composer":
	default:
		line, col := findKeyLineCol(raw, "", "submit_focus")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid submit_focus %q (allowed: timeline, composer)", cfg.SubmitFocus),
		})
	}

	switch cfg.IMEMode {
	case "remember", "off_on_normal", "always_off":
	default:
		line, col := findKeyLineCol(raw, "", "ime_mode")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid ime_mode %q (allowed: remember, off_on_normal, always_off)", cfg.IMEMode),
		})
	}

	switch strings.TrimSpace(cfg.DefaultHarness) {
	case "", string(protocol.HarnessCodex), string(protocol.HarnessOMP), string(protocol.HarnessOpenCode), string(protocol.HarnessAntigravity), string(protocol.HarnessDroid):
	default:
		line, col := findKeyLineCol(raw, "", "default_harness")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid default_harness %q (allowed: empty, codex, omp, opencode, agy, droid)", cfg.DefaultHarness),
		})
	}

	switch strings.ToLower(strings.TrimSpace(cfg.DefaultEffort)) {
	case "", "off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
	default:
		line, col := findKeyLineCol(raw, "", "default_effort")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid default_effort %q (allowed: empty, off, none, minimal, low, medium, high, xhigh, max, ultra)", cfg.DefaultEffort),
		})
	}

	switch strings.TrimSpace(cfg.DefaultEnvMode) {
	case "", "local", "worktree":
	default:
		line, col := findKeyLineCol(raw, "", "default_env_mode")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid default_env_mode %q (allowed: local, worktree)", cfg.DefaultEnvMode),
		})
	}

	switch cfg.Layout.Statusbar {
	case "minimal", "lualine", "hidden":
	default:
		line, col := findKeyLineCol(raw, "layout", "statusbar")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid layout.statusbar %q (allowed: minimal, lualine, hidden)", cfg.Layout.Statusbar),
		})
	}

	switch cfg.Layout.SidebarView {
	case "projects", "attention", "status", "host", "harness", "recent":
	default:
		line, col := findKeyLineCol(raw, "layout", "sidebar_view")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid layout.sidebar_view %q (allowed: projects, attention, status, host, harness, recent)", cfg.Layout.SidebarView),
		})
	}

	switch cfg.Layout.SidebarSort {
	case "", "updated", "created", "manual":
		if cfg.Layout.SidebarSort == "" {
			cfg.Layout.SidebarSort = "updated"
		}
	default:
		line, col := findKeyLineCol(raw, "layout", "sidebar_sort")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid layout.sidebar_sort %q (allowed: updated, created, manual)", cfg.Layout.SidebarSort),
		})
	}

	switch cfg.Layout.DiffOrder {
	case "smart", "alpha":
	default:
		line, col := findKeyLineCol(raw, "layout", "diff_order")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid layout.diff_order %q (allowed: smart, alpha)", cfg.Layout.DiffOrder),
		})
	}

	switch cfg.Approval.Mode {
	case "boundary", "ask_all":
	default:
		line, col := findKeyLineCol(raw, "approval", "mode")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid approval.mode %q (allowed: boundary, ask_all)", cfg.Approval.Mode),
		})
	}

	if !protocol.PeerPolicyMode(cfg.Peer.Policy).Valid() {
		line, col := findKeyLineCol(raw, "peer", "policy")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid peer.policy %q (allowed: off, ambient_read, ask_on_wake, auto_collaborate)", cfg.Peer.Policy),
		})
	}

	if !protocol.PeerAmbientMode(cfg.Peer.Ambient).Valid() {
		line, col := findKeyLineCol(raw, "peer", "ambient")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidEnum,
			Message: fmt.Sprintf("invalid peer.ambient %q (allowed: off, delta)", cfg.Peer.Ambient),
		})
	}

	if cfg.Peer.MaxHopDepth < protocol.PeerMinMaxHopDepth || cfg.Peer.MaxHopDepth > protocol.PeerMaxMaxHopDepth {
		line, col := findKeyLineCol(raw, "peer", "max_hop_depth")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidRange,
			Message: fmt.Sprintf("peer.max_hop_depth must be within [%d, %d], got %d",
				protocol.PeerMinMaxHopDepth, protocol.PeerMaxMaxHopDepth, cfg.Peer.MaxHopDepth),
		})
	}

	if cfg.Peer.TokenCap < protocol.PeerMinTokenCap || cfg.Peer.TokenCap > protocol.PeerMaxTokenCap {
		line, col := findKeyLineCol(raw, "peer", "token_cap")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidRange,
			Message: fmt.Sprintf("peer.token_cap must be within [%d, %d], got %d",
				protocol.PeerMinTokenCap, protocol.PeerMaxTokenCap, cfg.Peer.TokenCap),
		})
	}

	if cfg.Peer.WakeCooldownSec < protocol.PeerMinWakeCooldownSec || cfg.Peer.WakeCooldownSec > protocol.PeerMaxWakeCooldownSec {
		line, col := findKeyLineCol(raw, "peer", "wake_cooldown_sec")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidRange,
			Message: fmt.Sprintf("peer.wake_cooldown_sec must be within [%d, %d], got %d",
				protocol.PeerMinWakeCooldownSec, protocol.PeerMaxWakeCooldownSec, cfg.Peer.WakeCooldownSec),
		})
	}

	if cfg.Layout.SidebarWidth <= 0 {
		line, col := findKeyLineCol(raw, "layout", "sidebar_width")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidDim,
			Message: fmt.Sprintf("layout.sidebar_width must be > 0, got %v", cfg.Layout.SidebarWidth),
		})
	}
	if cfg.Layout.RightPanelWidth <= 0 {
		line, col := findKeyLineCol(raw, "layout", "right_panel_width")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidDim,
			Message: fmt.Sprintf("layout.right_panel_width must be > 0, got %v", cfg.Layout.RightPanelWidth),
		})
	}
	if cfg.Layout.TerminalHeight <= 0 {
		line, col := findKeyLineCol(raw, "layout", "terminal_height")
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidDim,
			Message: fmt.Sprintf("layout.terminal_height must be > 0, got %v", cfg.Layout.TerminalHeight),
		})
	}

	if strings.TrimSpace(cfg.Daemon.UpdatesURL) != "" {
		if _, err := protocol.NormalizeUpdatesURL(cfg.Daemon.UpdatesURL); err != nil {
			line, col := findKeyLineCol(raw, "daemon", "updates_url")
			diags = append(diags, Diagnostic{
				File:    file,
				Line:    line,
				Column:  col,
				Code:    DiagCodeInvalidURL,
				Message: fmt.Sprintf("invalid daemon.updates_url: %v", err),
			})
		}
	}

	diags = append(diags, validateRolesConfig(file, raw, cfg.Roles)...)

	return diags
}

func validateUndecodedKeys(file, raw string, md toml.MetaData) []Diagnostic {
	undecoded := md.Undecoded()
	if len(undecoded) == 0 {
		return nil
	}
	var diags []Diagnostic
	for _, k := range undecoded {
		if isAllowedKnownContainerKey(md, k) {
			continue
		}
		line, col := findUnknownKeyLineCol(raw, k)
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeUnknownKey,
			Message: fmt.Sprintf("unknown configuration key %q", k.String()),
		})
	}
	return diags
}

func isAllowedKnownContainerKey(md toml.MetaData, k toml.Key) bool {
	if md.Type(k...) != "Hash" {
		return false
	}
	if len(k) == 1 {
		switch k[0] {
		case "layout", "daemon", "notifications", "approval", "peer", "plugins", "harnesses", "roles":
			return true
		}
	}
	if len(k) == 2 && (k[0] == "harnesses" || k[0] == "roles") && strings.TrimSpace(k[1]) != "" {
		return true
	}
	return false
}

func normalizeRoles(raw map[string]RoleConfig, cfg *AppConfig) map[string]RoleConfig {
	out := make(map[string]RoleConfig, len(raw)+1)
	for rawName, rc := range raw {
		name := protocol.NormalizeRoleName(rawName)
		if name == "" {
			continue
		}
		norm := RoleConfig{
			Harness:    strings.ToLower(strings.TrimSpace(rc.Harness)),
			Model:      strings.TrimSpace(rc.Model),
			Effort:     strings.ToLower(strings.TrimSpace(rc.Effort)),
			AccessMode: strings.ToLower(strings.TrimSpace(rc.AccessMode)),
			When:       strings.TrimSpace(rc.When),
		}
		if rc.Ephemeral != nil {
			v := *rc.Ephemeral
			norm.Ephemeral = &v
		}
		if len(rc.Fallback) > 0 {
			fbs := make([]RoleTarget, 0, len(rc.Fallback))
			for _, fb := range rc.Fallback {
				nf := RoleTarget{
					Harness: strings.ToLower(strings.TrimSpace(fb.Harness)),
					Model:   strings.TrimSpace(fb.Model),
					Effort:  strings.ToLower(strings.TrimSpace(fb.Effort)),
				}
				if nf.Harness == "" && nf.Model == "" && nf.Effort == "" {
					continue
				}
				fbs = append(fbs, nf)
			}
			if len(fbs) > 0 {
				norm.Fallback = fbs
			}
		}
		out[name] = norm
	}

	if cfg != nil {
		defRole, hasDef := out[protocol.BuiltinRoleDefault]
		if (!hasDef || defRole.Harness == "") && strings.TrimSpace(cfg.DefaultHarness) != "" {
			defRole.Harness = strings.ToLower(strings.TrimSpace(cfg.DefaultHarness))
			defRole.Model = strings.TrimSpace(cfg.DefaultModel)
			defRole.Effort = strings.ToLower(strings.TrimSpace(cfg.DefaultEffort))
			out[protocol.BuiltinRoleDefault] = defRole
		} else if hasDef && defRole.Harness != "" && strings.TrimSpace(cfg.DefaultHarness) == "" {
			cfg.DefaultHarness = defRole.Harness
			cfg.DefaultModel = defRole.Model
			cfg.DefaultEffort = defRole.Effort
		}
	}
	return out
}

func validateRolesConfig(file, raw string, roles map[string]RoleConfig) []Diagnostic {
	if len(roles) == 0 {
		return nil
	}
	var diags []Diagnostic
	customCount := 0
	for name, rc := range roles {
		sec := "roles." + name
		if err := protocol.ValidateRoleName(name); err != nil {
			line, col := findUnknownKeyLineCol(raw, toml.Key{"roles", name})
			diags = append(diags, Diagnostic{
				File:    file,
				Line:    line,
				Column:  col,
				Code:    DiagCodeInvalidEnum,
				Message: err.Error(),
			})
			continue
		}
		if !protocol.IsBuiltinRole(name) {
			customCount++
		}
		protoRole := rc.ToProtocol()
		if protoRole.HasTarget() || !protocol.IsBuiltinRole(name) {
			if !protocol.IsStructuredHarness(protoRole.Harness) {
				line, col := findKeyLineCol(raw, sec, "harness")
				diags = append(diags, Diagnostic{
					File:    file,
					Line:    line,
					Column:  col,
					Code:    DiagCodeInvalidEnum,
					Message: fmt.Sprintf("invalid %s.harness %q (allowed: codex, omp, opencode, agy, droid)", sec, rc.Harness),
				})
			}
		}
		if !protocol.IsValidRoleEffort(rc.Effort) {
			line, col := findKeyLineCol(raw, sec, "effort")
			diags = append(diags, Diagnostic{
				File:    file,
				Line:    line,
				Column:  col,
				Code:    DiagCodeInvalidEnum,
				Message: fmt.Sprintf("invalid %s.effort %q", sec, rc.Effort),
			})
		}
		if !protocol.IsValidRoleAccessMode(protocol.AccessMode(rc.AccessMode)) {
			line, col := findKeyLineCol(raw, sec, "access_mode")
			diags = append(diags, Diagnostic{
				File:    file,
				Line:    line,
				Column:  col,
				Code:    DiagCodeInvalidEnum,
				Message: fmt.Sprintf("invalid %s.access_mode %q (allowed: plan, ask, auto_edit, full_auto)", sec, rc.AccessMode),
			})
		}
		if len(rc.Fallback) > protocol.MaxRoleFallbacks {
			line, col := findKeyLineCol(raw, sec, "fallback")
			diags = append(diags, Diagnostic{
				File:    file,
				Line:    line,
				Column:  col,
				Code:    DiagCodeInvalidRange,
				Message: fmt.Sprintf("%s.fallback exceeds max %d targets", sec, protocol.MaxRoleFallbacks),
			})
		}
		for i, fb := range rc.Fallback {
			fbTarget := protocol.ModelRoleTarget{
				Harness: protocol.HarnessKind(fb.Harness),
				Model:   fb.Model,
				Effort:  fb.Effort,
			}.Normalized()
			if err := fbTarget.Validate(name, false); err != nil {
				line, col := findKeyLineCol(raw, sec, "fallback")
				diags = append(diags, Diagnostic{
					File:    file,
					Line:    line,
					Column:  col,
					Code:    DiagCodeInvalidEnum,
					Message: fmt.Sprintf("%s.fallback[%d]: %s", sec, i, err.Error()),
				})
			}
		}
	}
	if customCount > protocol.MaxCustomRoles {
		line, col := findUnknownKeyLineCol(raw, toml.Key{"roles"})
		diags = append(diags, Diagnostic{
			File:    file,
			Line:    line,
			Column:  col,
			Code:    DiagCodeInvalidRange,
			Message: fmt.Sprintf("custom model roles count %d exceeds maximum %d", customCount, protocol.MaxCustomRoles),
		})
	}
	return diags
}

func findUnknownKeyLineCol(raw string, k toml.Key) (int, int) {
	if len(k) == 0 {
		return 1, 1
	}
	for split := len(k) - 1; split >= 0; split-- {
		sec := strings.Join(k[:split], ".")
		lhsKey := strings.Join(k[split:], ".")
		if line, col, ok := lookupKeyNameLineCol(raw, sec, lhsKey); ok {
			return line, col
		}
	}
	fullSec := strings.Join(k, ".")
	lines := strings.Split(raw, "\n")
	for idx, origLine := range lines {
		trimmed := strings.TrimSpace(stripTOMLComment(origLine))
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(strings.Trim(trimmed, "[]"))
			if normalizeDottedTOMLPath(sec) == fullSec {
				col := len(origLine) - len(strings.TrimLeft(origLine, " \t")) + 1
				if col < 1 {
					col = 1
				}
				return idx + 1, col
			}
		}
	}
	return 1, 1
}

func lookupKeyNameLineCol(raw, section, key string) (int, int, bool) {
	lines := strings.Split(raw, "\n")
	currentSection := ""
	for idx, origLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(stripTOMLComment(origLine))
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(strings.Trim(trimmed, "[]"))
			currentSection = normalizeDottedTOMLPath(sec)
			continue
		}
		if currentSection != section {
			continue
		}
		eqIdx := strings.IndexByte(origLine, '=')
		if eqIdx < 0 {
			continue
		}
		lhs := strings.TrimSpace(origLine[:eqIdx])
		if normalizeDottedTOMLPath(lhs) != key {
			continue
		}
		col := len(origLine) - len(strings.TrimLeft(origLine, " \t")) + 1
		if col < 1 {
			col = 1
		}
		return lineNo, col, true
	}
	return 1, 1, false
}

func normalizeDottedTOMLPath(expr string) string {
	expr = strings.TrimSpace(expr)
	if (strings.HasPrefix(expr, `"`) && strings.HasSuffix(expr, `"`)) ||
		(strings.HasPrefix(expr, `'`) && strings.HasSuffix(expr, `'`)) {
		if !strings.Contains(expr[1:len(expr)-1], `"`) && !strings.Contains(expr[1:len(expr)-1], `'`) {
			return expr[1 : len(expr)-1]
		}
	}
	parts := strings.Split(expr, ".")
	for i, p := range parts {
		parts[i] = strings.Trim(strings.TrimSpace(p), `"'`)
	}
	return strings.Join(parts, ".")
}

// findKeyLineCol locates the 1-based line and value column for a TOML key within [section].
func findKeyLineCol(raw, section, key string) (int, int) {
	lines := strings.Split(raw, "\n")
	currentSection := ""
	for idx, origLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(stripTOMLComment(origLine))
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(strings.Trim(trimmed, "[]"))
			currentSection = sec
			continue
		}
		if currentSection != section {
			if section == "" || currentSection != "" {
				continue
			}
			eqIdx := strings.IndexByte(origLine, '=')
			if eqIdx < 0 {
				continue
			}
			lhs := normalizeDottedTOMLPath(origLine[:eqIdx])
			if lhs != section+"."+key {
				continue
			}
			rhs := origLine[eqIdx+1:]
			leadingSpaces := len(rhs) - len(strings.TrimLeft(rhs, " \t"))
			col := eqIdx + 1 + leadingSpaces + 1
			if col < 1 {
				col = 1
			}
			return lineNo, col
		}
		eqIdx := strings.IndexByte(origLine, '=')
		if eqIdx < 0 {
			continue
		}
		lhs := strings.TrimSpace(origLine[:eqIdx])
		if strings.Trim(lhs, `"'`) != key {
			continue
		}
		rhs := origLine[eqIdx+1:]
		leadingSpaces := len(rhs) - len(strings.TrimLeft(rhs, " \t"))
		col := eqIdx + 1 + leadingSpaces + 1
		if col < 1 {
			col = 1
		}
		return lineNo, col
	}
	return 1, 1
}

func stripTOMLComment(line string) string {
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inDouble {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if ch == '#' && !inSingle && !inDouble {
			return line[:i]
		}
	}
	return line
}

// WriteDaemonEndpoint atomically writes daemon.json inside homeDir with 0600 permissions
// via a sibling temporary file and atomic rename.
func WriteDaemonEndpoint(homeDir string, ep protocol.DaemonEndpointFile) error {
	if strings.TrimSpace(homeDir) == "" {
		return errors.New("config: homeDir must not be empty")
	}
	homeDir = filepath.Clean(homeDir)
	if err := ensureSecureDir(homeDir); err != nil {
		return fmt.Errorf("config: ensure home dir %q: %w", homeDir, err)
	}

	payload, err := json.MarshalIndent(ep, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshal daemon endpoint: %w", err)
	}
	payload = append(payload, '\n')

	tmpFile, err := os.CreateTemp(homeDir, ".daemon.json.tmp-*")
	if err != nil {
		return fmt.Errorf("config: create temp daemon endpoint: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := enforceSecretFileMode(tmpPath); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("config: chmod temp daemon endpoint: %w", err)
	}
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("config: write temp daemon endpoint: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("config: sync temp daemon endpoint: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("config: close temp daemon endpoint: %w", err)
	}

	dstPath := filepath.Join(homeDir, DaemonEndpointFileName)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("config: rename daemon endpoint to %q: %w", dstPath, err)
	}
	cleanupTmp = false

	if err := enforceSecretFileMode(dstPath); err != nil {
		return fmt.Errorf("config: enforce 0600 on %q: %w", dstPath, err)
	}
	return nil
}

// ReadDaemonEndpoint reads and validates <homeDir>/daemon.json.
func ReadDaemonEndpoint(homeDir string) (protocol.DaemonEndpointFile, error) {
	var ep protocol.DaemonEndpointFile
	if strings.TrimSpace(homeDir) == "" {
		return ep, errors.New("config: homeDir must not be empty")
	}
	path := filepath.Join(filepath.Clean(homeDir), DaemonEndpointFileName)
	if err := verifySecretFileMode(path); err != nil {
		return ep, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ep, fmt.Errorf("config: read daemon endpoint %q: %w", path, err)
	}
	if err := json.Unmarshal(data, &ep); err != nil {
		return ep, fmt.Errorf("config: decode daemon endpoint %q: %w", path, err)
	}
	if strings.TrimSpace(ep.Token) == "" {
		return ep, fmt.Errorf("config: daemon endpoint %q has empty bearer token", path)
	}
	return ep, nil
}
