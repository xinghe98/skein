package gui

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestLocalizeRPCErrorUpdateCodes(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	cases := []struct {
		name   string
		code   protocol.ErrorCode
		wantEn string
		wantZh string
	}{
		{
			name:   "ErrUpdateNotAvailable",
			code:   protocol.ErrUpdateNotAvailable,
			wantEn: en.ErrUpdateNotAvailable(),
			wantZh: zh.ErrUpdateNotAvailable(),
		},
		{
			name:   "ErrUpdateChecksumMismatch",
			code:   protocol.ErrUpdateChecksumMismatch,
			wantEn: en.ErrUpdateChecksumMismatch(),
			wantZh: zh.ErrUpdateChecksumMismatch(),
		},
		{
			name:   "ErrUpdateInvalidManifest",
			code:   protocol.ErrUpdateInvalidManifest,
			wantEn: en.ErrUpdateInvalidManifest(),
			wantZh: zh.ErrUpdateInvalidManifest(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rpcErr := protocol.NewRPCError(protocol.CodeInternalError, tc.code, "raw fallback debug text", nil)
			if got := localizeRPCErrorWith(en, rpcErr); got != tc.wantEn || got == "raw fallback debug text" {
				t.Fatalf("en-US localizeRPCErrorWith(%s) = %q, want %q", tc.code, got, tc.wantEn)
			}
			if got := localizeRPCErrorWith(zh, rpcErr); got != tc.wantZh || got == "raw fallback debug text" {
				t.Fatalf("zh-CN localizeRPCErrorWith(%s) = %q, want %q", tc.code, got, tc.wantZh)
			}
		})
	}
}

func TestUpdateMetadataFormattingHelpers(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	if got := formatUpdateBytes(0); got != "0 B" {
		t.Fatalf("formatUpdateBytes(0) = %q, want 0 B", got)
	}
	if got := formatUpdateBytes(512); got != "512 B" {
		t.Fatalf("formatUpdateBytes(512) = %q, want 512 B", got)
	}
	if got := formatUpdateBytes(2048); got != "2.0 KB" {
		t.Fatalf("formatUpdateBytes(2048) = %q, want 2.0 KB", got)
	}
	if got := formatUpdateBytes(25 * 1024 * 1024); got != "25.0 MB" {
		t.Fatalf("formatUpdateBytes(25MB) = %q, want 25.0 MB", got)
	}
	if got := formatUpdateBytes(2 * 1024 * 1024 * 1024); got != "2.00 GB" {
		t.Fatalf("formatUpdateBytes(2GB) = %q, want 2.00 GB", got)
	}

	if got := shortUpdateCommit(""); got != "—" {
		t.Fatalf("shortUpdateCommit(\"\") = %q, want —", got)
	}
	if got := shortUpdateCommit("abcdef1234567890"); got != "abcdef12" {
		t.Fatalf("shortUpdateCommit long = %q, want abcdef12", got)
	}
	if got := shortUpdateSHA256("sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"); got != "0123456789ab…" {
		t.Fatalf("shortUpdateSHA256 = %q, want 0123456789ab…", got)
	}
	if got := shortUpdateSHA256(""); got != "—" {
		t.Fatalf("shortUpdateSHA256(\"\") = %q, want —", got)
	}

	rel := protocol.AppUpdateRelease{
		Target:      protocol.UpdateTargetAndroid,
		ReleaseID:   "android-0.2.0-12",
		VersionName: "0.2.0",
		VersionCode: 12,
		SizeBytes:   18*1024*1024 + 512*1024,
		GitCommit:   "a1b2c3d4e5f6",
		SHA256:      "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
		BuiltAt:     time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC),
	}
	if got := formatUpdateVersionLabel(rel); got != "v0.2.0 (#12)" {
		t.Fatalf("formatUpdateVersionLabel = %q, want v0.2.0 (#12)", got)
	}
	if got := localizedUpdateTargetLabel(en, "android"); got != "Android Release" {
		t.Fatalf("en Android target = %q", got)
	}
	if got := localizedUpdateTargetLabel(zh, "android"); got != "Android 正式版" {
		t.Fatalf("zh Android target = %q", got)
	}
	if got := localizedUpdateTargetLabel(en, "ios"); got != "iOS Release" {
		t.Fatalf("en iOS target = %q", got)
	}
	if got := localizedUpdateTargetLabel(zh, "ios"); got != "iOS 正式版" {
		t.Fatalf("zh iOS target = %q", got)
	}
	if got := localizedUpdateTargetLabel(en, "macos"); got != "macos Release" {
		t.Fatalf("en generic target = %q", got)
	}

	metaEn := formatUpdateReleaseMeta(en, rel)
	if !strings.Contains(metaEn, "18.5 MB") || !strings.Contains(metaEn, "a1b2c3d4") || !strings.Contains(metaEn, "fedcba987654…") || !strings.Contains(metaEn, "Built ") {
		t.Fatalf("unexpected en release meta: %q", metaEn)
	}
	metaZh := formatUpdateReleaseMeta(zh, rel)
	if !strings.Contains(metaZh, "18.5 MB") || !strings.Contains(metaZh, "a1b2c3d4") || !strings.Contains(metaZh, "构建于 ") {
		t.Fatalf("unexpected zh release meta: %q", metaZh)
	}
}

