package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func locateTestRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	dir := wd
	for {
		if fileExists(filepath.Join(dir, "go.mod")) && fileExists(filepath.Join(dir, "design", "tokens.json")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate repo root from %s", wd)
		}
		dir = parent
	}
}

func TestDesignTokensSingleSourceValidity(t *testing.T) {
	root := locateTestRepoRoot(t)
	spec, err := loadAndValidateDesignTokens(filepath.Join(root, "design", "tokens.json"))
	if err != nil {
		t.Fatalf("loadAndValidateDesignTokens failed: %v", err)
	}

	if spec.SchemaVersion != 1 {
		t.Fatalf("schema_version = %d, want 1", spec.SchemaVersion)
	}

	// Verify spacing scale matches desktop tokens.go & mobile SkeinTokens.kt.
	wantSpacing := SpacingTokens{
		Hair: 2, S1: 4, Tight: 6, S2: 8, Snug: 10, S3: 12, S4: 16, S5: 24, S6: 32,
	}
	if spec.Spacing != wantSpacing {
		t.Fatalf("spacing = %+v, want %+v", spec.Spacing, wantSpacing)
	}
	wantRadius := RadiusTokens{
		SM: 4, MD: 6, LG: 8, XL: 12, Card: 14, Composer: 16, Pill: 999,
	}
	if spec.Radius != wantRadius {
		t.Fatalf("radius = %+v, want %+v", spec.Radius, wantRadius)
	}
	wantStroke := StrokeTokens{
		GlyphDark: 1.17, GlyphLight: 1.45, BorderResting: 1.0, BorderActiveDark: 1.5, BorderActiveLight: 2.0,
	}
	if spec.Stroke != wantStroke {
		t.Fatalf("stroke = %+v, want %+v", spec.Stroke, wantStroke)
	}
	wantOptical := OpticalTokens{
		MutedAlphaDark: 0.66, MutedAlphaLight: 0.68, ControlTrayStepInset: 24, ControlTrayMinWidth: 240, WCAGAAMinContrast: 4.5,
		SurfacePressedInkMix: 0.08,
	}
	if spec.Optical != wantOptical {
		t.Fatalf("optical = %+v, want %+v", spec.Optical, wantOptical)
	}
	wantQR := QRTokens{
		Foreground: "#111318", Background: "#FFFFFF", QuietZoneModules: 4,
	}
	if spec.QR != wantQR {
		t.Fatalf("qr = %+v, want %+v", spec.QR, wantQR)
	}
	wantButtons := ButtonTokens{
		DarkPrimaryBg:             "#E8E8EA",
		DarkPrimaryHoverBg:        "#FFFFFF",
		DarkPrimaryActiveBg:       "#D4D4D8",
		DarkPrimaryText:           "#09090B",
		DarkSecondaryTint:         "#FFFFFF",
		DarkSecondaryAlpha:        0.08,
		DarkSecondaryHoverAlpha:   0.12,
		DarkSecondaryActiveAlpha:  0.16,
		LightPrimaryBg:            "#18181B",
		LightPrimaryHoverBg:       "#27272A",
		LightPrimaryActiveBg:      "#09090B",
		LightPrimaryText:          "#FFFFFF",
		LightSecondaryTint:        "#18181B",
		LightSecondaryAlpha:       0.05,
		LightSecondaryHoverAlpha:  0.08,
		LightSecondaryActiveAlpha: 0.11,
	}
	if spec.Buttons != wantButtons {
		t.Fatalf("buttons = %+v, want %+v", spec.Buttons, wantButtons)
	}
	wantTypography := TypographyTokens{
		UIFontFamily:     "Geist",
		UIFontAsset:      "design/fonts/ttf/GeistVF.ttf",
		VFWeightRegular:  400,
		VFWeightMedium:   500,
		VFWeightSemibold: 600,
		VFWeightBold:     700,
	}
	if spec.Typography != wantTypography {
		t.Fatalf("typography = %+v, want %+v", spec.Typography, wantTypography)
	}
	if spec.Motion.MicroMs != 110 || spec.Motion.FastMs != 150 || spec.Motion.ContentMs != 140 || spec.Motion.ModalMs != 180 ||
		spec.Motion.ExitFastMs != 100 || spec.Motion.ExitModalMs != 125 ||
		spec.Motion.RouteEnterMs != 200 || spec.Motion.RouteExitMs != 145 ||
		spec.Motion.TabEnterMs != 160 || spec.Motion.TabExitMs != 115 ||
		spec.Motion.ToastEnterMs != 190 || spec.Motion.ToastExitMs != 135 ||
		spec.Motion.ShuttleSweepMs != 340 || spec.Motion.StaggerStepMs != 24 || spec.Motion.StaggerMaxItems != 8 ||
		spec.Motion.SpringBounce != 0 || spec.Motion.SpringDampingTaut != 0.98 {
		t.Fatalf("unexpected motion tokens: %+v", spec.Motion)
	}
	if len(spec.Motion.EaseOutExpo) != 4 || spec.Motion.EaseOutExpo[0] != 0.16 || spec.Motion.EaseOutExpo[1] != 1 {
		t.Fatalf("unexpected motion.ease_out_expo: %+v", spec.Motion.EaseOutExpo)
	}
	wantLayout := LayoutTokens{
		ProseMaxWidth:            820,
		ComposerMaxWidth:         780,
		MobileComposerPillHeight: 48,
	}
	if spec.Layout != wantLayout {
		t.Fatalf("layout = %+v, want %+v", spec.Layout, wantLayout)
	}
	wantInteraction := InteractionTokens{
		HoverEnterDelayMs: 400,
		HoverLeaveDelayMs: 500,
	}
	if spec.Interaction != wantInteraction {
		t.Fatalf("interaction = %+v, want %+v", spec.Interaction, wantInteraction)
	}

	// Verify 6 themes in exact BuiltinThemes() order.
	wantThemes := []struct {
		id   string
		name string
		dark bool
	}{
		{"skein_dark", "Skein Dark", true},
		{"everforest", "Everforest", true},
		{"gruvbox", "Gruvbox", true},
		{"skein_light", "Skein Light", false},
		{"dusk_dark", "Dusk Dark", true},
		{"dusk_light", "Dusk Light", false},
	}
	if len(spec.Themes) != len(wantThemes) {
		t.Fatalf("themes len = %d, want %d", len(spec.Themes), len(wantThemes))
	}
	for i, wt := range wantThemes {
		got := spec.Themes[i]
		if got.ID != wt.id || got.Name != wt.name || got.Dark != wt.dark {
			t.Errorf("themes[%d] = (%q, %q, dark=%t), want (%q, %q, dark=%t)",
				i, got.ID, got.Name, got.Dark, wt.id, wt.name, wt.dark)
		}
	}

	// Verify invalid color format is rejected.
	badDir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(root, "design", "tokens.json"))
	if err != nil {
		t.Fatalf("read tokens.json: %v", err)
	}
	if !bytes.Contains(raw, []byte("#161618")) {
		t.Fatal("tokens.json fixture no longer contains #161618; update the corruption needle")
	}
	corrupted := bytes.Replace(raw, []byte("#161618"), []byte("#ZZZZZZ"), 1)
	badPath := filepath.Join(badDir, "tokens.json")
	if err := os.WriteFile(badPath, corrupted, 0o600); err != nil {
		t.Fatalf("write bad tokens.json: %v", err)
	}
	if _, err := loadAndValidateDesignTokens(badPath); err == nil {
		t.Fatal("expected loadAndValidateDesignTokens to reject invalid hex #ZZZZZZ")
	}

	// Verify bouncy spring overshoot is rejected by motion validation.
	bouncy := bytes.Replace(raw, []byte(`"spring_bounce": 0.0`), []byte(`"spring_bounce": 0.25`), 1)
	if bytes.Equal(bouncy, raw) {
		t.Fatal("tokens.json fixture no longer contains spring_bounce: 0.0")
	}
	bouncyPath := filepath.Join(badDir, "tokens-bouncy.json")
	if err := os.WriteFile(bouncyPath, bouncy, 0o600); err != nil {
		t.Fatalf("write bouncy tokens.json: %v", err)
	}
	if _, err := loadAndValidateDesignTokens(bouncyPath); err == nil {
		t.Fatal("expected loadAndValidateDesignTokens to reject non-zero motion.spring_bounce")
	}

	// Verify layout validation rejects prose_max_width <= composer_max_width, composer_max_width < 480,
	// and mobile_composer_pill_height out of [44, 64].
	layoutCases := []struct {
		name string
		old  string
		rep  string
	}{
		{"prose_eq_composer", `"prose_max_width": 820`, `"prose_max_width": 780`},
		{"prose_lt_composer", `"prose_max_width": 820`, `"prose_max_width": 700`},
		{"composer_too_narrow", `"composer_max_width": 780`, `"composer_max_width": 440`},
		{"pill_too_short", `"mobile_composer_pill_height": 48`, `"mobile_composer_pill_height": 40`},
		{"pill_too_tall", `"mobile_composer_pill_height": 48`, `"mobile_composer_pill_height": 72`},
	}
	for _, tc := range layoutCases {
		mutated := bytes.Replace(raw, []byte(tc.old), []byte(tc.rep), 1)
		if bytes.Equal(mutated, raw) {
			t.Fatalf("tokens.json fixture no longer contains %s", tc.old)
		}
		p := filepath.Join(badDir, "tokens-layout-"+tc.name+".json")
		if err := os.WriteFile(p, mutated, 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		if _, err := loadAndValidateDesignTokens(p); err == nil {
			t.Fatalf("expected loadAndValidateDesignTokens to reject layout case %q", tc.name)
		}
	}

	// Verify interaction validation rejects hover_leave_delay_ms < hover_enter_delay_ms,
	// hover_enter_delay_ms <= 0, and hover_leave_delay_ms > 1500.
	interactionCases := []struct {
		name string
		old  string
		rep  string
	}{
		{"leave_lt_enter", `"hover_leave_delay_ms": 500`, `"hover_leave_delay_ms": 300`},
		{"enter_zero", `"hover_enter_delay_ms": 400`, `"hover_enter_delay_ms": 0`},
		{"leave_too_long", `"hover_leave_delay_ms": 500`, `"hover_leave_delay_ms": 2000`},
	}
	for _, tc := range interactionCases {
		mutated := bytes.Replace(raw, []byte(tc.old), []byte(tc.rep), 1)
		if bytes.Equal(mutated, raw) {
			t.Fatalf("tokens.json fixture no longer contains %s", tc.old)
		}
		p := filepath.Join(badDir, "tokens-interaction-"+tc.name+".json")
		if err := os.WriteFile(p, mutated, 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		if _, err := loadAndValidateDesignTokens(p); err == nil {
			t.Fatalf("expected loadAndValidateDesignTokens to reject interaction case %q", tc.name)
		}
	}
}

type androidResourcesXML struct {
	Strings []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:",chardata"`
	} `xml:"string"`
}

func TestGeneratedMobileLocalesParityAndSafety(t *testing.T) {
	root := locateTestRepoRoot(t)
	enPath := filepath.Join(root, "locales", "mobile", "en-US.json")
	zhPath := filepath.Join(root, "locales", "mobile", "zh-CN.json")

	enMap, zhMap, keys, err := loadAndValidateMobileLocales(enPath, zhPath)
	if err != nil {
		t.Fatalf("loadAndValidateMobileLocales failed: %v", err)
	}
	if len(keys) < 495 {
		t.Fatalf("expected >= 495 mobile locale keys, got %d", len(keys))
	}
	if len(enMap) != len(zhMap) {
		t.Fatalf("en-US (%d) and zh-CN (%d) key counts differ", len(enMap), len(zhMap))
	}

	// When legacy apps/android XML files are still present, assert 100% lossless migration;
	// after retiring apps/android into apps/mobile (KMP), locales/mobile/*.json is the sole truth.
	xmlPairs := []struct {
		xmlRel string
		target map[string]string
		label  string
	}{
		{"apps/android/app/src/main/res/values/strings.xml", enMap, "en-US"},
		{"apps/android/app/src/main/res/values-zh-rCN/strings.xml", zhMap, "zh-CN"},
	}
	for _, xp := range xmlPairs {
		xmlPath := filepath.Join(root, filepath.FromSlash(xp.xmlRel))
		if !fileExists(xmlPath) {
			continue
		}
		rawXML, readErr := os.ReadFile(xmlPath)
		if readErr != nil {
			t.Fatalf("read %s: %v", xp.xmlRel, readErr)
		}
		var doc androidResourcesXML
		if xmlErr := xml.Unmarshal(rawXML, &doc); xmlErr != nil {
			t.Fatalf("unmarshal %s: %v", xp.xmlRel, xmlErr)
		}
		if len(doc.Strings) != 485 {
			t.Fatalf("%s string count = %d, want 485", xp.xmlRel, len(doc.Strings))
		}
		for _, entry := range doc.Strings {
			got, ok := xp.target[entry.Name]
			if !ok {
				t.Errorf("%s JSON missing Android XML key %q", xp.label, entry.Name)
				continue
			}
			if got != entry.Value {
				t.Errorf("%s JSON[%q] = %q, want XML value %q", xp.label, entry.Name, got, entry.Value)
			}
		}
	}

	// Verify required Live Activity, navigation, and platform keys exist in both catalogs.
	requiredMobileKeys := []string{
		"live_activity_title",
		"live_activity_running",
		"live_activity_waiting_approval",
		"live_activity_plan_progress",
		"live_activity_open_app",
		"nav_usage",
		"approvals_action_open_cd",
		"model_switching_status",
		"platform_camera_ios_hint",
		"platform_camera_ios_denied",
		"approval_peek_title",
		"approval_peek_counter",
		"approval_peek_next",
		"approval_peek_prev",
		"approval_peek_defer",
		"approval_peek_open_session",
		"approval_peek_all_handled",
		"approval_peek_badge_cd",
		"approval_peek_other_session",
		"approval_details_show",
		"approval_details_hide",
		"elapsed_under_minute",
		"elapsed_seconds",
		"elapsed_minutes",
		"elapsed_hours",
		"elapsed_days",
		"approval_decision_allowed_once",
		"approval_decision_allowed_session",
		"approval_decision_denied",
		"tool_access_read",
		"tool_access_write",
		"tool_access_execute",
		"approval_waiting_elapsed",
		"notify_chatty_title",
		"notify_chatty_body",
		"notify_chatty_mute_action",
		"timeline_jump_latest",
		"timeline_jump_latest_cd",
		"composer_pill_reply_placeholder",
		"composer_pill_ask_placeholder",
		"composer_pill_running_hint",
		"settings_notif_auto_summon_peek",
		"settings_notif_auto_summon_peek_desc",
		"settings_notif_quiet_when_viewing",
		"settings_notif_quiet_when_viewing_desc",
		"settings_notif_waiting_escalation",
		"settings_notif_waiting_escalation_desc",
		"settings_notif_chatty_mute_suggestion",
		"settings_notif_chatty_mute_suggestion_desc",
	}
	for _, k := range requiredMobileKeys {
		if strings.TrimSpace(enMap[k]) == "" || strings.TrimSpace(zhMap[k]) == "" {
			t.Errorf("missing or empty required mobile key %q", k)
		}
	}

	// Verify telemetry marketing copy & placeholder mismatch gates fail cleanly.
	tmp := t.TempDir()
	cases := []struct {
		name string
		en   string
		zh   string
	}{
		{
			name: "zero_telemetry_en",
			en:   `{"k":"Zero telemetry relay"}`,
			zh:   `{"k":"端到端加密中继"}`,
		},
		{
			name: "zero_telemetry_zh",
			en:   `{"k":"Encrypted relay"}`,
			zh:   `{"k":"零遥测加密中继"}`,
		},
		{
			name: "no_telemetry_en",
			en:   `{"k":"No telemetry ever"}`,
			zh:   `{"k":"绝不上报"}`,
		},
		{
			name: "wu_yaoce_zh",
			en:   `{"k":"Private client"}`,
			zh:   `{"k":"完全无遥测客户端"}`,
		},
		{
			name: "placeholder_mismatch",
			en:   `{"k":"Syncing %1$d / %2$d"}`,
			zh:   `{"k":"正在同步 %1$d"}`,
		},
		{
			name: "empty_value",
			en:   `{"k":"   "}`,
			zh:   `{"k":"有内容"}`,
		},
		{
			name: "missing_zh_key",
			en:   `{"a":"One","b":"Two"}`,
			zh:   `{"a":"一"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep := filepath.Join(tmp, tc.name+"_en.json")
			zp := filepath.Join(tmp, tc.name+"_zh.json")
			if err := os.WriteFile(ep, []byte(tc.en), 0o600); err != nil {
				t.Fatalf("write en: %v", err)
			}
			if err := os.WriteFile(zp, []byte(tc.zh), 0o600); err != nil {
				t.Fatalf("write zh: %v", err)
			}
			if _, _, _, err := loadAndValidateMobileLocales(ep, zp); err == nil {
				t.Fatalf("expected validation failure for case %q", tc.name)
			}
		})
	}
}

