package whichkey_test

import (
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/xinghe98/skein/internal/vim"
	whichkey "github.com/xinghe98/skein/plugins/which-key"
)

func intPtr(v int) *int { return &v }

func TestManifestMatchesConstants(t *testing.T) {
	data, err := os.ReadFile("plugin.toml")
	if err != nil {
		t.Fatalf("read plugin.toml: %v", err)
	}
	var manifest struct {
		ID              string   `toml:"id"`
		Name            string   `toml:"name"`
		NameZH          string   `toml:"name_zh"`
		Version         string   `toml:"version"`
		Source          string   `toml:"source"`
		DefaultEnabled  bool     `toml:"default_enabled"`
		Entry           string   `toml:"entry"`
		ProvidesActions []string `toml:"provides_actions"`
	}
	if _, err := toml.Decode(string(data), &manifest); err != nil {
		t.Fatalf("decode plugin.toml: %v", err)
	}
	if manifest.ID != whichkey.PluginID {
		t.Fatalf("manifest.id = %q, want %q", manifest.ID, whichkey.PluginID)
	}
	if !manifest.DefaultEnabled || manifest.Entry != "init.lua" {
		t.Fatalf("manifest = %+v, want default_enabled=true entry=init.lua", manifest)
	}
	if !slices.Contains(manifest.ProvidesActions, whichkey.ActionShow) {
		t.Fatalf("manifest.provides_actions = %v, want %q", manifest.ProvidesActions, whichkey.ActionShow)
	}
}

func TestDelayThresholdCustomConfigAndTOMLPrecedence(t *testing.T) {
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	if rt.Delay() != 250*time.Millisecond {
		t.Fatalf("default Delay() = %v, want 250ms", rt.Delay())
	}
	if rt.ShouldShow(t0) || rt.PendingHints() != nil {
		t.Fatal("which-key must be inactive when no prefix is pending")
	}

	// Default 250ms threshold: 249ms -> false, 250ms -> true.
	_, _ = eng.Dispatch(t0, "<Space>")
	if rt.ShouldShow(t0.Add(249 * time.Millisecond)) {
		t.Fatal("ShouldShow at 249ms = true, want false")
	}
	if !rt.ShouldShow(t0.Add(250 * time.Millisecond)) {
		t.Fatal("ShouldShow at 250ms = false, want true")
	}

	// Custom plugin delay_ms via Configure (120ms).
	rt.Configure(whichkey.Config{DelayMS: intPtr(120)})
	if rt.Delay() != 120*time.Millisecond {
		t.Fatalf("configured Delay() = %v, want 120ms", rt.Delay())
	}
	if rt.ShouldShow(t0.Add(119 * time.Millisecond)) {
		t.Fatal("ShouldShow at 119ms = true, want false")
	}
	if !rt.ShouldShow(t0.Add(120 * time.Millisecond)) {
		t.Fatal("ShouldShow at 120ms = false, want true")
	}

	// Negative delay_ms must be ignored.
	rt.Configure(whichkey.Config{DelayMS: intPtr(-50)})
	if rt.Delay() != 120*time.Millisecond {
		t.Fatalf("negative DelayMS mutated Delay() to %v, want 120ms", rt.Delay())
	}

	// Zero delay_ms shows immediately at t0.
	rt.Configure(whichkey.Config{DelayMS: intPtr(0)})
	if rt.Delay() != 0 || !rt.ShouldShow(t0) {
		t.Fatalf("0ms plugin delay: Delay=%v ShouldShow(t0)=%v, want (0, true)", rt.Delay(), rt.ShouldShow(t0))
	}

	// Explicit keymap.toml which_key_delay_ms MUST take precedence over plugin config.
	rt.Configure(whichkey.Config{DelayMS: intPtr(120)})
	keymapWithDelay := []byte("which_key_delay_ms = 180\n")
	if diags, err := eng.LoadTOML(keymapWithDelay, nil); err != nil || len(diags) > 0 {
		t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
	}
	if rt.Delay() != 180*time.Millisecond {
		t.Fatalf("TOML precedence Delay() = %v, want 180ms", rt.Delay())
	}
	_, _ = eng.Dispatch(t0, "<Space>")
	if rt.ShouldShow(t0.Add(179 * time.Millisecond)) {
		t.Fatal("ShouldShow at 179ms with TOML 180ms = true, want false")
	}
	if !rt.ShouldShow(t0.Add(180 * time.Millisecond)) {
		t.Fatal("ShouldShow at 180ms with TOML 180ms = false, want true")
	}

	// Reloading keymap.toml WITHOUT which_key_delay_ms restores plugin Configure precedence.
	if diags, err := eng.LoadTOML([]byte(""), nil); err != nil || len(diags) > 0 {
		t.Fatalf("LoadTOML empty failed: err=%v diags=%+v", err, diags)
	}
	if rt.Delay() != 120*time.Millisecond {
		t.Fatalf("after removing TOML delay, Delay() = %v, want plugin 120ms", rt.Delay())
	}

	// ResetConfig restores default 250ms.
	rt.ResetConfig()
	if rt.Delay() != 250*time.Millisecond {
		t.Fatalf("after ResetConfig, Delay() = %v, want 250ms", rt.Delay())
	}
}

