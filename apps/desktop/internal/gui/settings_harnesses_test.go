package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestLocalizeRPCErrorHarnessUpgradeCodes(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	cases := []struct {
		name   string
		code   protocol.ErrorCode
		args   map[string]any
		wantEn string
		wantZh string
	}{
		{
			name:   "ErrHarnessUpgradeInProgress",
			code:   protocol.ErrHarnessUpgradeInProgress,
			args:   map[string]any{"harness": "codex"},
			wantEn: en.ErrHarnessUpgradeInProgress("Codex"),
			wantZh: zh.ErrHarnessUpgradeInProgress("Codex"),
		},
		{
			name:   "ErrHarnessUpgradeBusySessions",
			code:   protocol.ErrHarnessUpgradeBusySessions,
			args:   map[string]any{"harness": "opencode", "active_sessions": 2},
			wantEn: en.ErrHarnessUpgradeBusySessions("OpenCode", 2),
			wantZh: zh.ErrHarnessUpgradeBusySessions("OpenCode", 2),
		},
		{
			name:   "ErrHarnessUpgradeUnsupported",
			code:   protocol.ErrHarnessUpgradeUnsupported,
			args:   map[string]any{"harness": "agy"},
			wantEn: en.ErrHarnessUpgradeUnsupported("Antigravity"),
			wantZh: zh.ErrHarnessUpgradeUnsupported("Antigravity"),
		},
		{
			name:   "ErrHarnessUpgradeFailed",
			code:   protocol.ErrHarnessUpgradeFailed,
			args:   map[string]any{"harness": "omp"},
			wantEn: en.ErrHarnessUpgradeFailed("OMP"),
			wantZh: zh.ErrHarnessUpgradeFailed("OMP"),
		},
		{
			name:   "ErrMethodNotFound",
			code:   protocol.ErrMethodNotFound,
			args:   nil,
			wantEn: en.ErrMethodNotFound(),
			wantZh: zh.ErrMethodNotFound(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rpcErr := protocol.NewRPCError(protocol.CodeConflict, tc.code, "raw debug message", tc.args)
			if got := localizeRPCErrorWith(en, rpcErr); got != tc.wantEn || got == "raw debug message" {
				t.Fatalf("en-US localizeRPCErrorWith(%s) = %q, want %q", tc.code, got, tc.wantEn)
			}
			if got := localizeRPCErrorWith(zh, rpcErr); got != tc.wantZh || got == "raw debug message" {
				t.Fatalf("zh-CN localizeRPCErrorWith(%s) = %q, want %q", tc.code, got, tc.wantZh)
			}
		})
	}
}

