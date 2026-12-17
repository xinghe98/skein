package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/updater"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Build-time metadata injected via -ldflags by scripts/publish-desktop-update.ps1.
// Default values remain safe for local development builds.
var (
	desktopAppBuildCode = "0"
	desktopAppGitCommit = ""
)

type desktopSelfUpdateState struct {
	targetOverride        string
	versionNameOverride   string
	versionCodeOverride   int64
	installTargetChecked  bool
	installTarget         updater.InstallTarget
	installTargetOverride *updater.InstallTarget
	relaunchFunc          func(args ...string)
	stopDaemonFunc        func(ctx context.Context, homeDir string) error

	checkingAll    bool
	checkAllSeq    uint64
	checkAllStatus string
	checkAllErr    string
	dismissedRelID string

	download         protocol.AppUpdateDownloadState
	downloadHostName string
	downloadCancel   context.CancelFunc
	downloadSeq      uint64

	installing bool
	installErr string
}

type pendingDesktopUpdateEvent struct {
	kind string // "check_all" | "download_progress" | "download_done" | "install_done"
	seq  uint64

	// check_all fields
	foundCandidate bool
	foundVersion   string
	foundHostName  string
	errText        string
	statusText     string

	// download fields
	downloadState protocol.AppUpdateDownloadState
	hostName      string

	// install_done fields
	installOK bool
}

func desktopBuildCodeInt() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(desktopAppBuildCode), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (app *App) desktopUpdateTarget() string {
	if override := protocol.NormalizeUpdateTarget(app.desktopUpdate.targetOverride); override != "" {
		return override
	}
	return protocol.CurrentDesktopUpdateTarget()
}

func (app *App) desktopUpdateVersionName() string {
	if override := strings.TrimSpace(app.desktopUpdate.versionNameOverride); override != "" {
		return override
	}
	return desktopAppVersion
}

func (app *App) desktopUpdateVersionCode() int64 {
	if app.desktopUpdate.versionCodeOverride > 0 {
		return app.desktopUpdate.versionCodeOverride
	}
	return desktopBuildCodeInt()
}

func (app *App) desktopCurrentBuildDisplay() string {
	ver := strings.TrimSpace(app.desktopUpdateVersionName())
	if ver == "" {
		ver = "0.0.0"
	}
	if !strings.HasPrefix(ver, "v") && !strings.HasPrefix(ver, "V") {
		ver = "v" + ver
	}
	parts := []string{ver}
	if code := app.desktopUpdateVersionCode(); code > 0 {
		parts[0] = fmt.Sprintf("%s (#%d)", ver, code)
	}
	if commit := shortUpdateCommit(desktopAppGitCommit); commit != "—" {
		parts = append(parts, commit)
	}
	if target := app.desktopUpdateTarget(); target != "" {
		parts = append(parts, strings.TrimPrefix(target, "desktop-"))
	}
	return strings.Join(parts, " · ")
}

func (app *App) desktopInstallTarget() updater.InstallTarget {
	if app.desktopUpdate.installTargetOverride != nil {
		return *app.desktopUpdate.installTargetOverride
	}
	if !app.desktopUpdate.installTargetChecked {
		target, err := updater.ResolveInstallTarget()
		if err != nil && target.BlockedReason == "" {
			target.BlockedReason = updater.BlockedReasonUnresolvedExe
		}
		app.desktopUpdate.installTarget = target
		app.desktopUpdate.installTargetChecked = true
	}
	return app.desktopUpdate.installTarget
}

func (app *App) desktopUpdateCacheDir() string {
	base := strings.TrimSpace(app.homeDir)
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			base = filepath.Join(home, ".skein")
		} else {
			base = os.TempDir()
		}
	}
	return filepath.Join(base, "updates-cache")
}

func (app *App) bestDesktopUpdateCandidate() (client.AppUpdateCandidate, bool) {
	if app == nil {
		return client.AppUpdateCandidate{}, false
	}
	return client.SelectBestAppUpdate(
		app.hosts,
		app.desktopUpdateTarget(),
		app.desktopUpdateVersionCode(),
		app.desktopUpdateVersionName(),
	)
}

func (app *App) isDesktopUpdateDownloadingOrVerifying() bool {
	p := app.desktopUpdate.download.Phase
	return p == protocol.UpdateDownloadPhaseDownloading || p == protocol.UpdateDownloadPhaseVerifying
}

