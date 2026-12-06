package flash

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/xinghe98/skein/internal/vim"
)

func boolPtr(v bool) *bool { return &v }

func TestConstantsAndDefaultConfig(t *testing.T) {
	if PluginID != "flash" {
		t.Fatalf("PluginID = %q, want %q", PluginID, "flash")
	}
	if ActionStart != vim.ActionFlashStart {
		t.Fatalf("ActionStart = %q, want %q", ActionStart, vim.ActionFlashStart)
	}

	cfg := DefaultConfig()
	if cfg.LabelsQwerty != DefaultLabelsQwerty {
		t.Fatalf("DefaultConfig().LabelsQwerty = %q, want %q", cfg.LabelsQwerty, DefaultLabelsQwerty)
	}
	if cfg.LabelsColemak != DefaultLabelsColemak {
		t.Fatalf("DefaultConfig().LabelsColemak = %q, want %q", cfg.LabelsColemak, DefaultLabelsColemak)
	}
	if cfg.SmartCase == nil || !*cfg.SmartCase {
		t.Fatalf("DefaultConfig().SmartCase = %v, want true", cfg.SmartCase)
	}

	// Mutating returned pointer must not affect subsequent DefaultConfig calls.
	*cfg.SmartCase = false
	fresh := DefaultConfig()
	if fresh.SmartCase == nil || !*fresh.SmartCase {
		t.Fatalf("subsequent DefaultConfig().SmartCase mutated: %v", fresh.SmartCase)
	}
}

func TestComputeTargetsEmptyInputs(t *testing.T) {
	sources := []Source{
		{ID: "s1", Text: "hello world"},
	}

	if got := ComputeTargets(sources, "", vim.PresetQwertyHJKL); got != nil {
		t.Fatalf("empty query = %+v, want nil", got)
	}
	if got := ComputeTargets(nil, "he", vim.PresetQwertyHJKL); got != nil {
		t.Fatalf("nil sources = %+v, want nil", got)
	}
	if got := ComputeTargets([]Source{}, "he", vim.PresetColemakNEUI); got != nil {
		t.Fatalf("empty sources = %+v, want nil", got)
	}
	if got := ComputeTargets([]Source{{ID: "empty", Text: ""}, {ID: "short", Text: "h"}}, "he", vim.PresetQwertyHJKL); got != nil {
		t.Fatalf("empty/short sources = %+v, want nil", got)
	}
	if got := ComputeTargets(sources, "zzz", vim.PresetQwertyHJKL); got != nil {
		t.Fatalf("non-matching query = %+v, want nil", got)
	}
}

func TestComputeTargetsSmartCaseAndDisabledSmartCase(t *testing.T) {
	sources := []Source{
		{ID: "s1", Text: "sha and shr and shx"},
		{ID: "s2", Text: "ShaUpper"},
	}

	// Smartcase lowercase "sh" -> case-insensitive (matches 4 occurrences).
	// Next chars after "sh" are 'a', 'r', 'x', 'a' -> skipped in Colemak ("arstdhneio...").
	lowerTargets := ComputeTargets(sources, "sh", vim.PresetColemakNEUI)
	if len(lowerTargets) != 4 {
		t.Fatalf("smartcase lowercase 'sh' count = %d, want 4 (%+v)", len(lowerTargets), lowerTargets)
	}
	wantColemakLabels := []string{"s", "t", "d", "h"}
	for i, tgt := range lowerTargets {
		if tgt.Label == "a" || tgt.Label == "r" || tgt.Label == "x" {
			t.Fatalf("target[%d] got forbidden continuation label %q", i, tgt.Label)
		}
		if tgt.Label != wantColemakLabels[i] {
			t.Fatalf("target[%d].Label = %q, want %q", i, tgt.Label, wantColemakLabels[i])
		}
	}

	// Smartcase uppercase "Sh" -> case-sensitive (matches only "ShaUpper" in s2).
	// Next char is 'a' -> QWERTY pool ("asdf...") skips 'a' and assigns 's'.
	upperTargets := ComputeTargets(sources, "Sh", vim.PresetQwertyHJKL)
	if len(upperTargets) != 1 {
		t.Fatalf("smartcase uppercase 'Sh' count = %d, want 1 (%+v)", len(upperTargets), upperTargets)
	}
	if upperTargets[0].SourceID != "s2" || upperTargets[0].ByteOffset != 0 || upperTargets[0].MatchLen != 2 {
		t.Fatalf("upperTargets[0] = %+v, want s2@0 len 2", upperTargets[0])
	}
	if upperTargets[0].Label != "s" {
		t.Fatalf("upperTargets[0].Label = %q, want %q", upperTargets[0].Label, "s")
	}

	// Zero-value Config{} defaults to SmartCase == true and built-in label pools.
	zeroCfgTargets := ComputeTargetsWithConfig(sources, "Sh", vim.PresetQwertyHJKL, Config{})
	if len(zeroCfgTargets) != 1 || zeroCfgTargets[0].Label != "s" {
		t.Fatalf("zero-value Config targets = %+v, want single match with label 's'", zeroCfgTargets)
	}

	// SmartCase = false forces case-insensitive matching even when query has uppercase runes.
	ciTargets := ComputeTargetsWithConfig(sources, "Sh", vim.PresetQwertyHJKL, Config{
		SmartCase: boolPtr(false),
	})
	if len(ciTargets) != 4 {
		t.Fatalf("SmartCase=false query 'Sh' count = %d, want 4 (%+v)", len(ciTargets), ciTargets)
	}
	// Continuation chars are 'a', 'r', 'x' -> QWERTY pool ("asdfghjkl...") skips 'a' and assigns s, d, f, g.
	wantQwertyLabels := []string{"s", "d", "f", "g"}
	for i, tgt := range ciTargets {
		if tgt.Label != wantQwertyLabels[i] {
			t.Fatalf("ciTargets[%d].Label = %q, want %q", i, tgt.Label, wantQwertyLabels[i])
		}
	}
}