func TestSettingsHarnessesActionsSearchAndAboutJump(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. Verify all 3 ActionRegistry actions are registered and localized in both locales.
	reg := app.vim.Registry()
	specsByID := make(map[string]string)
	for _, spec := range reg.List() {
		specsByID[spec.ID] = spec.Description
	}
	for _, actionID := range []string{actionHarnessesOpen, actionHarnessCheckUpdates, actionHarnessUpgradeAll} {
		desc, ok := specsByID[actionID]
		if !ok {
			t.Fatalf("action %q not registered in ActionRegistry", actionID)
		}
		app.localeOverride = "en-US"
		enDesc := app.localizedActionDesc(actionID, desc)
		app.localeOverride = "zh-CN"
		zhDesc := app.localizedActionDesc(actionID, desc)
		if enDesc == "" || zhDesc == "" || enDesc == actionID || zhDesc == actionID || enDesc == zhDesc {
			t.Fatalf("action %q localization invalid: en=%q zh=%q", actionID, enDesc, zhDesc)
		}
	}
	app.localeOverride = "en-US"

	// 2. Executing app.harnesses_open opens Settings -> Harnesses.
	if err := reg.Execute(actionHarnessesOpen, nil); err != nil {
		t.Fatalf("Execute(%s): %v", actionHarnessesOpen, err)
	}
	if !app.settingsOpen || app.settingsPage != settingsPageHarnesses {
		t.Fatalf("after %s: settingsOpen=%v settingsPage=%q, want true/%q", actionHarnessesOpen, app.settingsOpen, app.settingsPage, settingsPageHarnesses)
	}

	// 3. Settings search catalog indexes Harnesses in both EN and ZH.
	for _, q := range []string{"harness", "upgrade", "opencode", "引擎", "升级"} {
		found := false
		for _, entry := range app.settingsSearchCatalog() {
			if entry.ID == "harnesses" && strings.Contains(strings.ToLower(entry.Keywords), strings.ToLower(q)) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("settingsSearchCatalog missing harnesses match for keyword %q", q)
		}
	}

	// 4. Settings -> About -> Runtime Info has Manage button jumping to Settings -> Harnesses.
	tt := ui.NewTester(app.View, 1380, 900)
	app.openSettings(settingsPageAbout)
	tt.Frame()
	if !tt.HasText(app.msgs().SettingsAboutHarnessesManageBtn()) {
		t.Fatalf("Settings -> About missing Manage button for harnesses; texts=%v", tt.Texts())
	}
	tt.Click(app.msgs().SettingsAboutHarnessesManageBtn())
	tt.Frame()
	if app.settingsPage != settingsPageHarnesses {
		t.Fatalf("clicking About -> Manage: settingsPage=%q, want %q", app.settingsPage, settingsPageHarnesses)
	}
}