func (app *App) isDesktopUpdateReadyFor(rel protocol.AppUpdateRelease) bool {
	dl := app.desktopUpdate.download
	return dl.Phase == protocol.UpdateDownloadPhaseReady &&
		strings.TrimSpace(dl.LocalPath) != "" &&
		strings.TrimSpace(dl.ReleaseID) != "" &&
		dl.ReleaseID == rel.ReleaseID
}

func (app *App) shouldShowDesktopUpdateBanner() bool {
	if app == nil || app.securityAlert != nil {
		return false
	}
	if app.desktopUpdate.installing {
		return true
	}
	cand, ok := app.bestDesktopUpdateCandidate()
	if !ok {
		return false
	}
	if app.isDesktopUpdateDownloadingOrVerifying() || app.isDesktopUpdateReadyFor(cand.Release) {
		return true
	}
	if app.desktopUpdate.dismissedRelID != "" && app.desktopUpdate.dismissedRelID == cand.Release.ReleaseID {
		return false
	}
	return true
}

func (app *App) dismissDesktopUpdateBanner() {
	if cand, ok := app.bestDesktopUpdateCandidate(); ok {
		app.desktopUpdate.dismissedRelID = cand.Release.ReleaseID
		app.notifyShell()
		app.notifySettings()
	}
}

func (app *App) queueDesktopUpdateEvent(ev pendingDesktopUpdateEvent) {
	app.poolMu.Lock()
	app.pendingDesktopUpdateEvents = append(app.pendingDesktopUpdateEvents, ev)
	app.poolMu.Unlock()
	app.poolDirty.Store(true)
	app.invalidateUI()
}

func (app *App) applyPendingDesktopUpdateEvents(events []pendingDesktopUpdateEvent) bool {
	if len(events) == 0 {
		return false
	}
	changed := false
	for _, ev := range events {
		switch ev.kind {
		case "check_all":
			if ev.seq != app.desktopUpdate.checkAllSeq {
				continue
			}
			app.desktopUpdate.checkingAll = false
			app.desktopUpdate.checkAllErr = ev.errText
			app.desktopUpdate.checkAllStatus = ev.statusText
			changed = true

		case "download_progress":
			if ev.seq != app.desktopUpdate.downloadSeq {
				continue
			}
			app.desktopUpdate.download = ev.downloadState
			if ev.hostName != "" {
				app.desktopUpdate.downloadHostName = ev.hostName
			}
			app.desktopUpdate.installErr = ""
			changed = true

		case "download_done":
			if ev.seq != app.desktopUpdate.downloadSeq {
				continue
			}
			app.desktopUpdate.downloadCancel = nil
			app.desktopUpdate.download = ev.downloadState
			if ev.hostName != "" {
				app.desktopUpdate.downloadHostName = ev.hostName
			}
			if ev.errText != "" && app.desktopUpdate.download.Phase == protocol.UpdateDownloadPhaseFailed {
				app.desktopUpdate.download.ErrorMessage = ev.errText
			}
			changed = true

		case "install_done":
			if ev.seq != app.desktopUpdate.downloadSeq {
				continue
			}
			app.desktopUpdate.installing = false
			if ev.installOK {
				app.desktopUpdate.installErr = ""
				relaunch := app.desktopUpdate.relaunchFunc
				if relaunch == nil {
					relaunch = mygo.App.Relaunch
				}
				relaunch(os.Args[1:]...)
			} else {
				app.desktopUpdate.installErr = ev.errText
			}
			changed = true
		}
	}
	return changed
}