func TestGeneratedMobileContractExtraction(t *testing.T) {
	root := locateTestRepoRoot(t)
	contract, err := parseMobileContract(filepath.Join(root, "pkg", "mobile"))
	if err != nil {
		t.Fatalf("parseMobileContract failed: %v", err)
	}

	if contract.PackageName != "mobile" {
		t.Fatalf("package_name = %q, want %q", contract.PackageName, "mobile")
	}

	ifaceByName := make(map[string]ContractInterface, len(contract.Interfaces))
	for _, ci := range contract.Interfaces {
		ifaceByName[ci.Name] = ci
	}
	for _, wantIface := range []string{
		"EventListener",
		"PhaseEventListener",
		"TokenListener",
		"SyncProgressListener",
		"SnapshotListener",
		"PTYListener",
	} {
		if _, ok := ifaceByName[wantIface]; !ok {
			t.Errorf("missing expected callback interface %q in mobile contract", wantIface)
		}
	}

	// Verify gomobile type mappings on PTYListener.OnPTYOutput([]byte -> ByteArray?).
	ptyIface := ifaceByName["PTYListener"]
	foundOnPTYOutput := false
	for _, m := range ptyIface.Methods {
		if m.GoName == "OnPTYOutput" {
			foundOnPTYOutput = true
			if m.KotlinName != "onPTYOutput" {
				t.Errorf("OnPTYOutput kotlin_name = %q, want onPTYOutput", m.KotlinName)
			}
			if len(m.Params) != 2 || m.Params[1].GoType != "[]byte" || m.Params[1].KotlinType != "ByteArray?" {
				t.Errorf("OnPTYOutput params = %+v, want (ptyID:String, data:ByteArray?)", m.Params)
			}
		}
	}
	if !foundOnPTYOutput {
		t.Errorf("PTYListener missing OnPTYOutput method")
	}

	// Verify sorted Bridge methods and gomobile Java/Kotlin mappings.
	if len(contract.BridgeMethods) < 60 {
		t.Fatalf("expected >= 60 exported *Bridge methods, got %d", len(contract.BridgeMethods))
	}
	methodByName := make(map[string]ContractMethod, len(contract.BridgeMethods))
	for i, m := range contract.BridgeMethods {
		if i > 0 && contract.BridgeMethods[i-1].GoName >= m.GoName {
			t.Errorf("bridge_methods not strictly sorted at %d: %q >= %q", i, contract.BridgeMethods[i-1].GoName, m.GoName)
		}
		methodByName[m.GoName] = m
	}

	if m, ok := methodByName["ResizePTY"]; !ok {
		t.Errorf("missing Bridge.ResizePTY")
	} else {
		if m.KotlinName != "resizePTY" || !m.Throws || m.KotlinReturn != "Unit" {
			t.Errorf("ResizePTY unexpected signature: %+v", m)
		}
		if len(m.Params) != 3 || m.Params[1].GoType != "int" || m.Params[1].KotlinType != "Long" || m.Params[2].KotlinType != "Long" {
			t.Errorf("ResizePTY params = %+v, want (ptyID:String, cols:Long, rows:Long)", m.Params)
		}
	}

	if m, ok := methodByName["DismissOptimistic"]; !ok {
		t.Errorf("missing Bridge.DismissOptimistic")
	} else if m.KotlinReturn != "Boolean" || m.Throws {
		t.Errorf("DismissOptimistic unexpected return/throws: %+v", m)
	}
}

