package gui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

func initRemoteBrowseGitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir git repo %s: %v", dir, err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "skein@example.com")
	runGit("config", "user.name", "Skein Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# beta\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "chore: initial commit")
}

func startRemoteBrowseWSSServer(t *testing.T, ctx context.Context, hostID, hostName string) (*daemon.Server, string) {
	t.Helper()
	homeDir := filepath.Join(t.TempDir(), "daemon-home")
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:        homeDir,
		HostID:         hostID,
		HostName:       hostName,
		LoopbackListen: "127.0.0.1:0",
		WSSListen:      "127.0.0.1:0",
		WriteEndpoint:  true,
	})
	if err != nil {
		t.Fatalf("daemon.NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	t.Cleanup(func() {
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		_ = srv.Shutdown(shCtx)
	})
	return srv, homeDir
}

func waitForRemoteBrowseCondition(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if tt != nil {
			tt.Frame()
		}
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestRemoteBrowseEndToEndOverWSS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// Create synthetic directory tree on the daemon host:
	// browseRoot/
	//   alpha-plain/
	//     nested-sub/
	//   beta-git/      (initialized Git repository)
	//   .secret-dir/   (dotfile directory, hidden by default)
	//   readme.txt     (regular file, must be excluded)
	browseRoot := filepath.Clean(t.TempDir())
	alphaDir := filepath.Join(browseRoot, "alpha-plain")
	nestedDir := filepath.Join(alphaDir, "nested-sub")
	betaGitDir := filepath.Join(browseRoot, "beta-git")
	hiddenDir := filepath.Join(browseRoot, ".secret-dir")
	for _, d := range []string{nestedDir, hiddenDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	initRemoteBrowseGitRepo(t, betaGitDir)
	if err := os.WriteFile(filepath.Join(browseRoot, "readme.txt"), []byte("not a dir"), 0o644); err != nil {
		t.Fatalf("write readme.txt: %v", err)
	}

	srv, _ := startRemoteBrowseWSSServer(t, ctx, "host-remote-wss", "devbox")
	bundle, err := srv.CreatePairInvite(ctx)
	if err != nil {
		t.Fatalf("CreatePairInvite: %v", err)
	}

	pool := client.NewPool(client.PoolOptions{
		ClientName:           "desktop-remote-browse-test",
		ClientPlatform:       "windows/amd64",
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	remoteHost, err := pool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle: %v", err)
	}
	if err := pool.ConnectHost(ctx, remoteHost.ID); err != nil {
		t.Fatalf("ConnectHost(WSS): %v", err)
	}

	hs, ok := pool.HostState(remoteHost.ID)
	if !ok || hs.Phase != client.PhaseLive || hs.ActiveMode != protocol.TransportWSS {
		t.Fatalf("expected live WSS remote host, got ok=%v state=%+v", ok, hs)
	}
	if isLocalHostState(hs) {
		t.Fatalf("expected isLocalHostState=false for WSS remote host, got true")
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForRemoteBrowseCondition(t, tt, 3*time.Second, func() bool {
		return app.IsProjectModalOpen() && app.hasLivePoolHost(remoteHost.ID)
	}, "Open Project modal auto-opened with live WSS remote host")

	// 1. Live remote host displays Browse Remote Host card with enabled "Browse Host Folders…" button.
	if !tt.HasText("Browse Remote Host") {
		t.Fatalf("expected 'Browse Remote Host' heading; texts=%v", tt.Texts())
	}
	if acc, found := tt.AccessByRole(ui.RoleButton, "Browse Host Folders…"); !found || acc.Disabled {
		t.Fatalf("expected enabled 'Browse Host Folders…' button; found=%v acc=%+v", found, acc)
	}

	// Seed manual path input with browseRoot so initial open lands right in our synthetic tree.
	ensureString(&app.openProjDraft).Set(browseRoot)
	tt.Frame()

	// 2. Clicking "Browse Host Folders…" opens inline Remote Directory Browser with roots & entries.
	if err := tt.Click("Browse Host Folders…"); err != nil {
		t.Fatalf("click Browse Host Folders: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return app.IsRemoteDirectoryBrowserOpen() &&
			!app.remoteBrowseInFlight &&
			app.remoteBrowsePath == browseRoot
	}, "remote browse initial directory listing loaded")

	if len(app.remoteBrowseRoots) == 0 {
		t.Fatalf("expected non-empty quick roots")
	}
	if !tt.HasText("alpha-plain") || !tt.HasText("beta-git") {
		t.Fatalf("expected alpha-plain and beta-git visible; texts=%v", tt.Texts())
	}
	if !tt.HasText("Git") {
		t.Fatalf("expected Git badge for beta-git; texts=%v", tt.Texts())
	}
	if tt.HasText(".secret-dir") {
		t.Fatalf("expected dotfile .secret-dir hidden by default; texts=%v", tt.Texts())
	}
	if tt.HasText("readme.txt") {
		t.Fatalf("expected regular file readme.txt excluded; texts=%v", tt.Texts())
	}

	// 3. Local real-time filtering narrows entries immediately without losing state.
	if err := tt.Click("Filter subfolders…"); err != nil {
		t.Fatalf("focus filter input: %v", err)
	}
	tt.Type("beta")
	tt.Frame()
	if !tt.HasText("beta-git") || tt.HasText("alpha-plain") {
		t.Fatalf("expected local filter 'beta' to show only beta-git; texts=%v", tt.Texts())
	}
	tt.Type("nomatch")
	tt.Frame()
	if !tt.HasText("No folders match your filter.") {
		t.Fatalf("expected filtered empty state; texts=%v", tt.Texts())
	}
	ensureString(&app.remoteBrowseFilter).Set("")
	tt.Frame()
	if !tt.HasText("alpha-plain") || !tt.HasText("beta-git") {
		t.Fatalf("expected clearing filter to restore entries; texts=%v", tt.Texts())
	}

	// 4. Toggling "Show Hidden" fetches hidden dotfile directory.
	if err := tt.Click("Show Hidden"); err != nil {
		t.Fatalf("click Show Hidden: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.remoteBrowseInFlight && app.remoteBrowseIncludeHidden && tt.HasText(".secret-dir")
	}, "Show Hidden reveals .secret-dir")

	if err := tt.Click("Show Hidden"); err != nil {
		t.Fatalf("click Show Hidden off: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.remoteBrowseInFlight && !app.remoteBrowseIncludeHidden && !tt.HasText(".secret-dir")
	}, "Show Hidden off hides .secret-dir")

	// 5. Navigating into alpha-plain and clicking Up returns to browseRoot.
	if err := tt.Click("alpha-plain"); err != nil {
		t.Fatalf("click alpha-plain: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.remoteBrowseInFlight && app.remoteBrowsePath == alphaDir && tt.HasText("nested-sub")
	}, "navigated into alpha-plain showing nested-sub")

	if acc, found := tt.AccessByRole(ui.RoleButton, "Up"); !found || acc.Disabled {
		t.Fatalf("expected Up button enabled in alpha-plain; found=%v acc=%+v", found, acc)
	}
	if err := tt.Click("Up"); err != nil {
		t.Fatalf("click Up: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.remoteBrowseInFlight && app.remoteBrowsePath == browseRoot && tt.HasText("beta-git")
	}, "Up returned to browseRoot")

	// 6. Navigate into beta-git, click "Select This Folder", review draft, and open project.
	if err := tt.Click("beta-git"); err != nil {
		t.Fatalf("click beta-git: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.remoteBrowseInFlight && app.remoteBrowsePath == betaGitDir && tt.HasText("No subfolders in this directory.")
	}, "navigated into beta-git")

	if err := tt.Click("Select This Folder"); err != nil {
		t.Fatalf("click Select This Folder: %v", err)
	}
	tt.Frame()

	if app.IsRemoteDirectoryBrowserOpen() {
		t.Fatal("expected remote directory browser closed after Select This Folder")
	}
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project modal to remain open after Select This Folder")
	}
	if got := ensureString(&app.openProjDraft).Peek(); got != betaGitDir {
		t.Fatalf("openProjDraft = %q, want %q", got, betaGitDir)
	}

	if err := tt.Click("Open Project"); err != nil {
		t.Fatalf("click Open Project: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1
	}, "remote project opened and modal closed")

	if len(app.projects) != 1 || app.projects[0].HostID != remoteHost.ID || filepath.Clean(app.projects[0].RootPath) != betaGitDir {
		t.Fatalf("unexpected opened project: %+v", app.projects)
	}

	assertZeroReactiveHygiene(t, tt, "remote-browse-e2e-wss")
}

func TestRemoteBrowseFallbackEscapeCloseAndHostSwitchReset(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	remoteSrv, _ := startRemoteBrowseWSSServer(t, ctx, "host-remote-wss", "devbox")
	bundle, err := remoteSrv.CreatePairInvite(ctx)
	if err != nil {
		t.Fatalf("CreatePairInvite: %v", err)
	}

	localSrv, localHome := startRemoteBrowseWSSServer(t, ctx, "host-local", "local")
	_ = localSrv

	pool := client.NewPool(client.PoolOptions{
		HomeDir:              localHome,
		ClientName:           "desktop-remote-browse-multi",
		ClientPlatform:       "windows/amd64",
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	// Connect local host, live WSS remote host, and register a disconnected remote host.
	if _, err := pool.ConnectLocal(ctx, localHome, false, nil); err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	remoteHost, err := pool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle: %v", err)
	}
	if err := pool.ConnectHost(ctx, remoteHost.ID); err != nil {
		t.Fatalf("ConnectHost(WSS): %v", err)
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-remote-offline",
		Name:          "offline-box",
		Mode:          protocol.TransportWSS,
		Address:       "wss://127.0.0.1:1/ws",
		ZeroTelemetry: true,
	}, "tok-off"); err != nil {
		t.Fatalf("AddHost offline: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForRemoteBrowseCondition(t, tt, 3*time.Second, func() bool {
		return app.IsProjectModalOpen() && len(app.availableProjectHosts()) == 3
	}, "Open Project modal opened with 3 hosts")

	// Default target host is local -> local folder picker button enabled.
	if acc, found := tt.AccessByRole(ui.RoleButton, "Browse Local Folder…"); !found || acc.Disabled {
		t.Fatalf("expected enabled Browse Local Folder for default local host; found=%v acc=%+v", found, acc)
	}

	// Switch to disconnected remote host -> disabled Browse Host Folders… + disconnected hint.
	if err := tt.Click("offline-box·WSS"); err != nil {
		t.Fatalf("select offline-box·WSS: %v", err)
	}
	tt.Frame()
	if acc, found := tt.AccessByRole(ui.RoleButton, "Browse Host Folders…"); !found || !acc.Disabled {
		t.Fatalf("expected disabled Browse Host Folders for disconnected remote host; found=%v acc=%+v", found, acc)
	}
	if !tt.HasText("Remote host is disconnected.") {
		t.Fatalf("expected disconnected remote host hint; texts=%v", tt.Texts())
	}

	// Switch to live WSS remote host.
	if err := tt.Click("devbox·WSS"); err != nil {
		t.Fatalf("select devbox·WSS: %v", err)
	}
	tt.Frame()
	if acc, found := tt.AccessByRole(ui.RoleButton, "Browse Host Folders…"); !found || acc.Disabled {
		t.Fatalf("expected enabled Browse Host Folders for live WSS host; found=%v acc=%+v", found, acc)
	}

	// 1. Draft containing a nonexistent path falls back to daemon Home directory cleanly.
	missingPath := filepath.Join(t.TempDir(), "does-not-exist-subdir")
	ensureString(&app.openProjDraft).Set(missingPath)
	if err := tt.Click("Browse Host Folders…"); err != nil {
		t.Fatalf("click Browse Host Folders: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return app.IsRemoteDirectoryBrowserOpen() &&
			!app.remoteBrowseInFlight &&
			app.remoteBrowseErr == "" &&
			app.remoteBrowsePath != "" &&
			app.remoteBrowsePath != missingPath
	}, "nonexistent draft path falls back to remote Home directory")

	// Type a filter so we verify Escape resets filter + browser state completely.
	ensureString(&app.remoteBrowseFilter).Set("stale-filter")
	tt.Frame()

	// 2. First Escape closes remote browser (not the modal) and clears all browser state.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsRemoteDirectoryBrowserOpen() {
		t.Fatal("first Escape must close remote directory browser")
	}
	if !app.IsProjectModalOpen() {
		t.Fatal("first Escape from remote browser must keep Open Project modal open")
	}
	assertRemoteBrowseReset(t, app)

	// 3. Reopen browser, then close entire modal via ✕ -> resets browser state cleanly.
	if err := tt.Click("Browse Host Folders…"); err != nil {
		t.Fatalf("reopen Browse Host Folders: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return app.IsRemoteDirectoryBrowserOpen() && !app.remoteBrowseInFlight && app.remoteBrowsePath != ""
	}, "reopened remote browser loaded")

	if err := tt.Click("✕"); err != nil {
		t.Fatalf("click modal close ✕ while remote browser open: %v", err)
	}
	tt.Frame()
	if app.IsProjectModalOpen() || app.IsRemoteDirectoryBrowserOpen() {
		t.Fatalf("expected modal and remote browser closed on ✕; modal=%v browse=%v",
			app.IsProjectModalOpen(), app.IsRemoteDirectoryBrowserOpen())
	}
	assertRemoteBrowseReset(t, app)

	// 4. Reopen modal, select remote host, populate browser state, return and switch host -> cleanly reset.
	app.openProjectModal(false)
	tt.Frame()
	if err := tt.Click("devbox·WSS"); err != nil {
		t.Fatalf("select devbox·WSS again: %v", err)
	}
	if err := tt.Click("Browse Host Folders…"); err != nil {
		t.Fatalf("open remote browser before host switch: %v", err)
	}
	waitForRemoteBrowseCondition(t, tt, 5*time.Second, func() bool {
		return app.IsRemoteDirectoryBrowserOpen() && !app.remoteBrowseInFlight && app.remoteBrowsePath != ""
	}, "remote browser loaded before back + host switch")

	if err := tt.Click("← Back"); err != nil {
		t.Fatalf("click ← Back: %v", err)
	}
	tt.Frame()
	assertRemoteBrowseReset(t, app)

	if err := tt.Click("local"); err != nil {
		t.Fatalf("switch back to local host: %v", err)
	}
	tt.Frame()
	assertRemoteBrowseReset(t, app)
	if acc, found := tt.AccessByRole(ui.RoleButton, "Browse Local Folder…"); !found || acc.Disabled {
		t.Fatalf("expected local browse enabled after switching back to local; found=%v acc=%+v", found, acc)
	}

	// Second Escape from normal Open Project form closes the entire modal.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsProjectModalOpen() {
		t.Fatal("Escape from normal Open Project modal form must close modal")
	}

	assertZeroReactiveHygiene(t, tt, "remote-browse-fallback-escape-reset")
}