// checkAllHostsDesktopUpdatesAsync queries every connected host in app.pool for desktop updates.
func (app *App) checkAllHostsDesktopUpdatesAsync() {
	if app == nil || app.desktopUpdate.checkingAll {
		return
	}
	msgs := app.msgs()
	if app.pool == nil {
		app.desktopUpdate.checkAllErr = ""
		app.desktopUpdate.checkAllStatus = msgs.DesktopUpdateNoHostsConnected()
		app.notifySettings()
		return
	}

	var liveHosts []client.HostState
	for _, hs := range app.hosts {
		if hs.Host.ID != "" && app.hasLivePoolHost(hs.Host.ID) {
			liveHosts = append(liveHosts, hs)
		}
	}
	if len(liveHosts) == 0 {
		app.desktopUpdate.checkAllErr = ""
		app.desktopUpdate.checkAllStatus = msgs.DesktopUpdateNoHostsConnected()
		app.notifySettings()
		return
	}

	app.desktopUpdate.checkAllSeq++
	seq := app.desktopUpdate.checkAllSeq
	app.desktopUpdate.checkingAll = true
	app.desktopUpdate.checkAllErr = ""
	app.desktopUpdate.checkAllStatus = ""
	target := app.desktopUpdateTarget()
	curCode := app.desktopUpdateVersionCode()
	curName := app.desktopUpdateVersionName()
	app.notifySettings()

	app.bgWG.Add(1)
	go func(reqSeq uint64, hosts []client.HostState, wantTarget string, versionCode int64, versionName string, m locales.Messages) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 12*time.Second)
		defer cancel()

		var (
			firstErr error
			okCount  int
		)
		for _, hs := range hosts {
			if ctx.Err() != nil {
				return
			}
			_, err := app.pool.CheckAppUpdate(ctx, hs.Host.ID, protocol.AppUpdateCheckParams{})
			if err != nil {
				if protocol.IsErrorCode(err, protocol.ErrMethodNotFound) {
					continue
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			okCount++
		}

		if app.bgCtx != nil && app.bgCtx.Err() != nil {
			return
		}

		snap := app.pool.Snapshot()
		cand, found := client.SelectBestAppUpdate(snap.Hosts, wantTarget, versionCode, versionName)

		ev := pendingDesktopUpdateEvent{
			kind: "check_all",
			seq:  reqSeq,
		}
		switch {
		case found:
			hostLabel := strings.TrimSpace(cand.HostName)
			if hostLabel == "" {
				hostLabel = cand.HostID
			}
			ev.foundCandidate = true
			ev.foundVersion = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(cand.Release.VersionName), "v"), "V")
			ev.foundHostName = hostLabel
			ev.statusText = m.DesktopUpdateAllHostsFound(ev.foundVersion, hostLabel)
		case okCount == 0 && firstErr != nil:
			ev.errText = localizeRPCErrorWith(m, firstErr)
		default:
			ev.statusText = m.DesktopUpdateAllHostsUpToDate()
		}
		app.queueDesktopUpdateEvent(ev)
	}(seq, liveHosts, target, curCode, curName, msgs)
}

func (app *App) startDesktopUpdateDownloadAsync() {
	if app == nil || app.pool == nil || app.isDesktopUpdateDownloadingOrVerifying() || app.desktopUpdate.installing {
		return
	}
	cand, ok := app.bestDesktopUpdateCandidate()
	if !ok {
		return
	}
	if !app.hasLivePoolHost(cand.HostID) {
		app.desktopUpdate.download = protocol.AppUpdateDownloadState{
			HostID:       cand.HostID,
			Target:       cand.Release.Target,
			ReleaseID:    cand.Release.ReleaseID,
			VersionName:  cand.Release.VersionName,
			VersionCode:  cand.Release.VersionCode,
			Phase:        protocol.UpdateDownloadPhaseFailed,
			ErrorMessage: app.msgs().DesktopUpdateNoHostsConnected(),
		}
		app.notifyShell()
		app.notifySettings()
		return
	}

	app.desktopUpdate.downloadSeq++
	seq := app.desktopUpdate.downloadSeq
	dlCtx, cancel := context.WithCancel(app.bgCtx)
	app.desktopUpdate.downloadCancel = cancel
	app.desktopUpdate.installErr = ""
	app.desktopUpdate.dismissedRelID = ""
	hostLabel := strings.TrimSpace(cand.HostName)
	if hostLabel == "" {
		hostLabel = cand.HostID
	}
	app.desktopUpdate.downloadHostName = hostLabel
	app.desktopUpdate.download = protocol.AppUpdateDownloadState{
		HostID:      cand.HostID,
		Target:      cand.Release.Target,
		ReleaseID:   cand.Release.ReleaseID,
		VersionName: cand.Release.VersionName,
		VersionCode: cand.Release.VersionCode,
		TotalBytes:  cand.Release.SizeBytes,
		Phase:       protocol.UpdateDownloadPhaseDownloading,
	}
	destDir := app.desktopUpdateCacheDir()
	msgs := app.msgs()
	app.notifyShell()
	app.notifySettings()

	app.bgWG.Add(1)
	go func(reqSeq uint64, ctx context.Context, c client.AppUpdateCandidate, hLabel, cacheDir string, m locales.Messages) {
		defer app.bgWG.Done()
		defer cancel()

		lastEmit := time.Time{}
		st, err := app.pool.DownloadAppUpdate(
			ctx,
			c.HostID,
			c.Release.Target,
			c.Release.ReleaseID,
			cacheDir,
			func(progress protocol.AppUpdateDownloadState) {
				now := time.Now()
				if progress.Phase == protocol.UpdateDownloadPhaseDownloading &&
					!lastEmit.IsZero() &&
					now.Sub(lastEmit) < 60*time.Millisecond &&
					progress.DownloadedBytes < progress.TotalBytes {
					return
				}
				lastEmit = now
				app.queueDesktopUpdateEvent(pendingDesktopUpdateEvent{
					kind:          "download_progress",
					seq:           reqSeq,
					downloadState: progress,
					hostName:      hLabel,
				})
			},
		)
		if app.bgCtx != nil && app.bgCtx.Err() != nil {
			return
		}
		var errText string
		if err != nil && !errors.Is(err, context.Canceled) {
			errText = localizeRPCErrorWith(m, err)
		}
		app.queueDesktopUpdateEvent(pendingDesktopUpdateEvent{
			kind:          "download_done",
			seq:           reqSeq,
			downloadState: st,
			hostName:      hLabel,
			errText:       errText,
		})
	}(seq, dlCtx, cand, hostLabel, destDir, msgs)
}