func TestSettingsHarnessesPageStatesAndInteractions(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
	hostA := client.HostState{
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
				Kind:        protocol.HarnessOpenCode,
				DisplayName: "OpenCode",
				Available:   true,
				Version:     "1.2.0",
				BinaryPath:  "/usr/local/bin/opencode",
				Models:      []protocol.ModelInfo{{ID: "claude-sonnet-4"}, {ID: "gpt-5"}},
			},
			{
				Kind:          protocol.HarnessAntigravity,
				DisplayName:   "Antigravity",
				Available:     true,
				Version:       "0.9.1",
				BinaryPath:    "/opt/antigravity/bin/agy",
				CatalogStatus: "auth_required",
			},
			{
				Kind:        protocol.HarnessDroid,
				DisplayName: "Droid",
				Available:   true,
				Version:     "2.0.0",
				BinaryPath:  "/usr/local/bin/droid",
				Models:      []protocol.ModelInfo{{ID: "droid-pro"}},
			},
			{
				Kind:        protocol.HarnessCodex,
				DisplayName: "Codex",
				Available:   true,
				Version:     "0.172.0",
				BinaryPath:  "/usr/local/bin/codex",
				Models:      []protocol.ModelInfo{{ID: "gpt-5.3-codex"}},
			},
			{
				Kind:        protocol.HarnessOMP,
				DisplayName: "OMP",
				Available:   false,
			},
		},
		HarnessUpgrades: []protocol.HarnessUpgradeState{
			{
				Kind:            protocol.HarnessOpenCode,
				Phase:           protocol.HarnessUpgradePhaseIdle,
				CheckStatus:     protocol.HarnessUpdateCheckAvailable,
				SupportsCheck:   true,
				SupportsUpgrade: true,
				Method:          "npm",
				CommandPreview:  "npm install -g opencode-ai@latest",
				CurrentVersion:  "1.2.0",
				LatestVersion:   "1.3.0",
				ActiveSessions:  2,
				UpdatedAt:       now,
			},
			{
				Kind:            protocol.HarnessAntigravity,
				Phase:           protocol.HarnessUpgradePhaseUnsupported,
				CheckStatus:     protocol.HarnessUpdateCheckUnsupported,
				SupportsCheck:   false,
				SupportsUpgrade: false,
				CurrentVersion:  "0.9.1",
				UpdatedAt:       now,
			},
			{
				Kind:            protocol.HarnessDroid,
				Phase:           protocol.HarnessUpgradePhaseUpgrading,
				CheckStatus:     protocol.HarnessUpdateCheckAvailable,
				SupportsCheck:   true,
				SupportsUpgrade: true,
				Method:          "cli",
				CommandPreview:  "droid upgrade",
				CurrentVersion:  "2.0.0",
				LatestVersion:   "2.1.0",
				OutputTail:      "\x1b[32mDownloading droid v2.1.0...\x1b[0m\nInstalling binary...",
				UpdatedAt:       now,
			},
			{
				Kind:            protocol.HarnessCodex,
				Phase:           protocol.HarnessUpgradePhaseSucceeded,
				CheckStatus:     protocol.HarnessUpdateCheckUpToDate,
				SupportsCheck:   true,
				SupportsUpgrade: true,
				Method:          "npm",
				CommandPreview:  "npm install -g @openai/codex@latest",
				PreviousVersion: "0.171.0",
				CurrentVersion:  "0.172.0",
				LatestVersion:   "0.172.0",
				OutputTail:      "added 1 package in 2s",
				UpdatedAt:       now,
			},
			{
				Kind:            protocol.HarnessOMP,
				Phase:           protocol.HarnessUpgradePhaseIdle,
				CheckStatus:     protocol.HarnessUpdateCheckUnknown,
				SupportsCheck:   false,
				SupportsUpgrade: false,
				UpdatedAt:       now,
			},
		},
	}
	hostB := client.HostState{
		Host: protocol.HostInfo{
			ID:        "host-remote",
			Name:      "Linux Build Box",
			Mode:      protocol.TransportSSH,
			Connected: true,
		},
		ActiveMode: protocol.TransportSSH,
		Phase:      client.PhaseLive,
		Harnesses: []protocol.HarnessInfo{
			{
				Kind:        protocol.HarnessCodex,
				DisplayName: "Codex",
				Available:   true,
				Version:     "0.170.0",
			},
		},
	}

	app.hosts = []client.HostState{hostA, hostB}
	app.hostMap = map[string]client.HostState{
		hostA.Host.ID: hostA,
		hostB.Host.ID: hostB,
	}
	app.harnessesSelectedHostID = hostA.Host.ID
	app.harnessesBusyConfirm = &harnessesBusyConfirmState{
		hostID:         hostA.Host.ID,
		targetHarness:  protocol.HarnessOpenCode,
		busyHarness:    protocol.HarnessOpenCode,
		activeSessions: 2,
	}

	app.openSettings(settingsPageHarnesses)
	tt := ui.NewTesterWith(app.View, 1380, 1100, ui.TesterOptions{Now: now})

	// All 5 canonical structured harnesses must render with expected state indicators.
	for _, want := range []string{
		"Harnesses",
		"Local Workstation",
		"Linux Build Box",
		"OpenCode",
		"Antigravity",
		"Droid",
		"Codex",
		"OMP",
		"v1.2.0 → v1.3.0",
		"External",
		"Upgrading…",
		"Upgraded · v0.171.0 → v0.172.0",
		"Not installed",
		"Downloading droid v2.1.0...",
		"Installing binary...",
		"OpenCode has 2 active sessions",
		"Upgrade Anyway",
		"Upgrade All (2)",
		"/usr/local/bin/opencode",
		"npm install -g opencode-ai@latest",
	} {
		if !tt.HasText(want) {
			t.Fatalf("Settings -> Harnesses missing expected text %q; texts=%v", want, tt.Texts())
		}
	}

	// Copy Log button on upgrading Droid copies ANSI-stripped output.
	tt.Click("Copy Log")
	tt.Frame()
	if got := app.fallbackClipboard; !strings.Contains(got, "Downloading droid v2.1.0...") || strings.Contains(got, "\x1b[") {
		t.Fatalf("Copy Log clipboard = %q, expected stripped log text", got)
	}

	// Dismissing the busy-sessions confirmation removes the banner.
	tt.Click("Dismiss")
	tt.Frame()
	if app.harnessesBusyConfirm != nil {
		t.Fatalf("expected harnessesBusyConfirm cleared after clicking Dismiss")
	}
	if tt.HasText("Upgrade Anyway") {
		t.Fatalf("busy confirm banner still rendered after Dismiss")
	}

	// Switching to zh-CN renders Chinese labels cleanly.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	for _, want := range []string{"引擎管理", "检查更新", "全部升级 (2)", "未安装", "外部管理", "升级中…"} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN Settings -> Harnesses missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Switching host clears host selection to hostB.
	tt.Click("Linux Build Box")
	tt.Frame()
	if app.harnessesSelectedHostID != hostB.Host.ID {
		t.Fatalf("harnessesSelectedHostID = %q, want %q", app.harnessesSelectedHostID, hostB.Host.ID)
	}

	// Reactive hygiene gate: zero untracked reads, owned writes, static effects, or store writes.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads on Settings -> Harnesses: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope writes on Settings -> Harnesses: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects on Settings -> Harnesses: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes on Settings -> Harnesses: %v", sw)
	}
}