func TestGeneratedOutputsIdempotentAndCheckDetectsDrift(t *testing.T) {
	root := locateTestRepoRoot(t)

	// 1. Live workspace must already pass --check cleanly.
	var liveOut, liveErr bytes.Buffer
	if err := Run(root, true, &liveOut, &liveErr); err != nil {
		t.Fatalf("workspace --check failed: %v\nstderr:\n%s", err, liveErr.String())
	}

	// 2. Copy single-source inputs into isolated temp workspace.
	tmp := t.TempDir()
	copyFile := func(rel string) {
		t.Helper()
		src := filepath.Join(root, filepath.FromSlash(rel))
		dst := filepath.Join(tmp, filepath.FromSlash(rel))
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	copyFile("design/tokens.json")
	copyFile("locales/mobile/en-US.json")
	copyFile("locales/mobile/zh-CN.json")
	fontDst := filepath.Join(tmp, "design", "fonts", "ttf", "GeistVF.ttf")
	if err := os.MkdirAll(filepath.Dir(fontDst), 0o755); err != nil {
		t.Fatalf("mkdir font dir: %v", err)
	}
	if err := os.WriteFile(fontDst, []byte{0x00, 0x01, 0x00, 0x00}, 0o600); err != nil {
		t.Fatalf("write stub font asset: %v", err)
	}

	mobileEntries, err := os.ReadDir(filepath.Join(root, "pkg", "mobile"))
	if err != nil {
		t.Fatalf("readdir pkg/mobile: %v", err)
	}
	for _, ent := range mobileEntries {
		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".go") && !strings.HasSuffix(ent.Name(), "_test.go") {
			copyFile("pkg/mobile/" + ent.Name())
		}
	}

	// 3. First --write run.
	var out1, err1 bytes.Buffer
	if err := Run(tmp, false, &out1, &err1); err != nil {
		t.Fatalf("first --write failed: %v", err)
	}

	firstGen, err := GenerateAll(tmp)
	if err != nil {
		t.Fatalf("GenerateAll after first write: %v", err)
	}
	if len(firstGen) != 6 {
		t.Fatalf("expected 6 generated files, got %d", len(firstGen))
	}

	// 4. Second --write run must be byte-for-byte idempotent.
	var out2, err2 bytes.Buffer
	if err := Run(tmp, false, &out2, &err2); err != nil {
		t.Fatalf("second --write failed: %v", err)
	}
	for _, f := range firstGen {
		diskBytes, readErr := os.ReadFile(filepath.Join(tmp, filepath.FromSlash(f.RelPath)))
		if readErr != nil {
			t.Fatalf("read %s after second write: %v", f.RelPath, readErr)
		}
		if !bytes.Equal(diskBytes, f.Content) {
			t.Fatalf("non-idempotent output for %s", f.RelPath)
		}
	}

	// 5. --check passes on clean temp workspace.
	var chkOut, chkErr bytes.Buffer
	if err := Run(tmp, true, &chkOut, &chkErr); err != nil {
		t.Fatalf("clean --check failed: %v", err)
	}

	// 6. --check detects single-byte drift on every generated file.
	for _, f := range firstGen {
		targetPath := filepath.Join(tmp, filepath.FromSlash(f.RelPath))
		mutated := append([]byte(nil), f.Content...)
		mutated = append(mutated, '\n')
		if err := os.WriteFile(targetPath, mutated, 0o600); err != nil {
			t.Fatalf("mutate %s: %v", f.RelPath, err)
		}

		var dOut, dErr bytes.Buffer
		err := Run(tmp, true, &dOut, &dErr)
		if err == nil {
			t.Fatalf("--check failed to detect drift in %s", f.RelPath)
		}
		if !strings.Contains(dErr.String(), "DRIFT "+f.RelPath) {
			t.Fatalf("expected stderr to contain %q, got %q", "DRIFT "+f.RelPath, dErr.String())
		}

		// Restore file for next check.
		if err := os.WriteFile(targetPath, f.Content, 0o600); err != nil {
			t.Fatalf("restore %s: %v", f.RelPath, err)
		}
	}

	// 7. --check detects missing file.
	missingTarget := firstGen[0]
	if err := os.Remove(filepath.Join(tmp, filepath.FromSlash(missingTarget.RelPath))); err != nil {
		t.Fatalf("remove %s: %v", missingTarget.RelPath, err)
	}
	var mOut, mErr bytes.Buffer
	if err := Run(tmp, true, &mOut, &mErr); err == nil {
		t.Fatalf("--check failed to detect missing %s", missingTarget.RelPath)
	} else if !strings.Contains(mErr.String(), "MISSING "+missingTarget.RelPath) {
		t.Fatalf("expected stderr to contain %q, got %q", "MISSING "+missingTarget.RelPath, mErr.String())
	}
}