func TestSortedPendingHintsAcrossPrefixes(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register("custom.reg_desc", "From Registry", nil)
	reg.Register("pipe.first", "Pipeline First Step", nil)
	reg.Register("pipe.second", "Pipeline Second Step", nil)

	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)

	eng.Unbind(vim.ModeNormal, vim.CtxGlobal, "<Leader>l")
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxDiff,
		Sequence: "<Leader>z",
		ActionID: "custom.reg_desc",
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxDiff,
		Sequence: "<Leader>r",
		RHS:      "gg",
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxDiff,
		Sequence: "<Leader>q",
		Pipeline: []vim.ActionStep{
			{Action: "pipe.first"},
			{Action: "pipe.second"},
		},
	})

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// 1. <Space> (Leader) in CtxDiff
	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(t0, "<Space>")
	hints := rt.PendingHints()

	var gotKeys []string
	byKey := make(map[string]whichkey.KeyHint, len(hints))
	for _, h := range hints {
		gotKeys = append(gotKeys, h.Key)
		byKey[h.Key] = h
	}
	wantKeys := []string{"a", "d", "g", "h", "j", "k", "o", "p", "q", "r", "s", "t", "z"}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("<Space> keys = %v, want %v", gotKeys, wantKeys)
	}
	if h := byKey["z"]; h.IsGroup || h.ActionID != "custom.reg_desc" || h.Label != "From Registry" {
		t.Fatalf("registry fallback hint 'z' = %+v", h)
	}
	if h := byKey["r"]; h.IsGroup || h.ActionID != "" || h.Label != "→ gg" {
		t.Fatalf("RHS fallback hint 'r' = %+v", h)
	}
	if h := byKey["q"]; h.IsGroup || h.ActionID != "pipe.first" || h.Label != "Pipeline First Step" {
		t.Fatalf("pipeline hint 'q' = %+v", h)
	}

	// 2. 'z' prefix in CtxTimeline
	eng.ClearPending()
	eng.SetContext(vim.CtxTimeline)
	_, _ = eng.Dispatch(t0, "z")
	zHints := rt.PendingHints()
	var zKeys []string
	for _, h := range zHints {
		zKeys = append(zKeys, h.Key)
	}
	wantZ := []string{"T", "a", "b", "t", "z"}
	if !slices.Equal(zKeys, wantZ) {
		t.Fatalf("'z' keys = %v, want %v", zKeys, wantZ)
	}

	// 3. 'g' prefix in CtxDiff
	eng.ClearPending()
	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(t0, "g")
	gHints := rt.PendingHints()
	var gKeys []string
	for _, h := range gHints {
		gKeys = append(gKeys, h.Key)
	}
	wantG := []string{"S", "a", "g", "n", "o", "r"}
	if !slices.Equal(gKeys, wantG) {
		t.Fatalf("'g' keys = %v, want %v", gKeys, wantG)
	}

	// 4. '<Space>s' nested prefix in CtxChat
	eng.ClearPending()
	eng.SetContext(vim.CtxChat)
	_, _ = eng.Dispatch(t0, "<Space>")
	_, _ = eng.Dispatch(t0.Add(20*time.Millisecond), "s")
	sHints := rt.PendingHints()
	if len(sHints) != 1 || sHints[0].Key != "v" || sHints[0].ActionID != vim.ActionSidebarCycleView || sHints[0].IsGroup {
		t.Fatalf("'<Space>s' hints = %+v, want single leaf 'v' -> %q", sHints, vim.ActionSidebarCycleView)
	}
}