func (app *App) cancelDesktopUpdateDownload() {
	if app == nil {
		return
	}
	if app.desktopUpdate.downloadCancel != nil {
		app.desktopUpdate.downloadCancel()
		app.desktopUpdate.downloadCancel = nil
	}
	app.desktopUpdate.download.Phase = protocol.UpdateDownloadPhaseCancelled
	app.desktopUpdate.download.ErrorCode = ""
	app.desktopUpdate.download.ErrorMessage = ""
	app.notifyShell()
	app.notifySettings()
}

func (app *App) installDesktopUpdateAndRestartAsync() {
	if app == nil || app.desktopUpdate.installing {
		return
	}
	dl := app.desktopUpdate.download
	if dl.Phase != protocol.UpdateDownloadPhaseReady || strings.TrimSpace(dl.LocalPath) == "" {
		return
	}
	target := app.desktopInstallTarget()
	if !target.CanSelfUpdate() {
		app.desktopUpdate.installErr = app.localizedInstallBlockedHint(app.msgs(), target)
		app.notifyShell()
		app.notifySettings()
		return
	}

	app.desktopUpdate.installing = true
	app.desktopUpdate.installErr = ""
	seq := app.desktopUpdate.downloadSeq
	archivePath := dl.LocalPath
	expectedSHA := dl.SHA256
	homeDir := app.homeDir
	stopDaemon := app.desktopUpdate.stopDaemonFunc
	if stopDaemon == nil {
		stopDaemon = updater.StopLocalDaemonForRestart
	}
	app.notifyShell()
	app.notifySettings()

	app.bgWG.Add(1)
	go func(reqSeq uint64, pkgPath, sha string, installTarget updater.InstallTarget, hd string, stopFn func(context.Context, string) error) {
		defer app.bgWG.Done()
		res, err := updater.ApplyArchive(pkgPath, sha, installTarget)
		if err != nil {
			app.queueDesktopUpdateEvent(pendingDesktopUpdateEvent{
				kind:      "install_done",
				seq:       reqSeq,
				installOK: false,
				errText:   err.Error(),
			})
			return
		}
		if res.DaemonReplaced && strings.TrimSpace(hd) != "" {
			stopCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			_ = stopFn(stopCtx, hd)
			cancel()
		}
		app.queueDesktopUpdateEvent(pendingDesktopUpdateEvent{
			kind:      "install_done",
			seq:       reqSeq,
			installOK: true,
		})
	}(seq, archivePath, expectedSHA, target, homeDir, stopDaemon)
}

func (app *App) localizedInstallBlockedHint(m locales.Messages, target updater.InstallTarget) string {
	switch target.BlockedReason {
	case updater.BlockedReasonDevBuild:
		return m.DesktopUpdateDevBuildHint()
	default:
		return m.DesktopUpdateNotWritableHint()
	}
}

func desktopUpdateCleanVersion(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if v == "" {
		return "0.0.0"
	}
	return v
}