func TestGeneratedArtifactsFormatAndContracts(t *testing.T) {
	root := locateTestRepoRoot(t)
	files, err := GenerateAll(root)
	if err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}

	byRel := make(map[string][]byte, len(files))
	for _, f := range files {
		if bytes.Contains(f.Content, []byte("\r\n")) {
			t.Errorf("%s contains CRLF line endings; expected LF only", f.RelPath)
		}
		if len(f.Content) == 0 || f.Content[len(f.Content)-1] != '\n' {
			t.Errorf("%s must end with trailing LF newline", f.RelPath)
		}
		byRel[f.RelPath] = f.Content
	}

	// 1. Validate apps/desktop/internal/gui/tokens_gen.go AST & zero ui import (preserves design lint).
	goSrc := byRel["apps/desktop/internal/gui/tokens_gen.go"]
	if !strings.HasPrefix(string(goSrc), generatedBanner) {
		t.Errorf("tokens_gen.go missing generated banner")
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "tokens_gen.go", goSrc, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse tokens_gen.go: %v", err)
	}
	if parsed.Name.Name != "gui" {
		t.Errorf("tokens_gen.go package = %q, want gui", parsed.Name.Name)
	}
	for _, imp := range parsed.Imports {
		if strings.Contains(imp.Path.Value, "github.com/egoist/mygo") {
			t.Errorf("tokens_gen.go must not import mygo/ui (found %s)", imp.Path.Value)
		}
	}
	declaredTypes := map[string]bool{}
	declaredFuncs := map[string]bool{}
	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok {
					declaredTypes[ts.Name.Name] = true
				}
			}
		case *ast.FuncDecl:
			declaredFuncs[d.Name.Name] = true
		}
	}
	for _, wantType := range []string{"GeneratedDesignSpec", "GeneratedTokenMetrics", "GeneratedMotionMetrics", "GeneratedLayoutMetrics", "GeneratedInteractionMetrics", "GeneratedThemePalette"} {
		if !declaredTypes[wantType] {
			t.Errorf("tokens_gen.go missing type %s", wantType)
		}
	}
	for _, wantFunc := range []string{"GeneratedDesign", "GeneratedMetrics", "GeneratedOrderedThemes", "GeneratedThemePalettes"} {
		if !declaredFuncs[wantFunc] {
			t.Errorf("tokens_gen.go missing func %s", wantFunc)
		}
	}

	// 2. Validate protocol/mobile_contract_gen.json decodes cleanly.
	var contract MobileContract
	if err := json.Unmarshal(byRel["protocol/mobile_contract_gen.json"], &contract); err != nil {
		t.Fatalf("unmarshal mobile_contract_gen.json: %v", err)
	}
	if len(contract.Interfaces) < 6 || len(contract.BridgeMethods) < 60 {
		t.Errorf("unexpected contract size: interfaces=%d methods=%d", len(contract.Interfaces), len(contract.BridgeMethods))
	}

	// 3. Validate SkeinTokensGen.kt.
	ktTokens := string(byRel["apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/theme/SkeinTokensGen.kt"])
	for _, needle := range []string{
		generatedBanner,
		"package io.github.xinghe98.skein.ui.theme",
		"data class GeneratedThemePalette(",
		"object SkeinGeneratedTokens",
		"val orderedThemeIds: List<String>",
		"val palettesById: Map<String, GeneratedThemePalette>",
		"val colleague1: Color,",
		"val colleague4: Color,",
		"Color(0xFF161618)",
		"Color(0xFF18181B)",
		"const val MotionMicroMs: Int = 110",
		"const val MotionEaseOutExpoX1: Float = 0.16f",
		"const val MotionSpringDampingTaut: Float = 0.98f",
		"val ProseMaxWidth: Dp = 820.dp",
		"val ComposerMaxWidth: Dp = 780.dp",
		"val MobileComposerPillHeight: Dp = 48.dp",
		"const val HoverEnterDelayMs: Int = 400",
		"const val HoverLeaveDelayMs: Int = 500",
	} {
		if !strings.Contains(ktTokens, needle) {
			t.Errorf("SkeinTokensGen.kt missing expected token %q", needle)
		}
	}

	// 4. Validate SkeinStringsGen.kt (pure KMP, zero JVM String.format, escaped $ in templates).
	ktStrings := string(byRel["apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/i18n/SkeinStringsGen.kt"])
	for _, needle := range []string{
		generatedBanner,
		"package io.github.xinghe98.skein.i18n",
		"enum class SkeinStringKey(",
		"object SkeinStr",
		`const val nav_hosts: String = "nav_hosts"`,
		`const val live_activity_title: String = "live_activity_title"`,
		"object SkeinStringCatalog",
		"val enUs: Map<String, String>",
		"val zhCn: Map<String, String>",
		"fun resolve(localeTag: String, key: String, vararg args: Any): String",
		"fun formatTemplate(template: String, vararg args: Any): String",
		`put("sync_progress_label", "Syncing %1\$d%%")`,
	} {
		if !strings.Contains(ktStrings, needle) {
			t.Errorf("SkeinStringsGen.kt missing expected snippet %q", needle)
		}
	}
	if strings.Contains(ktStrings, "String.format") {
		t.Errorf("SkeinStringsGen.kt must not depend on JVM String.format")
	}

	// 5. Validate SkeinWidgetColorsGen.swift.
	swiftColors := string(byRel["apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinWidgetColorsGen.swift"])
	for _, needle := range []string{
		generatedBanner,
		"import SwiftUI",
		"public struct SkeinWidgetPalette: Sendable, Equatable",
		"public let colleague1: Color",
		"public let colleague4: Color",
		"public let hexByRole: [String: String]",
		"hexByRole: [String: String] = [:]",
		`"background": "#161618"`,
		`"colleague_4": "#7E4416"`,
		"fileprivate static func srgb(_ rgb: UInt32) -> Color",
		"public static let skeinDark = SkeinWidgetPalette(",
		"public static let everforest = SkeinWidgetPalette(",
		"public static let gruvbox = SkeinWidgetPalette(",
		"public static let skeinLight = SkeinWidgetPalette(",
		"public static let duskDark = SkeinWidgetPalette(",
		"public static let duskLight = SkeinWidgetPalette(",
		"public static func forThemeId(_ id: String) -> SkeinWidgetPalette",
		"public static let secondaryBtnDarkTint: Color = SkeinWidgetPalette.srgb(0xFFFFFF)",
		"public static let secondaryBtnDarkAlpha: Double = 0.08",
		"public static let secondaryBtnDarkHoverAlpha: Double = 0.12",
		"public static let secondaryBtnDarkActiveAlpha: Double = 0.16",
		"public static let secondaryBtnLightTint: Color = SkeinWidgetPalette.srgb(0x18181B)",
		"public static let secondaryBtnLightAlpha: Double = 0.05",
		"public static let secondaryBtnLightHoverAlpha: Double = 0.08",
		"public static let secondaryBtnLightActiveAlpha: Double = 0.11",
		"public static let toastWidth: CGFloat = 340",
		"public static let toastMaxVisible: Int = 4",
		"public static let toastDurationNeutralSeconds: Double = 4",
		"public static let toastDurationInfoSeconds: Double = 4",
		"public static let toastDurationSuccessSeconds: Double = 4",
		"public static let toastDurationWarningSeconds: Double = 7",
		"public static let toastDurationDangerSeconds: Double = 0",
		"public static let proseMaxWidth: CGFloat = 820",
		"public static let composerMaxWidth: CGFloat = 780",
		"public static let mobileComposerPillHeight: CGFloat = 48",
		"public static let motionMicroSeconds: Double = 0.11",
		"public static let motionExitFastSeconds: Double = 0.1",
		"public static let motionExitModalSeconds: Double = 0.125",
		"public static let motionRouteEnterSeconds: Double = 0.2",
		"public static let motionRouteExitSeconds: Double = 0.145",
		"public static let motionTabEnterSeconds: Double = 0.16",
		"public static let motionTabExitSeconds: Double = 0.115",
		"public static let motionToastEnterSeconds: Double = 0.19",
		"public static let motionToastExitSeconds: Double = 0.135",
		"public static let motionStaggerStepSeconds: Double = 0.024",
		"public static let motionStaggerMaxItems: Int = 8",
		"public static let motionEaseOutQuartX1: Double = 0.25",
		"public static let motionEaseOutQuartY1: Double = 1",
		"public static let motionEaseOutQuartX2: Double = 0.5",
		"public static let motionEaseOutQuartY2: Double = 1",
		"public static let motionEaseOutExpoX1: Double = 0.16",
		"public static let motionSpringBounce: Double = 0",
		"public static let motionSpringDampingTaut: Double = 0.98",
		"public static let motionSpringStiffnessCrisp: Double = 760",
		"public static let motionSpringStiffnessLead: Double = 920",
		"public static let motionSpringStiffnessTrail: Double = 560",
	} {
		if !strings.Contains(swiftColors, needle) {
			t.Errorf("SkeinWidgetColorsGen.swift missing expected snippet %q", needle)
		}
	}
	if strings.Contains(swiftColors, "import UIKit") || strings.Contains(swiftColors, "import Foundation") {
		t.Errorf("SkeinWidgetColorsGen.swift must import SwiftUI only")
	}

	// 6. Validate SkeinStringsGen.swift (imperative dict builders, pure Swift placeholder formatter).
	swiftStrings := string(byRel["apps/mobile/iosApp/SkeinApp/Generated/SkeinStringsGen.swift"])
	for _, needle := range []string{
		generatedBanner + "\n// Source: locales/mobile/{en-US,zh-CN}.json\n\nimport Foundation\n\n",
		"public enum SkeinStr: Sendable {",
		`public static let nav_hosts: String = "nav_hosts"`,
		`public static let live_activity_title: String = "live_activity_title"`,
		"public enum SkeinStringCatalog: Sendable {",
		"public static let allKeys: [String] = [",
		"public static let enUs: [String: String] = buildEnUs()",
		"public static let zhCn: [String: String] = buildZhCn()",
		"public static func isChineseLocale(_ localeTag: String) -> Bool",
		"public static func raw(_ localeTag: String, _ key: String) -> String",
		"public static func resolve(_ localeTag: String, _ key: String, _ args: CustomStringConvertible...) -> String",
		"public static func resolveArray(_ localeTag: String, _ key: String, _ args: [CustomStringConvertible]) -> String",
		"public static func formatTemplate(_ template: String, _ args: [CustomStringConvertible]) -> String",
		"let chars = Array(template)",
		"private static func buildEnUs() -> [String: String] {",
		"private static func buildZhCn() -> [String: String] {",
		"var m = [String: String](minimumCapacity:",
		`m["sync_progress_label"] = "Syncing %1$d%%"`,
	} {
		if !strings.Contains(swiftStrings, needle) {
			t.Errorf("SkeinStringsGen.swift missing expected snippet %q", needle)
		}
	}
	if strings.Contains(swiftStrings, `\$`) {
		t.Errorf("SkeinStringsGen.swift must not contain Kotlin-escaped \\$ sequences")
	}
}