func TestSemanticGroupIDsAndCustomGroupOverrides(t *testing.T) {
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)

	// Bind nested chords under <Space>q to exercise single-token group fallbacks:
	// [, ], z, y, <C-w>.
	eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>q[a", ActionID: "test.prev"})
	eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>q]a", ActionID: "test.next"})
	eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>qza", ActionID: "test.fold"})
	eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>qya", ActionID: "test.yank"})
	eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>q<C-w>a", ActionID: "test.win"})

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// 1. Canonical Leader groups: approval, diff, open, picker (plus unlabeled fallback +s, +t).
	_, _ = eng.Dispatch(t0, "<Space>")
	leaderMap := hintsByKey(rt.PendingHints())
	for _, tc := range []struct {
		key     string
		groupID string
		label   string
	}{
		{"a", "approval", "+approval"},
		{"g", "diff", "+diff"},
		{"o", "open", "+open"},
		{"p", "picker", "+picker"},
		{"s", "", "+s"},
		{"t", "", "+t"},
	} {
		h, ok := leaderMap[tc.key]
		if !ok || !h.IsGroup || h.GroupID != tc.groupID || h.Label != tc.label || h.CustomDesc {
			t.Fatalf("leader group %q = %+v (ok=%v), want IsGroup=true GroupID=%q Label=%q CustomDesc=false",
				tc.key, h, ok, tc.groupID, tc.label)
		}
	}

	// 2. Canonical single-token fallback groups: prev, next, fold_view, yank, window.
	_, _ = eng.Dispatch(t0.Add(10*time.Millisecond), "q")
	qMap := hintsByKey(rt.PendingHints())
	for _, tc := range []struct {
		key     string
		groupID string
		label   string
	}{
		{"[", "prev", "+prev"},
		{"]", "next", "+next"},
		{"z", "fold_view", "+fold/view"},
		{"y", "yank", "+yank"},
		{"<C-w>", "window", "+window"},
	} {
		h, ok := qMap[tc.key]
		if !ok || !h.IsGroup || h.GroupID != tc.groupID || h.Label != tc.label {
			t.Fatalf("single-token group %q = %+v (ok=%v), want GroupID=%q Label=%q",
				tc.key, h, ok, tc.groupID, tc.label)
		}
	}

	// 3. Dynamic <Leader> re-normalization when leader changes to ",".
	eng.SetLeader(",")
	_, _ = eng.Dispatch(t0, ",")
	commaMap := hintsByKey(rt.PendingHints())
	if h := commaMap["a"]; !h.IsGroup || h.GroupID != "approval" || h.Label != "+approval" {
		t.Fatalf("after SetLeader(\",\"), group 'a' = %+v, want approval/+approval", h)
	}
	eng.SetLeader("<Space>")

	// 4. Custom user group overrides via Configure:
	//    - Full-prefix override ("<Leader>s") takes precedence over single-token ("s")
	//    - Normalized key ("<Space>a") deterministically overrides default "<Leader>a"
	//    - Existing "<Leader>g" override replaces default diff group
	rt.Configure(whichkey.Config{
		Groups: map[string]whichkey.GroupSpec{
			"<Leader>g": {ID: "git", Label: "+git"},
			"<Space>a":  {ID: "my_approval", Label: "+review"},
			"<Leader>s": {ID: "sidebar", Label: "+sidebar"},
			"s":         {ID: "search_fallback", Label: "+search"},
		},
	})
	_, _ = eng.Dispatch(t0, "<Space>")
	overMap := hintsByKey(rt.PendingHints())
	if h := overMap["g"]; h.GroupID != "git" || h.Label != "+git" {
		t.Fatalf("overridden 'g' = %+v, want git/+git", h)
	}
	if h := overMap["a"]; h.GroupID != "my_approval" || h.Label != "+review" {
		t.Fatalf("normalized override 'a' = %+v, want my_approval/+review", h)
	}
	if h := overMap["s"]; h.GroupID != "sidebar" || h.Label != "+sidebar" {
		t.Fatalf("full-prefix priority 's' = %+v, want sidebar/+sidebar", h)
	}

	// Defensive copy check on Config().
	snap := rt.Config()
	snap.Groups["<Leader>g"] = whichkey.GroupSpec{ID: "mutated", Label: "+mutated"}
	*snap.DelayMS = 9999
	if rt.Delay() != 250*time.Millisecond {
		t.Fatalf("mutating Config() snapshot leaked into Runtime Delay(): %v", rt.Delay())
	}
	if got := rt.Config().Groups["<Leader>g"]; got.ID != "git" {
		t.Fatalf("mutating Config() snapshot leaked into Runtime Groups: %+v", got)
	}

	// ResetConfig restores canonical defaults.
	rt.ResetConfig()
	eng.ClearPending()
	_, _ = eng.Dispatch(t0, "<Space>")
	resetMap := hintsByKey(rt.PendingHints())
	if h := resetMap["g"]; h.GroupID != "diff" || h.Label != "+diff" {
		t.Fatalf("after ResetConfig, 'g' = %+v, want diff/+diff", h)
	}
	if h := resetMap["a"]; h.GroupID != "approval" || h.Label != "+approval" {
		t.Fatalf("after ResetConfig, 'a' = %+v, want approval/+approval", h)
	}
	if h := resetMap["s"]; h.GroupID != "" || h.Label != "+s" {
		t.Fatalf("after ResetConfig, 's' = %+v, want empty GroupID and +s", h)
	}
}