func desktopUpdateProgressPct(dl protocol.AppUpdateDownloadState) int {
	if dl.TotalBytes <= 0 || dl.DownloadedBytes <= 0 {
		return 0
	}
	pct := int((dl.DownloadedBytes * 100) / dl.TotalBytes)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// renderDesktopUpdateBanner renders the real-time self-update notification bar at
// the top of the workspace whenever a newer desktop release is advertised by any
// connected host (e.g. a LAN Linux distribution server).
func (app *App) renderDesktopUpdateBanner(_ ThemeSpec) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.settingsRev.Get()
		app.overlayRev.Get()
		return app.shouldShowDesktopUpdateBanner()
	}, func() {
		ui.Column().Key("desktop-update-banner").
			Role(ui.RoleStatus).
			Style(
				s.Width(s.Fill),
				s.Padding(7, 14),
				s.Gap(6),
				s.BorderWidth(0, 0, 1, 0),
				transitionInlineBanner().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					return s.Of(
						s.Background(s.Palette.Accent.Alpha(0.11)),
						s.BorderColor(s.Palette.Accent.Alpha(0.38)),
					)
				}),
			).
			Children(func() {
				ui.Dynamic(func() {
					app.shellRev.Get()
					app.settingsRev.Get()
					app.themeRev.Get()
					m := app.msgs()
					spec := app.currentTheme()
					cand, hasCand := app.bestDesktopUpdateCandidate()
					dl := app.desktopUpdate.download
					target := app.desktopInstallTarget()
					canInstall := target.CanSelfUpdate()

					hostLabel := strings.TrimSpace(cand.HostName)
					if hostLabel == "" {
						hostLabel = cand.HostID
					}
					if hostLabel == "" {
						hostLabel = app.desktopUpdate.downloadHostName
					}
					if hostLabel == "" {
						hostLabel = "skeind"
					}
					verText := desktopUpdateCleanVersion(cand.Release.VersionName)
					if !hasCand && dl.VersionName != "" {
						verText = desktopUpdateCleanVersion(dl.VersionName)
					}

					var titleText string
					switch {
					case app.desktopUpdate.installing:
						titleText = m.DesktopUpdatePhaseInstalling()
					case dl.Phase == protocol.UpdateDownloadPhaseDownloading:
						titleText = m.DesktopUpdatePhaseDownloading(
							desktopUpdateProgressPct(dl),
							formatUpdateBytes(dl.DownloadedBytes),
							formatUpdateBytes(dl.TotalBytes),
						)
					case dl.Phase == protocol.UpdateDownloadPhaseVerifying:
						titleText = m.DesktopUpdatePhaseVerifying()
					case hasCand && app.isDesktopUpdateReadyFor(cand.Release):
						titleText = m.DesktopUpdatePhaseReady(verText)
					default:
						titleText = m.DesktopUpdateBannerTitle(verText, hostLabel)
					}

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Text(titleText).
							Key("desktop-update-banner-title").
							Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.Text), s.Grow(1)).
							TruncateMiddle()

						ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
							switch {
							case app.desktopUpdate.installing:
								// Busy installing & restarting; buttons hidden to avoid duplicate clicks.
							case app.isDesktopUpdateDownloadingOrVerifying():
								ui.Button(m.DesktopUpdateActionCancel()).
									Key("btn-desktop-update-banner-cancel").
									KeepFocus().Style(s.Padding(3, 10)).
									OnClick(func() {
										app.cancelDesktopUpdateDownload()
									})
							case hasCand && app.isDesktopUpdateReadyFor(cand.Release):
								ui.PrimaryButton(m.DesktopUpdateActionInstallRestart()).
									Key("btn-desktop-update-banner-install").
									Disabled(!canInstall).
									KeepFocus().Style(s.Padding(3, 10)).
									OnClick(func() {
										app.installDesktopUpdateAndRestartAsync()
									})
								ui.Button(m.DesktopUpdateActionDismiss()).
									Key("btn-desktop-update-banner-dismiss").
									KeepFocus().Style(s.Padding(3, 8)).
									OnClick(func() {
										app.dismissDesktopUpdateBanner()
									})
							case hasCand:
								primaryLabel := m.DesktopUpdateActionDownload()
								if dl.Phase == protocol.UpdateDownloadPhaseFailed {
									primaryLabel = m.DesktopUpdateActionRetry()
								}
								ui.PrimaryButton(primaryLabel).
									Key("btn-desktop-update-banner-download").
									KeepFocus().Style(s.Padding(3, 10)).
									OnClick(func() {
										app.startDesktopUpdateDownloadAsync()
									})
								ui.Button(m.DesktopUpdateActionDismiss()).
									Key("btn-desktop-update-banner-dismiss").
									KeepFocus().Style(s.Padding(3, 8)).
									OnClick(func() {
										app.dismissDesktopUpdateBanner()
									})
							}
						})
					})

					if app.isDesktopUpdateDownloadingOrVerifying() {
						pct := desktopUpdateProgressPct(dl)
						ui.ProgressBar(float64(pct)/100.0).
							Key("desktop-update-banner-progress").
							Style(s.Width(s.Fill), s.Height(4), s.TextColor(s.Palette.Accent))
					}

					if errMsg := strings.TrimSpace(app.desktopUpdate.installErr); errMsg != "" {
						ui.Text(errMsg).
							Key("desktop-update-banner-err").
							Role(ui.RoleAlert).
							Style(s.FontSize(11.5), s.TextColor(spec.BadgeDeletion))
					} else if dl.Phase == protocol.UpdateDownloadPhaseFailed && strings.TrimSpace(dl.ErrorMessage) != "" {
						ui.Text(dl.ErrorMessage).
							Key("desktop-update-banner-dl-err").
							Role(ui.RoleAlert).
							Style(s.FontSize(11.5), s.TextColor(spec.BadgeDeletion))
					} else if !canInstall && hasCand && !app.desktopUpdate.installing {
						ui.Text(app.localizedInstallBlockedHint(m, target)).
							Key("desktop-update-banner-blocked").
							Style(s.FontSize(11.5), s.TextColor(spec.BadgeWarning))
					}
				})
			})
	})
}