func TestComputeTargetsContinuationInvariantAndNonOverlapping(t *testing.T) {
	// Uppercase continuation rune 'A' must forbid BOTH 'A' and 'a'.
	upperContSources := []Source{
		{ID: "u1", Text: "shA shB"},
	}
	targets := ComputeTargetsWithConfig(upperContSources, "sh", vim.PresetQwertyHJKL, Config{
		LabelsQwerty: "AaBbCcDd",
	})
	if len(targets) != 2 {
		t.Fatalf("len(targets) = %d, want 2", len(targets))
	}
	if targets[0].Label != "C" || targets[1].Label != "c" {
		t.Fatalf("labels = [%q, %q], want [\"C\", \"c\"] (both original and lowercase continuation excluded)",
			targets[0].Label, targets[1].Label)
	}

	// Non-overlapping matches on repeated pattern "aaaa" with query "aa".
	overlapSources := []Source{
		{ID: "ov", Text: "aaaa"},
	}
	ovTargets := ComputeTargets(overlapSources, "aa", vim.PresetQwertyHJKL)
	if len(ovTargets) != 2 {
		t.Fatalf("non-overlapping 'aa' in 'aaaa' count = %d, want 2 (%+v)", len(ovTargets), ovTargets)
	}
	if ovTargets[0].ByteOffset != 0 || ovTargets[0].MatchLen != 2 ||
		ovTargets[1].ByteOffset != 2 || ovTargets[1].MatchLen != 2 {
		t.Fatalf("unexpected offsets: %+v", ovTargets)
	}
	// Continuation after first match is 'a', so 'a' must be excluded from labels.
	if ovTargets[0].Label != "s" || ovTargets[1].Label != "d" {
		t.Fatalf("labels = [%q, %q], want [\"s\", \"d\"]", ovTargets[0].Label, ovTargets[1].Label)
	}

	// Multi-byte UTF-8 text: byte offsets and lengths must align with UTF-8 boundaries.
	utf8Sources := []Source{
		{ID: "zh", Text: "你好sh世界与SH测试"},
	}
	utf8Targets := ComputeTargets(utf8Sources, "sh", vim.PresetQwertyHJKL)
	if len(utf8Targets) != 2 {
		t.Fatalf("utf8 match count = %d, want 2", len(utf8Targets))
	}
	wantFirstOffset := len("你好")
	wantSecondOffset := len("你好sh世界与")
	if utf8Targets[0].ByteOffset != wantFirstOffset || utf8Targets[0].MatchLen != 2 {
		t.Fatalf("utf8Targets[0] = %+v, want ByteOffset=%d MatchLen=2", utf8Targets[0], wantFirstOffset)
	}
	if utf8Targets[1].ByteOffset != wantSecondOffset || utf8Targets[1].MatchLen != 2 {
		t.Fatalf("utf8Targets[1] = %+v, want ByteOffset=%d MatchLen=2", utf8Targets[1], wantSecondOffset)
	}

	// Custom pool exhaustion and duplicate rune deduplication.
	shortPoolSources := []Source{
		{ID: "p", Text: "xx1 xx2 xx3 xx4"},
	}
	shortTargets := ComputeTargetsWithConfig(shortPoolSources, "xx", vim.PresetQwertyHJKL, Config{
		LabelsQwerty: "qqww",
	})
	if len(shortTargets) != 4 {
		t.Fatalf("len(shortTargets) = %d, want 4", len(shortTargets))
	}
	if shortTargets[0].Label != "q" || shortTargets[1].Label != "w" ||
		shortTargets[2].Label != "" || shortTargets[3].Label != "" {
		t.Fatalf("short pool labels = %+v, want [q, w, \"\", \"\"]", shortTargets)
	}
}