func TestCustomDescAndDualLeafGroup(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register("custom.toml_desc", "Registry Desc Ignored", nil)
	reg.Register("custom.toml_no_desc", "Registry Fallback Desc", nil)
	reg.Register("custom.plugin_desc", "Registry Plugin Fallback", nil)

	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)

	tomlDoc := []byte(`
[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>c"
action = "custom.toml_desc"
desc = "User Authored Label"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>n"
action = "custom.toml_no_desc"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>m"
action = "custom.toml_no_desc"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>mx"
action = "custom.toml_desc"
`)
	if diags, err := eng.LoadTOML(tomlDoc, nil); err != nil || len(diags) > 0 {
		t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
	}

	eng.SetPluginBindings([]vim.BindingRule{
		{
			Mode:        vim.ModeNormal,
			Context:     vim.CtxGlobal,
			Sequence:    "<Leader>u",
			ActionID:    "custom.plugin_desc",
			Description: "Plugin Custom Label",
		},
	})

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	_, _ = eng.Dispatch(t0, "<Space>")
	byKey := hintsByKey(rt.PendingHints())

	// Preset leaf: CustomDesc == false.
	if h, ok := byKey["h"]; !ok || h.IsGroup || h.CustomDesc || h.ActionID != vim.ActionPaneLeft {
		t.Fatalf("preset leaf 'h' = %+v (ok=%v), want ActionPaneLeft CustomDesc=false", h, ok)
	}
	// TOML leaf WITHOUT desc: CustomDesc == false, registry fallback label.
	if h, ok := byKey["n"]; !ok || h.CustomDesc || h.Label != "Registry Fallback Desc" {
		t.Fatalf("TOML leaf 'n' = %+v (ok=%v), want CustomDesc=false Label='Registry Fallback Desc'", h, ok)
	}
	// TOML leaf WITH desc: CustomDesc == true.
	if h, ok := byKey["c"]; !ok || !h.CustomDesc || h.Label != "User Authored Label" {
		t.Fatalf("TOML leaf 'c' = %+v (ok=%v), want CustomDesc=true Label='User Authored Label'", h, ok)
	}
	// User plugin leaf WITH Description: CustomDesc == true.
	if h, ok := byKey["u"]; !ok || !h.CustomDesc || h.Label != "Plugin Custom Label" {
		t.Fatalf("plugin leaf 'u' = %+v (ok=%v), want CustomDesc=true Label='Plugin Custom Label'", h, ok)
	}
	// Dual leaf + deeper group: IsGroup == true, ActionID kept, GroupID cleared.
	if h, ok := byKey["m"]; !ok || !h.IsGroup || h.ActionID != "custom.toml_no_desc" || h.GroupID != "" {
		t.Fatalf("dual leaf+group 'm' = %+v (ok=%v), want IsGroup=true ActionID='custom.toml_no_desc' GroupID=''", h, ok)
	}
}