// renderDesktopSelfUpdateGroup renders the "This Desktop App" self-update card
// inside Settings -> About -> App Updates, symmetric with Mobile's self-update card.
func (app *App) renderDesktopSelfUpdateGroup(m locales.Messages) {
	renderSettingsGroup("desktop-self-update", func() {
		ui.Column().Key("settings-row-desktop-self-update").
			Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).
			Children(func() {
					ui.Dynamic(func() {
						app.settingsRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						cand, hasCand := app.bestDesktopUpdateCandidate()
						dl := app.desktopUpdate.download
						target := app.desktopInstallTarget()
						canInstall := target.CanSelfUpdate()

						// Header row: title + status pill + primary actions
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
							ui.Row().Style(s.Grow(1), s.MinWidth(200), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Text(m.DesktopUpdateCardTitle()).
									Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))

								pillText := m.DesktopUpdateUpToDate()
								pillFg := spec.BadgeSuccess
								pillBg := spec.BadgeSuccess.Alpha(0.14)
								if hasCand {
									pillText = m.DesktopUpdateAvailablePill()
									pillFg = s.Palette.Accent
									pillBg = s.Palette.Accent.Alpha(0.14)
								}
								ui.Text(pillText).Key("desktop-self-update-pill").Style(
									s.FontSize(11), s.FontWeight(s.Bold),
									s.TextColor(pillFg), s.Background(pillBg),
									s.Padding(2, 8), s.Radius(RadiusPill),
								)
							})

							ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
								checkDisabled := app.desktopUpdate.checkingAll || app.desktopUpdate.installing || app.pool == nil
								checkLabel := m.DesktopUpdateActionCheckAll()
								if app.desktopUpdate.checkingAll {
									checkLabel = m.SettingsUpdatesChecking()
								}
								ui.Button(checkLabel).
									Key("btn-desktop-update-check-all").
									Disabled(checkDisabled).
									KeepFocus().Style(s.Padding(4, 10)).
									OnClick(func() {
										app.checkAllHostsDesktopUpdatesAsync()
									})

								switch {
								case app.desktopUpdate.installing:
									ui.PrimaryButton(m.DesktopUpdatePhaseInstalling()).
										Key("btn-desktop-update-installing").
										Disabled(true).
										KeepFocus().Style(s.Padding(4, 10))
								case app.isDesktopUpdateDownloadingOrVerifying():
									ui.Button(m.DesktopUpdateActionCancel()).
										Key("btn-desktop-update-cancel").
										KeepFocus().Style(s.Padding(4, 10)).
										OnClick(func() {
											app.cancelDesktopUpdateDownload()
										})
								case hasCand && app.isDesktopUpdateReadyFor(cand.Release):
									ui.PrimaryButton(m.DesktopUpdateActionInstallRestart()).
										Key("btn-desktop-update-install").
										Disabled(!canInstall).
										KeepFocus().Style(s.Padding(4, 10)).
										OnClick(func() {
											app.installDesktopUpdateAndRestartAsync()
										})
								case hasCand:
									btnLabel := m.DesktopUpdateActionDownload()
									if dl.Phase == protocol.UpdateDownloadPhaseFailed {
										btnLabel = m.DesktopUpdateActionRetry()
									}
									ui.PrimaryButton(btnLabel).
										Key("btn-desktop-update-download").
										KeepFocus().Style(s.Padding(4, 10)).
										OnClick(func() {
											app.startDesktopUpdateDownloadAsync()
										})
								}
							})
						})

						// Build metadata rows
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Text(m.DesktopUpdateCurrentBuild()).
									Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								ui.Text(app.desktopCurrentBuildDisplay()).
									Key("desktop-self-update-current").
									Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.Text))
							})

							if hasCand {
								hostLabel := strings.TrimSpace(cand.HostName)
								if hostLabel == "" {
									hostLabel = cand.HostID
								}
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
									ui.Text(m.DesktopUpdateLatestBuild()).
										Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									ui.Text(formatUpdateVersionLabel(cand.Release)).
										Key("desktop-self-update-latest").
										Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
									if hostLabel != "" {
										ui.Text(fmt.Sprintf("· %s: %s", m.DesktopUpdateSourceHost(), hostLabel)).
											Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									}
								})
								ui.Text(formatUpdateReleaseMeta(m, cand.Release)).
									Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
								if notes := strings.TrimSpace(cand.Release.Notes); notes != "" {
									ui.Text(notes).
										Style(s.FontSize(12), s.TextColor(s.Palette.Text))
								}
							}
						})

						// Progress bar while downloading / verifying
						if app.isDesktopUpdateDownloadingOrVerifying() {
							pct := desktopUpdateProgressPct(dl)
							statusLine := m.DesktopUpdatePhaseVerifying()
							if dl.Phase == protocol.UpdateDownloadPhaseDownloading {
								statusLine = m.DesktopUpdatePhaseDownloading(
									pct,
									formatUpdateBytes(dl.DownloadedBytes),
									formatUpdateBytes(dl.TotalBytes),
								)
							}
							ui.Text(statusLine).
								Key("desktop-self-update-progress-label").
								Style(s.FontSize(12), s.TextColor(s.Palette.Text))
							ui.ProgressBar(float64(pct)/100.0).
								Key("desktop-self-update-progress").
								Style(s.Width(s.Fill), s.Height(5), s.TextColor(s.Palette.Accent))
						} else if hasCand && app.isDesktopUpdateReadyFor(cand.Release) {
							ui.Text(m.DesktopUpdatePhaseReady(desktopUpdateCleanVersion(cand.Release.VersionName)) + " · " + m.DesktopUpdateRestartNote()).
								Key("desktop-self-update-ready-note").
								Style(s.FontSize(12), s.TextColor(spec.BadgeSuccess))
						}

						// Non-writable / dev-build guidance
						if !canInstall {
							ui.Text(app.localizedInstallBlockedHint(m, target)).
								Key("desktop-self-update-blocked-hint").
								Style(s.FontSize(11.5), s.TextColor(spec.BadgeWarning))
						}

						// Status / error feedback
						if errMsg := strings.TrimSpace(app.desktopUpdate.installErr); errMsg != "" {
							ui.Text(errMsg).
								Key("desktop-self-update-install-err").
								Role(ui.RoleAlert).
								Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
						} else if dl.Phase == protocol.UpdateDownloadPhaseFailed && strings.TrimSpace(dl.ErrorMessage) != "" {
							ui.Text(dl.ErrorMessage).
								Key("desktop-self-update-dl-err").
								Role(ui.RoleAlert).
								Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
						} else if app.desktopUpdate.checkAllErr != "" {
							ui.Text(app.desktopUpdate.checkAllErr).
								Key("desktop-self-update-check-err").
								Role(ui.RoleAlert).
								Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
						} else if app.desktopUpdate.checkAllStatus != "" {
							ui.Text(app.desktopUpdate.checkAllStatus).
								Key("desktop-self-update-check-status").
								Style(s.FontSize(12), s.TextColor(spec.BadgeSuccess))
						}
					})
				})
	})
}