func TestRuntimeConfigureAndResetConfig(t *testing.T) {
	eng := vim.NewEngine(nil)
	rt := NewRuntime(eng)

	if !rt.Enabled() {
		t.Fatal("NewRuntime should start enabled")
	}

	// Partial configure: only LabelsQwerty.
	rt.Configure(Config{LabelsQwerty: "zxcv"})
	got := rt.Config()
	if got.LabelsQwerty != "zxcv" {
		t.Fatalf("LabelsQwerty = %q, want %q", got.LabelsQwerty, "zxcv")
	}
	if got.LabelsColemak != DefaultLabelsColemak {
		t.Fatalf("LabelsColemak = %q, want %q", got.LabelsColemak, DefaultLabelsColemak)
	}
	if got.SmartCase == nil || !*got.SmartCase {
		t.Fatalf("SmartCase = %v, want true", got.SmartCase)
	}

	// Partial configure: only LabelsColemak and SmartCase=false.
	sc := false
	rt.Configure(Config{LabelsColemak: "plmk", SmartCase: &sc})
	// Mutating original pointer must not affect runtime.
	sc = true
	got = rt.Config()
	if got.LabelsQwerty != "zxcv" || got.LabelsColemak != "plmk" || got.SmartCase == nil || *got.SmartCase {
		t.Fatalf("after second Configure = %+v, want qwerty=zxcv colemak=plmk smartcase=false", got)
	}

	// Verify runtime uses custom pools and SmartCase=false during interactive session.
	sources := []Source{
		{ID: "a", Text: "FooBar"},
		{ID: "b", Text: "foobar"},
	}
	if !rt.Start(sources, nil) {
		t.Fatal("Start returned false")
	}
	_, active := rt.HandleKey("F")
	if !active {
		t.Fatal("expected active after 'F'")
	}
	targets := rt.Targets()
	if len(targets) != 2 {
		t.Fatalf("SmartCase=false 'F' targets = %d, want 2", len(targets))
	}
	if targets[0].Label != "z" || targets[1].Label != "x" {
		t.Fatalf("QWERTY custom pool labels = [%q, %q], want [\"z\", \"x\"]", targets[0].Label, targets[1].Label)
	}
	rt.Cancel()

	// Switch engine to Colemak preset and verify custom Colemak pool.
	eng.SetPreset(vim.PresetColemakNEUI)
	if !rt.Start(sources, nil) {
		t.Fatal("Start on Colemak returned false")
	}
	_, _ = rt.HandleKey("f")
	targets = rt.Targets()
	if len(targets) != 2 || targets[0].Label != "p" || targets[1].Label != "l" {
		t.Fatalf("Colemak custom pool targets = %+v, want labels [p, l]", targets)
	}
	rt.Cancel()

	// ResetConfig restores defaults.
	rt.ResetConfig()
	reset := rt.Config()
	if reset.LabelsQwerty != DefaultLabelsQwerty ||
		reset.LabelsColemak != DefaultLabelsColemak ||
		reset.SmartCase == nil || !*reset.SmartCase {
		t.Fatalf("after ResetConfig = %+v, want defaults", reset)
	}
}

