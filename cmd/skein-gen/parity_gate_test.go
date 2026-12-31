package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type parityManifest struct {
	SchemaVersion int `json:"schema_version"`
	Architecture  struct {
		Frontends []struct {
			ID    string `json:"id"`
			Path  string `json:"path"`
			Stack string `json:"stack"`
		} `json:"frontends"`
		SingleSources      []string `json:"single_sources"`
		Generator          string   `json:"generator"`
		GeneratedArtifacts []string `json:"generated_artifacts"`
	} `json:"architecture"`
	Features []struct {
		ID       string   `json:"id"`
		Summary  string   `json:"summary"`
		SharedGo []string `json:"shared_go"`
		Desktop  []string `json:"desktop"`
		Android  []string `json:"android"`
		IOS      []string `json:"ios"`
	} `json:"features"`
	DesktopOnlyExemptions []struct {
		ID     string   `json:"id"`
		Reason string   `json:"reason"`
		Paths  []string `json:"paths"`
	} `json:"desktop_only_exemptions"`
	MobileOnlyNativeSurfaces []struct {
		ID       string   `json:"id"`
		Summary  string   `json:"summary"`
		SharedGo []string `json:"shared_go"`
		Android  []string `json:"android"`
		IOS      []string `json:"ios"`
	} `json:"mobile_only_native_surfaces"`
}