func assertRemoteBrowseReset(t *testing.T, app *App) {
	t.Helper()
	if app.remoteBrowseOpen ||
		app.remoteBrowseHostID != "" ||
		app.remoteBrowsePath != "" ||
		app.remoteBrowseParentPath != "" ||
		len(app.remoteBrowseRoots) != 0 ||
		len(app.remoteBrowseEntries) != 0 ||
		app.remoteBrowseTruncated ||
		app.remoteBrowseIncludeHidden ||
		app.remoteBrowseInFlight ||
		app.remoteBrowseErr != "" ||
		app.remoteBrowseUnsupported ||
		app.remoteBrowseServerQuery != "" ||
		ensureString(&app.remoteBrowseFilter).Peek() != "" {
		t.Fatalf("remote directory browser state not cleanly reset: open=%v host=%q path=%q parent=%q roots=%d entries=%d trunc=%v hidden=%v inflight=%v err=%q unsup=%v filter=%q",
			app.remoteBrowseOpen, app.remoteBrowseHostID, app.remoteBrowsePath, app.remoteBrowseParentPath,
			len(app.remoteBrowseRoots), len(app.remoteBrowseEntries), app.remoteBrowseTruncated,
			app.remoteBrowseIncludeHidden, app.remoteBrowseInFlight, app.remoteBrowseErr,
			app.remoteBrowseUnsupported, ensureString(&app.remoteBrowseFilter).Peek())
	}
}