func TestRuntimeInteractiveSessionLifecycle(t *testing.T) {
	sources := []Source{
		{ID: "s1", Text: "sha and shr and shx"},
		{ID: "s2", Text: "ShaUpper"},
	}

	eng := vim.NewEngine(nil)
	eng.SetPreset(vim.PresetColemakNEUI)
	rt := NewRuntime(eng)

	// HandleKey while inactive returns (nil, false).
	if hit, active := rt.HandleKey("s"); hit != nil || active {
		t.Fatalf("HandleKey while inactive = (%+v, %v), want (nil, false)", hit, active)
	}

	var jumpedTo *Target
	if ok := rt.Start(sources, func(tgt Target) {
		cp := tgt
		jumpedTo = &cp
	}); !ok {
		t.Fatal("Start returned false")
	}
	if !rt.Active() || eng.Mode() != vim.ModeOverlay || rt.Query() != "" || rt.Targets() != nil {
		t.Fatalf("after Start: active=%v mode=%s query=%q targets=%+v",
			rt.Active(), eng.Mode(), rt.Query(), rt.Targets())
	}

	// Empty chord keeps session active without mutating query.
	if hit, active := rt.HandleKey(""); hit != nil || !active || rt.Query() != "" {
		t.Fatalf("after empty chord: hit=%+v active=%v query=%q", hit, active, rt.Query())
	}

	// Non-printable special chord (e.g. <Enter>, <C-a>) is ignored while staying active.
	if hit, active := rt.HandleKey("<Enter>"); hit != nil || !active || rt.Query() != "" {
		t.Fatalf("after <Enter>: hit=%+v active=%v query=%q", hit, active, rt.Query())
	}
	if hit, active := rt.HandleKey("<C-a>"); hit != nil || !active || rt.Query() != "" {
		t.Fatalf("after <C-a>: hit=%+v active=%v query=%q", hit, active, rt.Query())
	}

	// Type "s", then "h" -> 4 targets with Colemak labels s, t, d, h ('a', 'r', 'x' excluded).
	_, active := rt.HandleKey("s")
	if !active || rt.Query() != "s" {
		t.Fatalf("after 's': active=%v query=%q", active, rt.Query())
	}
	_, active = rt.HandleKey("h")
	if !active || rt.Query() != "sh" || len(rt.Targets()) != 4 {
		t.Fatalf("after 'sh': active=%v query=%q targets=%d", active, rt.Query(), len(rt.Targets()))
	}

	// Typing continuation 'r' MUST refine query to "shr" instead of jumping.
	hit, active := rt.HandleKey("r")
	if hit != nil || !active || rt.Query() != "shr" || len(rt.Targets()) != 1 {
		t.Fatalf("after continuation 'r': hit=%+v active=%v query=%q targets=%d",
			hit, active, rt.Query(), len(rt.Targets()))
	}

	// <Backspace> (and lowercase <bs> alias) deletes last rune and restores "sh" with 4 targets.
	hit, active = rt.HandleKey("<bs>")
	if hit != nil || !active || rt.Query() != "sh" || len(rt.Targets()) != 4 {
		t.Fatalf("after <bs>: hit=%+v active=%v query=%q targets=%d",
			hit, active, rt.Query(), len(rt.Targets()))
	}

	// Defensive copy check on Targets().
	snap := rt.Targets()
	snap[0].Label = "MUTATED"
	if rt.Targets()[0].Label == "MUTATED" {
		t.Fatal("Targets() did not return a defensive copy")
	}

	// Pressing label "t" jumps to 2nd match ("shr" at ByteOffset=8 in s1),
	// cancels session, restores ModeNormal, and fires callback.
	hit, active = rt.HandleKey("t")
	if active || hit == nil || jumpedTo == nil {
		t.Fatalf("jump 't' = (hit=%+v, jumpedTo=%+v, active=%v)", hit, jumpedTo, active)
	}
	if hit.SourceID != "s1" || hit.ByteOffset != 8 || hit.MatchLen != 2 || hit.Label != "t" {
		t.Fatalf("unexpected hit target: %+v", *hit)
	}
	if *jumpedTo != *hit {
		t.Fatalf("callback received %+v, want %+v", *jumpedTo, *hit)
	}
	if rt.Active() || rt.Query() != "" || rt.Targets() != nil || eng.Mode() != vim.ModeNormal {
		t.Fatalf("post-jump state not clean: active=%v query=%q targets=%+v mode=%s",
			rt.Active(), rt.Query(), rt.Targets(), eng.Mode())
	}

	// Test <Space> appends " " to query and <Esc> (case-insensitive "<esc>") cancels back to ModeNormal.
	if !rt.Start(sources, nil) {
		t.Fatal("second Start returned false")
	}
	_, _ = rt.HandleKey("s")
	_, _ = rt.HandleKey("h")
	_, _ = rt.HandleKey("a")
	_, active = rt.HandleKey("<Space>")
	if !active || rt.Query() != "sha " || len(rt.Targets()) != 1 {
		t.Fatalf("after <Space>: active=%v query=%q targets=%+v", active, rt.Query(), rt.Targets())
	}
	hit, active = rt.HandleKey("<esc>")
	if hit != nil || active || rt.Active() || rt.Query() != "" || rt.Targets() != nil || eng.Mode() != vim.ModeNormal {
		t.Fatalf("after <esc>: hit=%+v active=%v rt.Active=%v query=%q mode=%s",
			hit, active, rt.Active(), rt.Query(), eng.Mode())
	}
}