func TestTriNativeParityGatesAndPhysicalSeparation(t *testing.T) {
	root := locateTestRepoRoot(t)

	// Gate 1: Zero generated-file drift across all 6 single-source outputs.
	if err := Run(root, true, io.Discard, io.Discard); err != nil {
		t.Fatalf("[Gate 1] cmd/skein-gen --check drift detected: %v", err)
	}

	// Gate 2 & 3: Layer 1 Presenter coverage + 1:1 Bridge contract parity
	// (protocol/mobile_contract_gen.json <-> Android MobileBindings.kt <-> iOS GomobileSwiftBridge.swift).
	contractRaw, err := os.ReadFile(filepath.Join(root, "protocol", "mobile_contract_gen.json"))
	if err != nil {
		t.Fatalf("[Gate 2] read mobile_contract_gen.json: %v", err)
	}
	var contract MobileContract
	if err := json.Unmarshal(contractRaw, &contract); err != nil {
		t.Fatalf("[Gate 2] unmarshal mobile_contract_gen.json: %v", err)
	}
	methodSet := make(map[string]bool, len(contract.BridgeMethods))
	for _, m := range contract.BridgeMethods {
		methodSet[m.GoName] = true
	}

	requiredPresenter := []string{
		"BuildInterleavedTimelineJSON",
		"BuildAttentionBucketsJSON",
		"ValidateLinearMergeJSON",
		"RankWorktreeFilesJSON",
		"WindowPlanStepsJSON",
		"ComputeLiveActivityStateJSON",
	}
	for _, req := range requiredPresenter {
		if !methodSet[req] {
			t.Errorf("[Gate 2] missing Layer 1 Presenter Bridge export: %s", req)
		}
	}

	// Gate 2 (core Pool/PTY/Peer/Pair methods): mirrors requiredCoreBridgeMethods in scripts/check-parity.ps1.
	requiredCore := []string{
		"HydrateHostWorkspaceJSON",
		"OpenPTYJSON",
		"WritePTY",
		"ResizePTY",
		"ClosePTY",
		"CreatePairInviteJSON",
		"ListPairedClientsJSON",
		"RevokePairedClient",
		"ListPeerMessagesParamsJSON",
		"RefreshHostPeers",
		"ApplyHunk",
		"RevertHunk",
	}
	for _, req := range requiredCore {
		if !methodSet[req] {
			t.Errorf("[Gate 2] missing core Pool Bridge export: %s", req)
		}
	}

	ktStubBytes, err := os.ReadFile(filepath.Join(root, "apps", "mobile", "shared", "src", "androidGomobileStub", "kotlin", "io", "github", "xinghe98", "skein", "core", "mobile", "MobileBindings.kt"))
	if err != nil {
		t.Fatalf("[Gate 3] read MobileBindings.kt: %v", err)
	}
	swiftBridgeBytes, err := os.ReadFile(filepath.Join(root, "apps", "mobile", "iosApp", "SkeinApp", "GomobileSwiftBridge.swift"))
	if err != nil {
		t.Fatalf("[Gate 3] read GomobileSwiftBridge.swift: %v", err)
	}
	ktText := string(ktStubBytes)
	swiftText := string(swiftBridgeBytes)

	swiftIfaceText := swiftText
	if driverProtos, err := os.ReadFile(filepath.Join(root, "apps", "mobile", "iosApp", "SkeinApp", "Core", "Bridge", "IosDriverProtocols.swift")); err == nil {
		swiftIfaceText += "\n" + string(driverProtos)
	}
	for _, iface := range contract.Interfaces {
		ktIfaceRe := regexp.MustCompile(`\binterface\s+` + regexp.QuoteMeta(iface.Name) + `\b`)
		if !ktIfaceRe.MatchString(ktText) {
			t.Errorf("[Gate 3] MobileBindings.kt missing callback interface %s", iface.Name)
		}
		escIface := regexp.QuoteMeta(iface.Name)
		swiftIfaceRe := regexp.MustCompile(`(?:protocol|class|struct|extension)\s+\w*` + escIface + `\w*\b|:\s*\w*` + escIface + `Protocol\b`)
		if !swiftIfaceRe.MatchString(swiftIfaceText) {
			t.Errorf("[Gate 3] GomobileSwiftBridge.swift missing callback interface declaration/conformance for %s", iface.Name)
		}
	}
	for _, m := range contract.BridgeMethods {
		ktFunRe := regexp.MustCompile(`(?m)^\s*(?:@Throws[^\r\n]*\r?\n\s*)?fun\s+` + regexp.QuoteMeta(m.KotlinName) + `\s*\(`)
		if !ktFunRe.MatchString(ktText) {
			t.Errorf("[Gate 3] MobileBindings.kt missing Bridge method %s (%s)", m.GoName, m.KotlinName)
		}
		swiftCaseRe := regexp.MustCompile(`case\s+"` + regexp.QuoteMeta(m.GoName) + `"\s*:`)
		if !swiftCaseRe.MatchString(swiftText) {
			t.Errorf("[Gate 3] GomobileSwiftBridge.swift missing Bridge method case %q", m.GoName)
		}
	}
	swiftCaseAllRe := regexp.MustCompile(`case\s+"([A-Z][A-Za-z0-9_]*)"\s*:`)
	for _, match := range swiftCaseAllRe.FindAllStringSubmatch(swiftText, -1) {
		if !methodSet[match[1]] {
			t.Errorf("[Gate 3] GomobileSwiftBridge.swift has stale case %q absent from Go contract", match[1])
		}
	}

	// Gate 4: Bilingual en-US / zh-CN symmetry, banned telemetry marketing terms, and banned core framework names.
	forbiddenTelemetry := []string{"zero telemetry", "zero-telemetry", "0 telemetry", "no telemetry", "零遥测", "无遥测"}
	forbiddenStackRe := regexp.MustCompile(`(?i)(mygo|direct3d|d3d11|ghostty|lualine|folke/|alma-relay|\bkmp\b|go mobile|xcframework|gomobile|zxing|avfoundation)`)
	catalogPairs := []struct {
		name string
		en   string
		zh   string
	}{
		{"desktop", filepath.Join(root, "apps", "desktop", "locales", "en-US.json"), filepath.Join(root, "apps", "desktop", "locales", "zh-CN.json")},
		{"mobile", filepath.Join(root, "locales", "mobile", "en-US.json"), filepath.Join(root, "locales", "mobile", "zh-CN.json")},
	}
	for _, pair := range catalogPairs {
		enMap, err := loadLocaleJSONMap(pair.en)
		if err != nil {
			t.Fatalf("[Gate 4] load %s en-US: %v", pair.name, err)
		}
		zhMap, err := loadLocaleJSONMap(pair.zh)
		if err != nil {
			t.Fatalf("[Gate 4] load %s zh-CN: %v", pair.name, err)
		}
		for k, v := range enMap {
			if _, ok := zhMap[k]; !ok {
				t.Errorf("[Gate 4] %s key %q missing from zh-CN", pair.name, k)
			}
			lower := strings.ToLower(v)
			for _, banned := range forbiddenTelemetry {
				if strings.Contains(lower, strings.ToLower(banned)) {
					t.Errorf("[Gate 4] %s en-US[%q] contains banned telemetry copy %q", pair.name, k, banned)
				}
			}
			if loc := forbiddenStackRe.FindString(v); loc != "" {
				t.Errorf("[Gate 4] %s en-US[%q] contains banned core stack term %q", pair.name, k, loc)
			}
		}
		for k, v := range zhMap {
			if _, ok := enMap[k]; !ok {
				t.Errorf("[Gate 4] %s key %q missing from en-US", pair.name, k)
			}
			lower := strings.ToLower(v)
			for _, banned := range forbiddenTelemetry {
				if strings.Contains(lower, strings.ToLower(banned)) {
					t.Errorf("[Gate 4] %s zh-CN[%q] contains banned telemetry copy %q", pair.name, k, banned)
				}
			}
			if loc := forbiddenStackRe.FindString(v); loc != "" {
				t.Errorf("[Gate 4] %s zh-CN[%q] contains banned core stack term %q", pair.name, k, loc)
			}
		}
	}

	// Gate 5: Tri-Native spec/parity-manifest.json integrity (desktop + android + ios).
	manifestBytes, err := os.ReadFile(filepath.Join(root, "spec", "parity-manifest.json"))
	if err != nil {
		t.Fatalf("[Gate 5] read spec/parity-manifest.json: %v", err)
	}
	var manifest parityManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("[Gate 5] unmarshal spec/parity-manifest.json: %v", err)
	}
	frontendIDs := make([]string, 0, len(manifest.Architecture.Frontends))
	for _, fe := range manifest.Architecture.Frontends {
		frontendIDs = append(frontendIDs, fe.ID)
	}
	sort.Strings(frontendIDs)
	if strings.Join(frontendIDs, ",") != "android,desktop,ios" {
		t.Fatalf("[Gate 5] architecture.frontends IDs = %v, want [android desktop ios]", frontendIDs)
	}
	if len(manifest.Architecture.GeneratedArtifacts) != 6 {
		t.Fatalf("[Gate 5] generated_artifacts count = %d, want 6", len(manifest.Architecture.GeneratedArtifacts))
	}
	checkRelPath := func(scope, rel string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := os.Stat(full); err != nil {
			t.Errorf("[Gate 5] %s references non-existent path %q", scope, rel)
		}
	}
	for _, p := range manifest.Architecture.SingleSources {
		checkRelPath("architecture.single_sources", p)
	}
	for _, p := range manifest.Architecture.GeneratedArtifacts {
		checkRelPath("architecture.generated_artifacts", p)
	}
	for _, feat := range manifest.Features {
		if len(feat.Desktop) == 0 || len(feat.Android) == 0 || len(feat.IOS) == 0 {
			t.Errorf("[Gate 5] feature %q must have non-empty desktop (%d), android (%d), and ios (%d) mappings",
				feat.ID, len(feat.Desktop), len(feat.Android), len(feat.IOS))
		}
		for _, p := range feat.SharedGo {
			checkRelPath(feat.ID+".shared_go", p)
		}
		for _, p := range feat.Desktop {
			checkRelPath(feat.ID+".desktop", p)
		}
		for _, p := range feat.Android {
			checkRelPath(feat.ID+".android", p)
			if strings.Contains(p, "/iosMain/") || strings.HasPrefix(p, "apps/mobile/iosApp/") {
				t.Errorf("[Gate 5] feature %q android array must not reference iOS path %q", feat.ID, p)
			}
		}
		for _, p := range feat.IOS {
			checkRelPath(feat.ID+".ios", p)
			if strings.Contains(p, "/iosMain/") {
				t.Errorf("[Gate 5] feature %q ios array references deleted KMP iosMain path %q", feat.ID, p)
			}
		}
	}
	for _, ex := range manifest.DesktopOnlyExemptions {
		for _, p := range ex.Paths {
			checkRelPath("exemption."+ex.ID, p)
		}
	}
	for _, ms := range manifest.MobileOnlyNativeSurfaces {
		if len(ms.Android) == 0 && len(ms.IOS) == 0 {
			t.Errorf("[Gate 5] mobile_only_native_surface %q must map android or ios paths", ms.ID)
		}
		for _, p := range ms.SharedGo {
			checkRelPath("mobile_native."+ms.ID, p)
		}
		for _, p := range ms.Android {
			checkRelPath("mobile_native."+ms.ID+".android", p)
		}
		for _, p := range ms.IOS {
			checkRelPath("mobile_native."+ms.ID+".ios", p)
		}
	}

	// Physical Separation Audit:
	// 1. apps/mobile/shared/src/iosMain and iosTest must not exist.
	for _, forbiddenDir := range []string{
		filepath.Join(root, "apps", "mobile", "shared", "src", "iosMain"),
		filepath.Join(root, "apps", "mobile", "shared", "src", "iosTest"),
	} {
		if _, err := os.Stat(forbiddenDir); err == nil {
			t.Errorf("[Separation] deleted KMP iOS directory still exists: %s", forbiddenDir)
		}
	}
	// 2. Mobile production sources must have zero WebView/WKWebView, zero desktop vim/plugin/plugins, and zero KMP iOS coupling.
	// Mirrors check-cross-compile.ps1 (Select-String is case-insensitive in PowerShell).
	forbiddenVimPluginRe := regexp.MustCompile(`(?i)(internal/(vim|plugin)|github\.com/xinghe98/skein/plugins(/|["'\s]|$))`)
	forbiddenWebViewRe := regexp.MustCompile(`(?i)(android\.webkit\.WebView|import\s+WebKit|\bWKWebView\b|\bUIWebView\b)`)
	forbiddenKMPiOSRe := regexp.MustCompile(`(?i)(\bSkeinShared\b|\biosMain\b|\biosTest\b|iosArm64\s*\(|iosSimulatorArm64\s*\(|named\s*\(\s*"ios|findByName\s*\(\s*"ios)`)
	mobileRoot := filepath.Join(root, "apps", "mobile")
	err = filepath.WalkDir(mobileRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case "build", ".gradle", ".idea", "DerivedData", "Pods", "androidUnitTest", "commonTest", "SkeinTests", "libs":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		lowerName := strings.ToLower(name)
		if lowerName == "readme.md" ||
			strings.HasSuffix(lowerName, "test.kt") || strings.HasSuffix(lowerName, "tests.kt") ||
			strings.HasSuffix(lowerName, "test.swift") || strings.HasSuffix(lowerName, "tests.swift") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".kt", ".kts", ".java", ".swift", ".m", ".mm", ".h", ".c", ".go", ".gradle", ".plist", ".pbxproj", ".xml", ".json", ".toml", ".yaml", ".yml":
		default:
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)
		if hit := forbiddenVimPluginRe.FindString(string(raw)); hit != "" {
			t.Errorf("[Separation] forbidden vim/plugin reference %q found in %s", hit, relSlash)
		}
		if hit := forbiddenWebViewRe.FindString(string(raw)); hit != "" {
			t.Errorf("[Separation] forbidden WebView reference %q found in %s", hit, relSlash)
		}
		if hit := forbiddenKMPiOSRe.FindString(string(raw)); hit != "" {
			t.Errorf("[Separation] forbidden KMP iOS coupling %q found in %s", hit, relSlash)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("[Separation] walk apps/mobile: %v", err)
	}
}

func loadLocaleJSONMap(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rawMap map[string]any
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rawMap))
	for k, v := range rawMap {
		if strings.HasPrefix(k, "@") {
			continue
		}
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out, nil
}