func TestRemoteBrowseUnsupportedErrorsAndStaleDrainGuard(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// Unit checks for error classification and localization helpers.
	unsupErr := protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "unknown method", nil)
	if !isRemoteBrowseUnsupportedErr(unsupErr) {
		t.Fatalf("expected CodeMethodNotFound classified as unsupported")
	}
	notFoundErr := protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "directory not found", map[string]any{"path": "/missing"})
	if !isRemoteBrowseNotFoundErr(notFoundErr) {
		t.Fatalf("expected CodeNotFound classified as not found")
	}
	if got := app.localizeRemoteBrowseError(unsupErr); !strings.Contains(got, "does not support remote directory browsing") {
		t.Fatalf("unexpected unsupported message: %q", got)
	}
	if got := app.localizeRemoteBrowseError(notFoundErr); !strings.Contains(got, "/missing") {
		t.Fatalf("unexpected not-found message: %q", got)
	}

	tt := ui.NewTester(app.View, 1380, 860)
	app.openProjectModal(false)
	tt.Frame()

	// Simulate an active remote browse session receiving an unsupported-host error.
	app.remoteBrowseOpen = true
	app.remoteBrowseHostID = "host-old"
	app.remoteBrowseReqID = 10
	app.remoteBrowseInFlight = true
	app.notifyOverlay()
	tt.Frame()

	// Stale reqID (9 != 10) must be completely ignored.
	app.poolMu.Lock()
	app.pendingRemoteBrowseDone = true
	app.pendingRemoteBrowseReqID = 9
	app.pendingRemoteBrowseHostID = "host-old"
	app.pendingRemoteBrowseRes = protocol.BrowseProjectDirsResult{
		Path:    "/stale",
		Entries: []protocol.ProjectDirEntry{{Name: "stale-dir", Path: "/stale/stale-dir"}},
	}
	app.poolMu.Unlock()
	app.drainPendingAsyncState()
	tt.Frame()
	if !app.remoteBrowseInFlight || app.remoteBrowsePath != "" || len(app.remoteBrowseEntries) != 0 {
		t.Fatalf("stale remote browse response was not ignored: inflight=%v path=%q entries=%v",
			app.remoteBrowseInFlight, app.remoteBrowsePath, app.remoteBrowseEntries)
	}

	// Matching reqID with unsupported error renders RoleAlert without Retry button and disables Select.
	app.poolMu.Lock()
	app.pendingRemoteBrowseDone = true
	app.pendingRemoteBrowseReqID = 10
	app.pendingRemoteBrowseHostID = "host-old"
	app.pendingRemoteBrowseErr = unsupErr
	app.poolMu.Unlock()
	app.drainPendingAsyncState()
	tt.Frame()

	if !app.remoteBrowseUnsupported || app.remoteBrowseInFlight {
		t.Fatalf("expected unsupported=true and inflight=false; unsup=%v inflight=%v",
			app.remoteBrowseUnsupported, app.remoteBrowseInFlight)
	}
	if !tt.HasText("does not support remote directory browsing") {
		t.Fatalf("expected unsupported alert banner; texts=%v", tt.Texts())
	}
	if tt.HasText("Retry") {
		t.Fatalf("Retry button must not be shown when host is unsupported; texts=%v", tt.Texts())
	}
	if acc, found := tt.AccessByRole(ui.RoleButton, "Select This Folder"); !found || !acc.Disabled {
		t.Fatalf("expected Select This Folder disabled when unsupported; found=%v acc=%+v", found, acc)
	}

	// Matching reqID with transient readable error renders RoleAlert WITH Retry button.
	app.remoteBrowseReqID = 11
	app.remoteBrowseInFlight = true
	app.poolMu.Lock()
	app.pendingRemoteBrowseDone = true
	app.pendingRemoteBrowseReqID = 11
	app.pendingRemoteBrowseHostID = "host-old"
	app.pendingRemoteBrowseErr = protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidParams, "directory is not readable", nil)
	app.poolMu.Unlock()
	app.drainPendingAsyncState()
	tt.Frame()

	if app.remoteBrowseUnsupported {
		t.Fatal("expected unsupported=false for transient read error")
	}
	if !tt.HasText("Unable to read directory.") || !tt.HasText("Retry") {
		t.Fatalf("expected read error banner and Retry button; texts=%v", tt.Texts())
	}

	assertZeroReactiveHygiene(t, tt, "remote-browse-unsupported-and-errors")
}