func TestRuntimeUTF8BackspaceAndSpaceAndExternalModeChange(t *testing.T) {
	eng := vim.NewEngine(nil)
	rt := NewRuntime(eng)
	sources := []Source{{ID: "cjk", Text: "你好 世界"}}

	if !rt.Start(sources, nil) {
		t.Fatal("Start returned false")
	}
	_, _ = rt.HandleKey("你")
	_, _ = rt.HandleKey("好")
	if rt.Query() != "你好" || len(rt.Targets()) != 1 {
		t.Fatalf("after '你好': query=%q targets=%+v", rt.Query(), rt.Targets())
	}
	_, _ = rt.HandleKey("<Backspace>")
	if rt.Query() != "你" {
		t.Fatalf("after UTF-8 <Backspace>: query=%q, want %q", rt.Query(), "你")
	}
	_, _ = rt.HandleKey("<Backspace>")
	if rt.Query() != "" || rt.Targets() != nil {
		t.Fatalf("after second <Backspace>: query=%q targets=%+v", rt.Query(), rt.Targets())
	}
	// Backspace on empty query is a safe no-op.
	_, active := rt.HandleKey("<Backspace>")
	if !active || rt.Query() != "" {
		t.Fatalf("after empty <Backspace>: active=%v query=%q", active, rt.Query())
	}

	// If engine leaves ModeOverlay externally, HandleKey returns (nil, false).
	eng.SetMode(vim.ModeNormal)
	if hit, active := rt.HandleKey("你"); hit != nil || active {
		t.Fatalf("HandleKey after external mode exit = (%+v, %v), want (nil, false)", hit, active)
	}
	rt.Cancel()
	if rt.Active() {
		t.Fatal("expected inactive after Cancel")
	}
}