func TestSettingsAboutUpdatesRenderingAndReactiveHygiene(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 900, ui.TesterOptions{Now: baseNow})

	// 1. Open Settings -> About with no hosted packages yet.
	app.openSettings(settingsPageAbout)
	tt.Frame()

	for _, want := range []string{
		"App Updates & Mobile Distribution",
		"Hosted Packages",
		"No release packages hosted yet",
		"Check Updates",
		"Rescan & Push",
		"scripts/publish-mobile-update.ps1",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected empty About updates UI to contain %q; texts=%v", want, tt.Texts())
		}
	}

	// 2. Populate hosted Android Release package on active HostState.
	hostID := app.activeHostID()
	if hostID == "" {
		hostID = "host-local"
	}
	hosted := client.HostState{
		Host: protocol.HostInfo{
			ID:        hostID,
			Name:      "local",
			Mode:      protocol.TransportLocal,
			Connected: true,
		},
		ActiveMode: protocol.TransportLocal,
		Phase:      client.PhaseLive,
		UpdatesDir: `C:\Users\dev\.skein\updates`,
		HostedUpdates: []protocol.AppUpdateRelease{
			{
				Target:      protocol.UpdateTargetAndroid,
				Channel:     protocol.UpdateChannelRelease,
				ReleaseID:   "android-0.2.0-12",
				VersionName: "0.2.0",
				VersionCode: 12,
				FileName:    "skein-android-release.apk",
				SizeBytes:   26 * 1024 * 1024,
				SHA256:      "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				GitCommit:   "9f8e7d6c5b4a",
				BuiltAt:     time.Date(2026, 12, 13, 8, 15, 0, 0, time.UTC),
				Notes:       "Self-update distribution parity release",
				Source:      protocol.UpdateSourceDaemon,
			},
		},
	}
	app.hosts = []client.HostState{hosted}
	app.hostMap = map[string]client.HostState{hostID: hosted}
	app.notifySettings()
	tt.Frame()

	gotHostID, gotDir, gotRels := app.activeHostedUpdates()
	if gotHostID != hostID || gotDir != hosted.UpdatesDir || len(gotRels) != 1 {
		t.Fatalf("activeHostedUpdates() = (%q, %q, %d), want (%q, %q, 1)", gotHostID, gotDir, len(gotRels), hostID, hosted.UpdatesDir)
	}

	for _, want := range []string{
		"1 package ready",
		"Updates Directory",
		`C:\Users\dev\.skein\updates`,
		"Android Release",
		"v0.2.0 (#12)",
		"skein-android-release.apk",
		"26.0 MB",
		"9f8e7d6c",
		"0123456789ab…",
		"Self-update distribution parity release",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected hosted About updates UI to contain %q; texts=%v", want, tt.Texts())
		}
	}

	// 3. Switch locale to zh-CN and verify localized rendering.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()

	for _, want := range []string{
		"应用更新与移动端分发",
		"托管更新包",
		"已就绪 1 个更新包",
		"更新包目录",
		"检查更新",
		"重新扫描并推送",
		"Android 正式版",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected zh-CN About updates UI to contain %q; texts=%v", want, tt.Texts())
		}
	}

	// 4. Settings search finds the App Updates entry cleanly.
	app.settingsQuery.Set("更新")
	tt.Frame()
	if !tt.HasText("应用更新与移动端分发") {
		t.Fatalf("expected settings search for '更新' to surface updates entry; texts=%v", tt.Texts())
	}
	app.settingsQuery.Set("")
	tt.Frame()

	app.closeSettings()
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}