func TestSettingsHarnessesLiveRPCRoundTripAndBusyConfirm(t *testing.T) {
	var (
		mu              sync.Mutex
		statusCalls     int
		checkCalls      int
		upgradeCalls    []protocol.HarnessUpgradeParams
		cancelCalls     []protocol.HarnessCancelUpgradeParams
		currentStates   = []protocol.HarnessUpgradeState{
			{
				Kind:            protocol.HarnessOpenCode,
				Phase:           protocol.HarnessUpgradePhaseIdle,
				CheckStatus:     protocol.HarnessUpdateCheckAvailable,
				SupportsCheck:   true,
				SupportsUpgrade: true,
				Method:          "npm",
				CommandPreview:  "npm install -g opencode-ai@latest",
				CurrentVersion:  "1.2.0",
				LatestVersion:   "1.3.0",
				ActiveSessions:  1,
			},
		}
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := r.Context()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}

			sendResult := func(res any) {
				resp, _ := protocol.NewResponse(*req.ID, res)
				b, _ := json.Marshal(resp)
				_ = conn.Write(ctx, websocket.MessageText, b)
			}
			sendErr := func(rpcErr *protocol.RPCError) {
				resp := protocol.NewErrorResponse(*req.ID, rpcErr)
				b, _ := json.Marshal(resp)
				_ = conn.Write(ctx, websocket.MessageText, b)
			}

			switch req.Method {
			case protocol.MethodAuthHandshake:
				sendResult(protocol.AuthHandshakeResponse{
					SchemaVersion: protocol.SchemaVersion,
					HostID:        "host-mock",
					HostName:      "Mock Daemon",
					DaemonVersion: "0.1.8",
					ZeroTelemetry: true,
					Harnesses: []protocol.HarnessInfo{
						{
							Kind:        protocol.HarnessOpenCode,
							DisplayName: "OpenCode",
							Available:   true,
							Version:     "1.2.0",
							BinaryPath:  "/usr/bin/opencode",
						},
					},
				})
			case protocol.MethodHarnessUpgradeStatus:
				mu.Lock()
				statusCalls++
				st := append([]protocol.HarnessUpgradeState(nil), currentStates...)
				mu.Unlock()
				sendResult(protocol.HarnessUpgradeResult{
					HostID:    "host-mock",
					States:    st,
					UpdatedAt: time.Now().UTC(),
				})
			case protocol.MethodHarnessCheckUpdates:
				mu.Lock()
				checkCalls++
				st := append([]protocol.HarnessUpgradeState(nil), currentStates...)
				mu.Unlock()
				sendResult(protocol.HarnessUpgradeResult{
					HostID:    "host-mock",
					States:    st,
					UpdatedAt: time.Now().UTC(),
				})
			case protocol.MethodHarnessUpgrade:
				var p protocol.HarnessUpgradeParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				upgradeCalls = append(upgradeCalls, p)
				mu.Unlock()
				if !p.Force {
					sendErr(protocol.NewRPCError(
						protocol.CodeConflict,
						protocol.ErrHarnessUpgradeBusySessions,
						"harness opencode has 1 active session",
						map[string]any{"harness": "opencode", "active_sessions": 1},
					))
					continue
				}
				mu.Lock()
				currentStates[0].Phase = protocol.HarnessUpgradePhaseUpgrading
				currentStates[0].OutputTail = "upgrading opencode to 1.3.0..."
				st := append([]protocol.HarnessUpgradeState(nil), currentStates...)
				mu.Unlock()
				sendResult(protocol.HarnessUpgradeResult{
					HostID:    "host-mock",
					States:    st,
					UpdatedAt: time.Now().UTC(),
				})
			case protocol.MethodHarnessCancelUpgrade:
				var p protocol.HarnessCancelUpgradeParams
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				cancelCalls = append(cancelCalls, p)
				currentStates[0].Phase = protocol.HarnessUpgradePhaseCancelled
				st := append([]protocol.HarnessUpgradeState(nil), currentStates...)
				mu.Unlock()
				sendResult(protocol.HarnessUpgradeResult{
					HostID:    "host-mock",
					States:    st,
					UpdatedAt: time.Now().UTC(),
				})
			default:
				sendResult(map[string]any{})
			}
		}
	}))
	defer srv.Close()

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-mock",
		Name:    "Mock Daemon",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-harnesses-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-mock"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	app.drainAllAsyncAndSync()
	app.openSettings(settingsPageHarnesses)

	waitUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			app.drainAllAsyncAndSync()
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitUntil("initial upgrade_status RPC", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return statusCalls >= 1 && !app.harnessesLoading
	})

	// 1. Trigger check updates via ActionRegistry.
	if err := app.vim.Registry().Execute(actionHarnessCheckUpdates, nil); err != nil {
		t.Fatalf("Execute(%s): %v", actionHarnessCheckUpdates, err)
	}
	waitUntil("check_updates RPC", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return checkCalls >= 1 && !app.harnessesCheckingAll
	})

	// 2. Trigger upgrade (force=false) -> receives ErrHarnessUpgradeBusySessions -> sets busy confirm banner.
	app.upgradeHarnessAsync("host-mock", protocol.HarnessOpenCode, false)
	waitUntil("busy sessions confirm banner", func() bool {
		return app.harnessesBusyConfirm != nil &&
			app.harnessesBusyConfirm.busyHarness == protocol.HarnessOpenCode &&
			app.harnessesBusyConfirm.activeSessions == 1
	})

	// 3. Render page and click "Upgrade Anyway" -> sends force=true upgrade RPC.
	tt := ui.NewTester(app.View, 1380, 1000)
	if !tt.HasText("Upgrade Anyway") {
		t.Fatalf("expected Upgrade Anyway button on busy confirm banner; texts=%v", tt.Texts())
	}
	tt.Click("Upgrade Anyway")
	waitUntil("forced upgrade RPC", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, call := range upgradeCalls {
			if call.Harness == protocol.HarnessOpenCode && call.Force {
				return true
			}
		}
		return false
	})

	app.drainAllAsyncAndSync()
	tt.Frame()
	if !tt.HasText("upgrading opencode to 1.3.0...") {
		t.Fatalf("expected live upgrading log tail in tray; texts=%v", tt.Texts())
	}

	// 4. Click Cancel -> sends cancel_upgrade RPC.
	tt.Click("Cancel")
	waitUntil("cancel_upgrade RPC", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(cancelCalls) >= 1 && cancelCalls[0].Harness == protocol.HarnessOpenCode
	})
}
