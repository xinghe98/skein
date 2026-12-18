package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPluggableSixthHarnessAppearsAcrossDesktopSurfaces(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	const (
		claudeKind protocol.HarnessKind = "claude"
		acmeKind   protocol.HarnessKind = "acme"
	)

	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	host := client.HostState{
		Host: protocol.HostInfo{
			ID:        "host-local",
			Name:      "Local Workstation",
			Mode:      protocol.TransportLocal,
			Connected: true,
		},
		ActiveMode: protocol.TransportLocal,
		Phase:      client.PhaseLive,
		Harnesses: []protocol.HarnessInfo{
			{
				Kind:        protocol.HarnessCodex,
				DisplayName: "Codex CLI",
				ShortLabel:  "Codex",
				Brand:       protocol.BrandCodex,
				Order:       10,
				Available:   true,
				Version:     "0.172.0",
				Models:      []protocol.ModelInfo{{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true}},
			},
			{
				Kind:                 claudeKind,
				DisplayName:          "Claude Code",
				ShortLabel:           "Claude",
				Brand:                protocol.BrandAnthropic,
				Order:                60,
				Available:            true,
				Version:              "2.1.66",
				BinaryPath:           "/usr/local/bin/claude",
				SupportsUpgrade:      true,
				SupportsUpgradeCheck: true,
				Models: []protocol.ModelInfo{
					{ID: "claude-opus-4-6", DisplayName: "Claude Opus 4.6", Provider: "anthropic", Default: true},
				},
			},
			{
				Kind:        acmeKind,
				DisplayName: "Acme Agent",
				ShortLabel:  "Acme",
				Brand:       protocol.BrandID("acme-unbundled"),
				Order:       70,
				Available:   true,
				Version:     "0.4.2",
			},
			{
				// PTY must never leak into structured harness surfaces.
				Kind:        protocol.HarnessPTY,
				DisplayName: "Terminal",
				ShortLabel:  "PTY",
				Available:   true,
			},
		},
		HarnessUpgrades: []protocol.HarnessUpgradeState{
			{
				Kind:            claudeKind,
				Phase:           protocol.HarnessUpgradePhaseIdle,
				CheckStatus:     protocol.HarnessUpdateCheckAvailable,
				SupportsCheck:   true,
				SupportsUpgrade: true,
				CurrentVersion:  "2.1.66",
				LatestVersion:   "2.2.0",
				Method:          "npm",
				CommandPreview:  "npm install -g @anthropic-ai/claude-code@latest",
				UpdatedAt:       now,
			},
		},
	}

	app.hosts = []client.HostState{host}
	app.hostMap = map[string]client.HostState{host.Host.ID: host}
	for _, pg := range app.projects {
		pg.HostID = host.Host.ID
		for _, th := range pg.Threads {
			th.HostID = host.Host.ID
		}
	}
	app.harnessesSelectedHostID = host.Host.ID
	app.notifyAll()

	// 1. harnessCatalogForHost (Composer Model Picker) includes the 6th & 7th harnesses in order and excludes PTY.
	catalog := app.harnessCatalogForHost(host.Host.ID)
	var foundClaude, foundAcme, foundPTY bool
	claudeIdx, acmeIdx := -1, -1
	for i, hi := range catalog {
		switch hi.Kind {
		case claudeKind:
			foundClaude = true
			claudeIdx = i
			if hi.DisplayName != "Claude Code" || hi.ShortLabel != "Claude" || hi.Brand != protocol.BrandAnthropic || !hi.Available || hi.Version != "2.1.66" {
				t.Fatalf("catalog claude entry metadata mismatch: %+v", hi)
			}
		case acmeKind:
			foundAcme = true
			acmeIdx = i
		case protocol.HarnessPTY:
			foundPTY = true
		}
	}
	if !foundClaude || !foundAcme {
		t.Fatalf("harnessCatalogForHost missing injected harnesses: claude=%v acme=%v catalog=%+v", foundClaude, foundAcme, catalog)
	}
	if foundPTY {
		t.Fatalf("harnessCatalogForHost must exclude HarnessPTY")
	}
	if claudeIdx >= acmeIdx {
		t.Fatalf("expected claude (Order 60, idx=%d) before acme (Order 70, idx=%d)", claudeIdx, acmeIdx)
	}

	tt := ui.NewTesterWith(app.View, 1380, 1000, ui.TesterOptions{Now: now})

	// 1b. Composer Model Picker popover renders a live tab for Claude and selects its model.
	app.openModelPicker()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTab, "Claude"); !ok {
		t.Fatalf("Composer Model Picker missing 'Claude' tab; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Acme"); !ok {
		t.Fatalf("Composer Model Picker missing 'Acme' tab (monogram fallback); access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "PTY"); ok {
		t.Fatalf("Composer Model Picker must not show PTY tab")
	}
	if tab, ok := tt.AccessByRole(ui.RoleTab, "Claude"); ok {
		tt.ClickAt(ui.Point{X: tab.Bounds.X + tab.Bounds.W/2, Y: tab.Bounds.Y + tab.Bounds.H/2})
		tt.Frame()
	}
	if !tt.HasText("Claude Opus 4.6") {
		t.Fatalf("clicking Claude tab in Model Picker did not render its model 'Claude Opus 4.6'; texts=%v", tt.Texts())
	}
	app.closeModelPicker()
	tt.Frame()

	// 2. Settings -> General (Default Harness selector) dynamically includes Claude and persists selection.
	defaultOpts := app.defaultHarnessOptions()
	var optHasClaude, optHasPTY bool
	for _, opt := range defaultOpts {
		if opt.ID == string(claudeKind) && opt.Label == "Claude" {
			optHasClaude = true
		}
		if opt.ID == string(protocol.HarnessPTY) {
			optHasPTY = true
		}
	}
	if !optHasClaude || optHasPTY {
		t.Fatalf("defaultHarnessOptions invalid: hasClaude=%v hasPTY=%v opts=%+v", optHasClaude, optHasPTY, defaultOpts)
	}

	app.openSettings(settingsPageGeneral)
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleRadio, "Claude"); !ok {
		t.Fatalf("Settings -> General Default Harness missing 'Claude' option; access=%+v", tt.AccessAll())
	} else {
		tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
		tt.Frame()
	}
	if app.DefaultHarness() != string(claudeKind) {
		t.Fatalf("clicking Claude in Settings -> General: DefaultHarness() = %q, want %q", app.DefaultHarness(), claudeKind)
	}

	// 3. Settings -> Harnesses page lists Claude Code + upgrade state + Acme monogram fallback.
	rows := app.harnessManageRowsForHost(host.Host.ID)
	var rowHasClaude, rowHasAcme, rowHasPTY bool
	for _, r := range rows {
		switch r.Kind {
		case claudeKind:
			rowHasClaude = true
		case acmeKind:
			rowHasAcme = true
		case protocol.HarnessPTY:
			rowHasPTY = true
		}
	}
	if !rowHasClaude || !rowHasAcme || rowHasPTY {
		t.Fatalf("harnessManageRowsForHost invalid: claude=%v acme=%v pty=%v", rowHasClaude, rowHasAcme, rowHasPTY)
	}

	app.openSettings(settingsPageHarnesses)
	tt.Frame()
	for _, want := range []string{
		"Claude Code",
		"v2.1.66 → v2.2.0",
		"/usr/local/bin/claude",
		"Acme Agent",
		"v0.4.2",
	} {
		if !tt.HasText(want) {
			t.Fatalf("Settings -> Harnesses missing %q; texts=%v", want, tt.Texts())
		}
	}

	// 4. Usage view harness filter list dynamically includes Claude and filters cleanly.
	filterOpts := app.usageHarnessFilterOptions()
	var filterHasClaude, filterHasPTY bool
	for _, opt := range filterOpts {
		if opt.kind == claudeKind && opt.label == "Claude" {
			filterHasClaude = true
		}
		if opt.kind == protocol.HarnessPTY {
			filterHasPTY = true
		}
	}
	if !filterHasClaude || filterHasPTY {
		t.Fatalf("usageHarnessFilterOptions invalid: claude=%v pty=%v opts=%+v", filterHasClaude, filterHasPTY, filterOpts)
	}

	app.openSettings(settingsPageUsage)
	tt.Frame()
	if acc, ok := tt.AccessByRole(ui.RoleRadio, "Claude"); !ok {
		t.Fatalf("Usage view harness filter pills missing 'Claude'; access=%+v", tt.AccessAll())
	} else {
		tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
		tt.Frame()
	}
	if app.usageHarnessFilter != claudeKind {
		t.Fatalf("clicking Claude filter pill on Usage view: usageHarnessFilter = %q, want %q", app.usageHarnessFilter, claudeKind)
	}

	// Reactive hygiene check across all rendered surfaces.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}
}