type updatesMockRPCServer struct {
	mu           sync.Mutex
	hostID       string
	updatesDir   string
	releases     []protocol.AppUpdateRelease
	checkCalls   int
	refreshCalls int
	forceErr     *protocol.RPCError
	stream       *officeMockPipeStream
}

func (s *updatesMockRPCServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *updatesMockRPCServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &officeMockPipeStream{r: s2cR, w: c2sW}
	srv := &officeMockPipeStream{r: c2sR, w: s2cW}
	s.mu.Lock()
	s.stream = srv
	s.mu.Unlock()
	go s.serve(srv)
	return cli, nil
}

func (s *updatesMockRPCServer) pushUpdateAvailable(releases []protocol.AppUpdateRelease, updatesDir string) {
	s.mu.Lock()
	st := s.stream
	hid := s.hostID
	s.releases = append([]protocol.AppUpdateRelease(nil), releases...)
	s.updatesDir = updatesDir
	s.mu.Unlock()
	if st == nil {
		return
	}
	note, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  protocol.NotifyAppUpdateAvailable,
		"params": protocol.AppUpdateAvailablePayload{
			HostID:     hid,
			HostName:   "local",
			Source:     protocol.UpdateSourceDaemon,
			Releases:   releases,
			UpdatesDir: updatesDir,
			UpdatedAt:  time.Now().UTC(),
		},
	})
	_ = st.WriteFrame(context.Background(), note)
}