func TestRuntimeSetEnabledAndSetStateAndNilEngine(t *testing.T) {
	eng := vim.NewEngine(nil)
	rt := NewRuntime(eng)
	sources := []Source{{ID: "s1", Text: "alpha beta"}}

	// Disabling prevents Start and keeps engine in ModeNormal.
	rt.SetEnabled(false)
	if rt.Enabled() {
		t.Fatal("expected Enabled() == false")
	}
	if rt.Start(sources, nil) {
		t.Fatal("Start must return false when disabled")
	}
	if rt.Active() || eng.Mode() != vim.ModeNormal {
		t.Fatalf("disabled Start mutated state: active=%v mode=%s", rt.Active(), eng.Mode())
	}

	// Re-enabling allows Start.
	rt.SetEnabled(true)
	if !rt.Start(sources, nil) {
		t.Fatal("Start must succeed after SetEnabled(true)")
	}
	_, _ = rt.HandleKey("a")
	if !rt.Active() || eng.Mode() != vim.ModeOverlay || rt.Query() != "a" {
		t.Fatalf("unexpected active state: active=%v mode=%s query=%q", rt.Active(), eng.Mode(), rt.Query())
	}

	// Disabling while active cancels session and restores ModeNormal when engine is in ModeOverlay.
	rt.SetEnabled(false)
	if rt.Active() || rt.Query() != "" || rt.Targets() != nil || eng.Mode() != vim.ModeNormal {
		t.Fatalf("SetEnabled(false) while active: active=%v query=%q targets=%+v mode=%s",
			rt.Active(), rt.Query(), rt.Targets(), eng.Mode())
	}

	// Disabling while engine is in ModeOverlay for another reason (runtime inactive) must NOT clobber ModeOverlay.
	rt.SetEnabled(true)
	eng.SetMode(vim.ModeOverlay)
	rt.SetEnabled(false)
	if eng.Mode() != vim.ModeOverlay {
		t.Fatalf("SetEnabled(false) while inactive clobbered ModeOverlay: mode=%s", eng.Mode())
	}

	// Disabling while active when engine is in a non-overlay mode must cancel session without overwriting engine mode.
	rt.SetEnabled(true)
	if !rt.Start(sources, nil) {
		t.Fatal("Start returned false")
	}
	eng.SetMode(vim.ModeInsert)
	rt.SetEnabled(false)
	if rt.Active() || eng.Mode() != vim.ModeInsert {
		t.Fatalf("SetEnabled(false) in ModeInsert: active=%v mode=%s", rt.Active(), eng.Mode())
	}

	// SetState copies slice defensively.
	injected := []Target{{SourceID: "x", ByteOffset: 1, MatchLen: 2, Label: "j"}}
	rt.SetState("ab", injected)
	injected[0].Label = "Z"
	gotTargets := rt.Targets()
	if rt.Query() != "ab" || len(gotTargets) != 1 || gotTargets[0].Label != "j" {
		t.Fatalf("SetState defensive copy failed: query=%q targets=%+v", rt.Query(), gotTargets)
	}

	// Standalone headless Runtime with nil *vim.Engine.
	headless := NewRuntime(nil)
	var headlessHit *Target
	if !headless.Start(sources, func(tgt Target) {
		cp := tgt
		headlessHit = &cp
	}) {
		t.Fatal("headless Start returned false")
	}
	_, active := headless.HandleKey("b")
	if !active || headless.Query() != "b" || len(headless.Targets()) != 1 {
		t.Fatalf("headless after 'b': active=%v query=%q targets=%+v", active, headless.Query(), headless.Targets())
	}
	lbl := headless.Targets()[0].Label
	hit, active := headless.HandleKey(vim.KeyChord(lbl))
	if active || hit == nil || headlessHit == nil || hit.SourceID != "s1" {
		t.Fatalf("headless jump failed: hit=%+v headlessHit=%+v active=%v", hit, headlessHit, active)
	}
}

func TestRuntimeConcurrentAccessRaceSafe(t *testing.T) {
	rt := NewRuntime(nil)
	sources := []Source{{ID: "s1", Text: "alpha beta gamma"}}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if id%2 == 0 {
					rt.Configure(Config{LabelsQwerty: "asdfghjkl", SmartCase: boolPtr(j%2 == 0)})
					_ = rt.Config()
					_ = rt.Enabled()
				} else {
					_ = rt.Start(sources, nil)
					_, _ = rt.HandleKey("a")
					_ = rt.Query()
					_ = rt.Targets()
					rt.Cancel()
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestManifestAndLuaEntryFiles(t *testing.T) {
	var manifest struct {
		ID              string   `toml:"id"`
		Name            string   `toml:"name"`
		NameZH          string   `toml:"name_zh"`
		Version         string   `toml:"version"`
		Source          string   `toml:"source"`
		Description     string   `toml:"description"`
		DescriptionZH   string   `toml:"description_zh"`
		DefaultEnabled  bool     `toml:"default_enabled"`
		Entry           string   `toml:"entry"`
		ProvidesActions []string `toml:"provides_actions"`
	}

	rawTOML, err := os.ReadFile(filepath.Join("plugin.toml"))
	if err != nil {
		t.Fatalf("read plugin.toml: %v", err)
	}
	if _, err := toml.Decode(string(rawTOML), &manifest); err != nil {
		t.Fatalf("parse plugin.toml: %v", err)
	}
	if manifest.ID != PluginID || manifest.Entry != "init.lua" || !manifest.DefaultEnabled {
		t.Fatalf("unexpected manifest header: %+v", manifest)
	}
	if len(manifest.ProvidesActions) != 1 || manifest.ProvidesActions[0] != ActionStart {
		t.Fatalf("manifest.ProvidesActions = %+v, want [%q]", manifest.ProvidesActions, ActionStart)
	}

	rawLua, err := os.ReadFile(filepath.Join(manifest.Entry))
	if err != nil {
		t.Fatalf("read %s: %v", manifest.Entry, err)
	}
	luaSrc := string(rawLua)
	if !strings.Contains(luaSrc, "skein.flash.configure") || !strings.Contains(luaSrc, "nav.flash") {
		t.Fatalf("unexpected init.lua content:\n%s", luaSrc)
	}
}