func TestPrefixKeepAlivePastChordTimeoutAndDisableBehavior(t *testing.T) {
	reg := vim.NewActionRegistry()
	var approved, focusedRight bool
	reg.Register(vim.ActionApprovalOnce, "Approve once", func(map[string]string) error {
		approved = true
		return nil
	})
	reg.Register(vim.ActionPaneRight, "Focus right pane", func(map[string]string) error {
		focusedRight = true
		return nil
	})

	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)
	eng.SetContext(vim.CtxApproval)

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	later := t0.Add(1500 * time.Millisecond) // > 900ms chordTimeout

	// 1. Enabled: waiting 1.5s keeps <Space> alive and completes <Space>l.
	_, _ = eng.Dispatch(t0, "<Space>")
	if !rt.ShouldShow(later) {
		t.Fatal("expected which-key visible at +1.5s while reading hints")
	}
	act, handled := eng.Dispatch(later, "l")
	if !handled || act != vim.ActionPaneRight || !focusedRight {
		t.Fatalf("dispatch 'l' after 1.5s with keep-alive = (%q, %v, focusedRight=%v), want ActionPaneRight",
			act, handled, focusedRight)
	}

	// 2. Enabled: non-matching key 'y' after 1.5s aborts <Space> instead of triggering CtxApproval 'y'.
	_, _ = eng.Dispatch(t0, "<Space>")
	act, handled = eng.Dispatch(later, "y")
	if handled || act != "" || approved {
		t.Fatalf("non-matching 'y' after keep-alive = (%q, %v, approved=%v), must not trigger approval",
			act, handled, approved)
	}

	// 3. Disabled: which-key turns off keep-alive, so <Space> expires past chordTimeout
	//    and bare 'y' in CtxApproval triggers ActionApprovalOnce normally.
	rt.SetEnabled(false)
	if rt.Enabled() {
		t.Fatal("Enabled() = true after SetEnabled(false)")
	}
	_, _ = eng.Dispatch(t0, "<Space>")
	if rt.ShouldShow(later) || rt.PendingHints() != nil {
		t.Fatal("disabled runtime must return ShouldShow=false and PendingHints=nil")
	}
	act, handled = eng.Dispatch(later, "y")
	if !handled || act != vim.ActionApprovalOnce || !approved {
		t.Fatalf("dispatch 'y' after 1.5s with which-key disabled = (%q, %v, approved=%v), want ActionApprovalOnce",
			act, handled, approved)
	}
}

func TestModeTerminalSuppression(t *testing.T) {
	reg := vim.NewActionRegistry()
	eng := vim.NewEngine(reg)
	rt := whichkey.NewRuntime(eng)

	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	later := t0.Add(400 * time.Millisecond)

	eng.SetMode(vim.ModeTerminal)
	eng.SetContext(vim.CtxPTY)

	// <Esc> is a prefix of <Esc><Esc> in ModeTerminal.
	_, _ = eng.Dispatch(t0, "<Esc>")
	if eng.PendingSeq() != "<Esc>" {
		t.Fatalf("PendingSeq() = %q, want <Esc>", eng.PendingSeq())
	}
	if rt.ShouldShow(later) {
		t.Fatal("ShouldShow must be false in ModeTerminal for <Esc> prefix")
	}

	// <C-\> is a prefix of <C-\><C-n> in ModeTerminal.
	eng.ClearPending()
	_, _ = eng.Dispatch(t0, `<C-\>`)
	if eng.PendingSeq() != `<C-\>` {
		t.Fatalf("PendingSeq() = %q, want <C-\\>", eng.PendingSeq())
	}
	if rt.ShouldShow(later) {
		t.Fatal("ShouldShow must be false in ModeTerminal for <C-\\> prefix")
	}
}

func TestNilSafetyAndConcurrentConfigAccess(t *testing.T) {
	var nilRT *whichkey.Runtime
	if nilRT.Enabled() || nilRT.Delay() != whichkey.DefaultDelay || nilRT.ShouldShow(time.Now()) || nilRT.PendingHints() != nil {
		t.Fatal("nil *Runtime returned unexpected values")
	}
	nilRT.SetEnabled(true)
	nilRT.Configure(whichkey.Config{DelayMS: intPtr(100)})
	nilRT.ResetConfig()
	if cfg := nilRT.Config(); cfg.DelayMS == nil || *cfg.DelayMS != 250 || len(cfg.Groups) != 9 {
		t.Fatalf("nil *Runtime Config() = %+v, want DefaultConfig", cfg)
	}

	detached := whichkey.NewRuntime(nil)
	if !detached.Enabled() || detached.ShouldShow(time.Now()) || detached.PendingHints() != nil {
		t.Fatal("detached Runtime with nil engine should be enabled yet return no hints")
	}

	eng := vim.NewEngine(vim.NewActionRegistry())
	rt := whichkey.NewRuntime(eng)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				rt.Configure(whichkey.Config{
					DelayMS: intPtr(100 + (id+j)%50),
					Groups:  map[string]whichkey.GroupSpec{"<Leader>x": {ID: "x", Label: "+x"}},
				})
				_ = rt.Delay()
				_ = rt.Config()
				rt.SetEnabled(j%2 == 0)
				_ = rt.Enabled()
				if j%10 == 0 {
					rt.ResetConfig()
				}
			}
		}(i)
	}
	wg.Wait()
}

func hintsByKey(hints []whichkey.KeyHint) map[string]whichkey.KeyHint {
	m := make(map[string]whichkey.KeyHint, len(hints))
	for _, h := range hints {
		m[h.Key] = h
	}
	return m
}