func (s *updatesMockRPCServer) serve(st *officeMockPipeStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}
		sendRPCErr := func(rpcErr *protocol.RPCError) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   rpcErr,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-updates-test",
				HostID:        s.hostID,
				HostName:      "local",
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK([]protocol.Project{})
		case protocol.MethodSessionList:
			sendOK([]protocol.Session{})
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodWorktreeList:
			sendOK([]protocol.WorktreeInfo{})
		case protocol.MethodAppUpdateCheck:
			s.mu.Lock()
			s.checkCalls++
			forced := s.forceErr
			rels := append([]protocol.AppUpdateRelease(nil), s.releases...)
			dir := s.updatesDir
			s.mu.Unlock()
			if forced != nil {
				sendRPCErr(forced)
				continue
			}
			sendOK(protocol.AppUpdateCheckResult{
				HostID:     s.hostID,
				HostName:   "local",
				Source:     protocol.UpdateSourceDaemon,
				Available:  len(rels) > 0,
				Releases:   rels,
				UpdatesDir: dir,
				CheckedAt:  time.Now().UTC(),
			})
		case protocol.MethodAppUpdateRefresh:
			s.mu.Lock()
			s.refreshCalls++
			forced := s.forceErr
			rels := append([]protocol.AppUpdateRelease(nil), s.releases...)
			dir := s.updatesDir
			s.mu.Unlock()
			if forced != nil {
				sendRPCErr(forced)
				continue
			}
			sendOK(protocol.AppUpdateCheckResult{
				HostID:     s.hostID,
				HostName:   "local",
				Source:     protocol.UpdateSourceDaemon,
				Available:  len(rels) > 0,
				Releases:   rels,
				UpdatesDir: dir,
				CheckedAt:  time.Now().UTC(),
			})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func TestSettingsAboutUpdatesLivePoolCheckRescanErrorAndPush(t *testing.T) {
	initialRel := protocol.AppUpdateRelease{
		Target:      protocol.UpdateTargetAndroid,
		Channel:     protocol.UpdateChannelRelease,
		ReleaseID:   "android-0.2.0-12",
		VersionName: "0.2.0",
		VersionCode: 12,
		FileName:    "skein-android-0.2.0.apk",
		SizeBytes:   22 * 1024 * 1024,
		SHA256:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		GitCommit:   "112233445566",
		BuiltAt:     time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC),
		Notes:       "Initial hosted package",
		Source:      protocol.UpdateSourceDaemon,
	}
	srv := &updatesMockRPCServer{
		hostID:     "host-local",
		updatesDir: "/tmp/skein/updates",
		releases:   []protocol.AppUpdateRelease{initialRel},
	}

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "local",
		Mode:    protocol.TransportLocal,
		Address: "127.0.0.1",
	}, "tok-updates-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	cfgMgr, _, _ := config.NewManager(t.TempDir())
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
	})
	defer app.Close()

	baseNow := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 900, ui.TesterOptions{Now: baseNow})
	tt.Frame()

	// 1. Opening Settings -> About triggers quiet checkHostUpdatesQuietAsync and hydrates release metadata.
	app.openSettings(settingsPageAbout)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		checks := srv.checkCalls
		srv.mu.Unlock()
		_, dir, rels := app.activeHostedUpdates()
		return checks >= 1 && !app.updatesBusy && dir == "/tmp/skein/updates" && len(rels) == 1 && tt.HasText("v0.2.0 (#12)")
	}, "quiet About page update check")

	if app.updatesErrText != "" {
		t.Fatalf("unexpected updatesErrText after quiet check: %q", app.updatesErrText)
	}
	if app.updatesLastCheckedAt.IsZero() {
		t.Fatal("expected updatesLastCheckedAt to be populated")
	}

	// 2. Explicit checkHostUpdatesAsync populates status feedback.
	app.checkHostUpdatesAsync("host-local")
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return !app.updatesBusy && strings.Contains(app.updatesStatusText, "1 hosted package ready") && tt.HasText(app.updatesStatusText)
	}, "explicit checkHostUpdatesAsync completion")

	// 3. Updating server release and triggering refreshHostUpdatesAsync rescans and shows push confirmation.
	rescanRel := initialRel
	rescanRel.ReleaseID = "android-0.3.0-25"
	rescanRel.VersionName = "0.3.0"
	rescanRel.VersionCode = 25
	rescanRel.Notes = "Rescanned v0.3.0 release"
	srv.mu.Lock()
	srv.releases = []protocol.AppUpdateRelease{rescanRel}
	srv.mu.Unlock()

	app.refreshHostUpdatesAsync("host-local")
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		refreshes := srv.refreshCalls
		srv.mu.Unlock()
		return refreshes >= 1 &&
			!app.updatesBusy &&
			strings.Contains(app.updatesStatusText, "pushed 1 package") &&
			tt.HasText("v0.3.0 (#25)") &&
			tt.HasText("Rescanned v0.3.0 release")
	}, "refreshHostUpdatesAsync completion")

	// 4. Structured RPC error surfaces localized ErrUpdateInvalidManifest cleanly and resets busy flag.
	srv.mu.Lock()
	srv.forceErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrUpdateInvalidManifest, "corrupt manifest.json", nil)
	srv.mu.Unlock()

	app.checkHostUpdatesAsync("host-local")
	wantErr := locales.In("en-US").ErrUpdateInvalidManifest()
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return !app.updatesBusy && app.updatesErrText == wantErr && tt.HasText(wantErr)
	}, "localized ErrUpdateInvalidManifest error state")

	// 5. Server-pushed NotifyAppUpdateAvailable updates Settings -> About live via Pool subscriber + hostsStateChanged.
	srv.mu.Lock()
	srv.forceErr = nil
	srv.mu.Unlock()
	pushedRel := rescanRel
	pushedRel.ReleaseID = "android-0.4.0-40"
	pushedRel.VersionName = "0.4.0"
	pushedRel.VersionCode = 40
	pushedRel.Notes = "Live pushed v0.4.0 release"
	srv.pushUpdateAvailable([]protocol.AppUpdateRelease{pushedRel}, "/tmp/skein/updates-v2")

	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		_, dir, rels := app.activeHostedUpdates()
		return dir == "/tmp/skein/updates-v2" &&
			len(rels) == 1 &&
			rels[0].VersionName == "0.4.0" &&
			tt.HasText("v0.4.0 (#40)") &&
			tt.HasText("/tmp/skein/updates-v2")
	}, "live NotifyAppUpdateAvailable push projection")

	app.closeSettings()
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}
