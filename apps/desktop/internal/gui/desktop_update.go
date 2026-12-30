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

func (app *App) shouldShowFloatingDesktopUpdateCard() bool {
	if !app.shouldShowDesktopUpdateBanner() {
		return false
	}
	// Avoid duplicating the card while the user is already viewing Settings -> About.
	if app.settingsOpen && app.settingsPage == settingsPageAbout {
		return false
	}
	return true
}

func (app *App) desktopUpdateCardWidth(winW, rightOffset float32) float32 {
	const targetW float32 = 372
	w := targetW
	if winW > 0 {
		availW := winW - rightOffset - Space4
		sideW := app.sidebarWidthSig.Get()
		if sideW <= 0 {
			sideW = app.sidebarWidth
		}
		if app.sidebarOpen && !app.settingsOpen && sideW > 0 && availW-sideW >= 260 {
			availW -= sideW
		}
		w = min(w, max(float32(260), availW))
	}
	return w
}

func (app *App) desktopVersionTransitionLabel(rel protocol.AppUpdateRelease) string {
	cur := desktopUpdateCleanVersion(app.desktopUpdateVersionName())
	next := desktopUpdateCleanVersion(rel.VersionName)
	if next != cur {
		return fmt.Sprintf("v%s → v%s", cur, next)
	}
	if rel.VersionCode > 0 {
		return fmt.Sprintf("v%s (#%d)", next, rel.VersionCode)
	}
	return "v" + next
}

func desktopUpdateCardSurface(spec ThemeSpec, ready, failed bool) (bg, border s.Color) {
	switch {
	case failed:
		return BlendOver(spec.BadgeDeletion.Alpha(0.05), spec.Tokens.PopoverBg),
			BlendOver(spec.BadgeDeletion.Alpha(0.34), spec.Tokens.HairlineBorder)
	case ready:
		return BlendOver(spec.BadgeSuccess.Alpha(0.05), spec.Tokens.PopoverBg),
			BlendOver(spec.BadgeSuccess.Alpha(0.32), spec.Tokens.HairlineBorder)
	default:
		return spec.Tokens.PopoverBg, spec.Tokens.HairlineBorder
	}
}

func desktopUpdateSemanticIcon(spec ThemeSpec, ready, failed, warn bool) (svg *ui.SVG, ink s.Color) {
	switch {
	case failed:
		return iconTriangleAlert, spec.BadgeDeletion
	case ready:
		return iconCircleCheck, spec.BadgeSuccess
	case warn:
		return iconTriangleAlert, spec.BadgeWarning
	default:
		return iconAppUpdate, spec.UI.Accent
	}
}

func (app *App) renderUpdateBadgeTile(spec ThemeSpec, size float32, svg *ui.SVG, ink s.Color) {
	ui.Box().Style(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
		s.Radius(RadiusLG),
		s.BorderWidth(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(BlendOver(ink.Alpha(0.11), spec.Tokens.TrayBg)),
		s.BorderColor(ink.Alpha(0.24)),
	).Children(func() {
		ui.Icon(svg).Style(
			s.Width(16),
			s.Height(16),
			s.TextColor(ink),
		)
	})
}

func (app *App) renderUpdatePrimaryActionBtn(spec ThemeSpec, key, label string, leading *ui.SVG, disabled bool, onClick func()) {
	attrs := []s.Attr{
		s.Padding(SpaceTight, Space3+2),
		s.Radius(RadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(SpaceTight),
		s.NoShrink(true),
		transitionInteractiveColors().attr(),
	}
	fg := spec.Tokens.PrimaryBtnText
	if disabled {
		fg = spec.UI.TextMuted
		attrs = append(attrs,
			s.Background(spec.Tokens.SecondaryBtnBg),
			s.Opacity(0.55),
		)
	} else {
		attrs = append(attrs,
			s.Cursor(s.CursorPointer),
			s.Background(spec.Tokens.PrimaryBtnBg),
			s.Hover(s.Background(spec.Tokens.PrimaryBtnHoverBg)),
			s.Pressed(s.Background(spec.Tokens.PrimaryBtnActiveBg)),
		)
	}
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		Disabled(disabled).
		KeepFocus().
		Style(attrs...)
	if !disabled && onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		if leading != nil {
			ui.Icon(leading).Style(s.Width(13), s.Height(13), s.TextColor(fg))
		}
		ui.Text(label).Style(
			s.FontSize(12),
			s.FontWeight(s.Medium),
			s.SingleLine(true),
			s.TextColor(fg),
		)
	})
}

func (app *App) renderUpdateSecondaryActionBtn(spec ThemeSpec, key, label string, disabled bool, onClick func()) {
	attrs := []s.Attr{
		s.Padding(SpaceTight, Space3),
		s.Radius(RadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		transitionInteractiveColors().attr(),
	}
	fg := spec.UI.Text
	if disabled {
		fg = spec.UI.TextMuted
		attrs = append(attrs,
			s.Background(spec.Tokens.SecondaryBtnBg),
			s.Opacity(0.55),
		)
	} else {
		attrs = append(attrs,
			s.Cursor(s.CursorPointer),
			s.Background(spec.Tokens.SecondaryBtnBg),
			s.Hover(s.Background(spec.Tokens.SecondaryBtnHover)),
			s.Pressed(s.Background(spec.Tokens.SecondaryBtnActive)),
		)
	}
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		Disabled(disabled).
		KeepFocus().
		Style(attrs...)
	if !disabled && onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		ui.Text(label).Style(
			s.FontSize(12),
			s.FontWeight(s.Medium),
			s.SingleLine(true),
			s.TextColor(fg),
		)
	})
}

func (app *App) renderUpdateProgressBlock(spec ThemeSpec, m locales.Messages, dl protocol.AppUpdateDownloadState, keyPrefix string) {
	pct := desktopUpdateProgressPct(dl)
	leftText := m.DesktopUpdatePhaseVerifying()
	rightText := ""
	if dl.Phase == protocol.UpdateDownloadPhaseDownloading {
		if dl.TotalBytes > 0 {
			leftText = fmt.Sprintf("%s / %s", formatUpdateBytes(dl.DownloadedBytes), formatUpdateBytes(dl.TotalBytes))
		} else {
			leftText = m.DesktopUpdatePhaseDownloading(pct, formatUpdateBytes(dl.DownloadedBytes), formatUpdateBytes(dl.TotalBytes))
		}
		rightText = fmt.Sprintf("%d%%", pct)
	}
	fillPct := float32(pct)
	if dl.Phase == protocol.UpdateDownloadPhaseVerifying && fillPct < 100 {
		fillPct = 100
	}

	ui.Column().Key(keyPrefix+"-progress-wrap").
		Style(s.Width(s.Fill), s.Gap(SpaceTight)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(Space2)).Children(func() {
				ui.Text(leftText).
					Key(keyPrefix+"-progress-label").
					Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
				if rightText != "" {
					ui.Text(rightText).
						Key(keyPrefix+"-progress-pct").
						Style(s.Font("monospace"), s.FontSize(11.5), s.FontWeight(s.Semibold), s.NoShrink(true), s.TextColor(s.Palette.Text))
				}
			})

			ui.Box().Key(keyPrefix+"-progress").
				Style(
					s.Width(s.Fill),
					s.Height(5),
					s.Radius(RadiusPill),
					s.Overflow(s.Clip),
					s.Background(spec.Tokens.SliderTrackBg),
				).
				Children(func() {
					ui.Box().Style(
						s.Width(s.Percent(fillPct)),
						s.Height(s.Fill),
						s.Radius(RadiusPill),
						s.Background(s.Palette.Accent),
					)
				})
		})
}

func (app *App) renderUpdateCallout(key string, ink s.Color, text string, isAlert bool) {
	box := ui.Row().Key(key).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2, SpaceSnug),
			s.Gap(Space2),
			s.Align(s.Start),
			s.Radius(RadiusLG),
			s.BorderWidth(1),
			s.Background(ink.Alpha(0.10)),
			s.BorderColor(ink.Alpha(0.28)),
		)
	if isAlert {
		box.Role(ui.RoleAlert)
	}
	box.Children(func() {
		ui.Box().Style(s.Width(14), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconTriangleAlert).Style(s.Width(14), s.Height(14), s.TextColor(ink))
		})
		ui.Text(text).Style(
			s.FontSize(11.5),
			s.Grow(1),
			s.MinWidth(0),
			s.TextColor(s.Palette.Text),
		)
	})
}

// renderDesktopUpdateFloatingCard renders the elevated top-right release card
// inside the unified notification dock whenever a newer desktop release is
// advertised by any connected host (e.g. a LAN Linux distribution server).
func (app *App) renderDesktopUpdateFloatingCard(c *ui.Context) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.settingsRev.Get()
		app.overlayRev.Get()
		return app.shouldShowFloatingDesktopUpdateCard()
	}, func() {
		ui.Column().Key("desktop-update-banner").
			Role(ui.RoleStatus).
			Style(
				s.Padding(14, Space4, 14, Space4),
				s.Gap(SpaceSnug),
				s.Radius(RadiusCard),
				s.BorderWidth(1),
				transitionToast().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					app.shellRev.Get()
					app.settingsRev.Get()
					winW := c.Size().Get().Width
					rightOffset := app.toastRightOffset(winW)
					spec := app.currentTheme()
					cand, hasCand := app.bestDesktopUpdateCandidate()
					dl := app.desktopUpdate.download
					isReady := hasCand && app.isDesktopUpdateReadyFor(cand.Release)
					isFailed := strings.TrimSpace(app.desktopUpdate.installErr) != "" || dl.Phase == protocol.UpdateDownloadPhaseFailed
					cardBg, cardBorder := desktopUpdateCardSurface(spec, isReady, isFailed)
					return s.Of(
						s.Width(app.desktopUpdateCardWidth(winW, rightOffset)),
						s.Background(cardBg),
						s.BorderColor(cardBorder),
						s.Shadow(s.BoxShadow{
							X:      0,
							Y:      12,
							Blur:   32,
							Spread: 0,
							Color:  spec.Tokens.ModalShadow,
						}),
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
					isReady := hasCand && app.isDesktopUpdateReadyFor(cand.Release)
					isBusy := app.isDesktopUpdateDownloadingOrVerifying()
					isFailed := strings.TrimSpace(app.desktopUpdate.installErr) != "" || dl.Phase == protocol.UpdateDownloadPhaseFailed

					hostLabel := strings.TrimSpace(cand.HostName)
					if hostLabel == "" {
						hostLabel = cand.HostID
					}
					if hostLabel == "" {
						hostLabel = app.desktopUpdate.downloadHostName
					}

					var heading string
					switch {
					case app.desktopUpdate.installing:
						heading = m.DesktopUpdatePhaseInstalling()
					case dl.Phase == protocol.UpdateDownloadPhaseDownloading:
						heading = m.DesktopUpdateCardHeadingDownloading()
					case dl.Phase == protocol.UpdateDownloadPhaseVerifying:
						heading = m.DesktopUpdatePhaseVerifying()
					case isReady:
						heading = m.DesktopUpdateCardHeadingReady()
					default:
						heading = m.DesktopUpdateCardHeadingAvailable()
					}

					metaParts := make([]string, 0, 3)
					if hostLabel != "" {
						metaParts = append(metaParts, hostLabel)
					}
					if hasCand && cand.Release.SizeBytes > 0 {
						metaParts = append(metaParts, formatUpdateBytes(cand.Release.SizeBytes))
					}
					if hasCand {
						if shortCommit := shortUpdateCommit(cand.Release.GitCommit); shortCommit != "—" {
							metaParts = append(metaParts, shortCommit)
						}
					}

					badgeSVG, badgeInk := desktopUpdateSemanticIcon(spec, isReady, isFailed, !canInstall && hasCand)

					// Band 1: Header (36px semantic badge + aligned 2-line title/version & metadata + quiet × dismiss)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3)).Children(func() {
						app.renderUpdateBadgeTile(spec, 36, badgeSVG, badgeInk)

						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
								ui.Text(heading).
									Key("desktop-update-banner-title").
									Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.FixedLineHeight(19), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.Text))

								if hasCand {
									ui.Text(app.desktopVersionTransitionLabel(cand.Release)).
										Key("desktop-update-banner-version").
										Style(
											s.Font("monospace"),
											s.FontSize(11),
											s.FontWeight(s.Medium),
											s.NoShrink(true),
											s.TextColor(s.Palette.Text),
											s.Background(spec.Tokens.TrayBg),
											s.BorderWidth(1),
											s.BorderColor(spec.Tokens.HairlineBorder),
											s.Padding(1, SpaceTight),
											s.Radius(RadiusMD),
										)
								}
							})

							if len(metaParts) > 0 {
								ui.Text(strings.Join(metaParts, " · ")).
									Key("desktop-update-banner-meta").
									Style(s.Font("monospace"), s.FontSize(11), s.FixedLineHeight(15), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
							}
						})

						if !isBusy && !app.desktopUpdate.installing {
							ui.ButtonBase().Key("btn-desktop-update-banner-dismiss").
								Role(ui.RoleButton).
								Label(m.DesktopUpdateActionDismiss()).
								Tooltip(m.DesktopUpdateActionDismiss()).
								KeepFocus().
								Style(
									s.Width(26),
									s.Height(26),
									s.Radius(RadiusMD),
									s.Align(s.Center),
									s.Justify(s.Center),
									s.NoShrink(true),
									s.Cursor(s.CursorPointer),
									transitionInteractiveColors().attr(),
									s.Hover(s.Background(spec.Tokens.SecondaryBtnBg)),
									s.Pressed(s.Background(spec.Tokens.SecondaryBtnHover)),
								).
								OnClick(func() {
									app.dismissDesktopUpdateBanner()
								}).
								Children(func() {
									ui.Icon(iconX).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
								})
						}
					})

					// Band 2: Contextual Body (release notes, progress telemetry, verified summary, or alert callout)
					if isBusy {
						app.renderUpdateProgressBlock(spec, m, dl, "desktop-update-banner")
					} else if isReady && !app.desktopUpdate.installing {
						ui.Row().Key("desktop-update-banner-verified").
							Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).
							Children(func() {
								ui.Icon(iconCircleCheck).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(spec.BadgeSuccess))
								ui.Text(m.DesktopUpdateCardVerifiedSubtitle()).
									Style(s.FontSize(11.5), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
							})
					} else if hasCand && !app.desktopUpdate.installing {
						if notes := strings.TrimSpace(cand.Release.Notes); notes != "" {
							ui.Box().Key("desktop-update-banner-notes").
								Style(
									s.Width(s.Fill),
									s.Background(spec.Tokens.TrayBg),
									s.Radius(RadiusLG),
									s.Padding(Space2, SpaceSnug),
								).
								Children(func() {
									ui.Text(notes).Style(
										s.FontSize(12),
										s.TextColor(s.Palette.TextMuted),
									)
								})
						}
					}

					if errMsg := strings.TrimSpace(app.desktopUpdate.installErr); errMsg != "" {
						app.renderUpdateCallout("desktop-update-banner-err", spec.BadgeDeletion, errMsg, true)
					} else if dl.Phase == protocol.UpdateDownloadPhaseFailed && strings.TrimSpace(dl.ErrorMessage) != "" {
						app.renderUpdateCallout("desktop-update-banner-dl-err", spec.BadgeDeletion, dl.ErrorMessage, true)
					} else if !canInstall && hasCand && !app.desktopUpdate.installing {
						app.renderUpdateCallout("desktop-update-banner-blocked", spec.BadgeWarning, app.localizedInstallBlockedHint(m, target), false)
					}

					// Band 3: Footer Action Bar (quiet Details link flush-left + monochrome primary CTA on right)
					if !app.desktopUpdate.installing {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(Space2)).Children(func() {
							ui.ButtonBase().Key("btn-desktop-update-banner-details").
								Role(ui.RoleButton).
								Label(m.DesktopUpdateActionDetails()).
								KeepFocus().
								Style(
									s.Padding(SpaceTight, SpaceSnug),
									s.Radius(RadiusLG),
									s.Cursor(s.CursorPointer),
									transitionInteractiveColors().attr(),
									s.Background(spec.Tokens.TrayBg),
									s.Hover(s.Background(spec.Tokens.SecondaryBtnBg)),
									s.Pressed(s.Background(spec.Tokens.SecondaryBtnHover)),
								).
								OnClick(func() {
									app.openSettings(settingsPageAbout)
								}).
								Children(func() {
									ui.Text(m.DesktopUpdateActionDetails()).Style(
										s.FontSize(12),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.TextMuted),
									)
								})

							ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space2)).Children(func() {
								switch {
								case isBusy:
									app.renderUpdateSecondaryActionBtn(spec, "btn-desktop-update-banner-cancel", m.DesktopUpdateActionCancel(), false, func() {
										app.cancelDesktopUpdateDownload()
									})
								case isReady:
									app.renderUpdatePrimaryActionBtn(spec, "btn-desktop-update-banner-install", m.DesktopUpdateActionInstallRestart(), iconRefreshCw, !canInstall, func() {
										app.installDesktopUpdateAndRestartAsync()
									})
								case hasCand:
									primaryLabel := m.DesktopUpdateActionDownload()
									if dl.Phase == protocol.UpdateDownloadPhaseFailed {
										primaryLabel = m.DesktopUpdateActionRetry()
									}
									app.renderUpdatePrimaryActionBtn(spec, "btn-desktop-update-banner-download", primaryLabel, iconAppUpdate, false, func() {
										app.startDesktopUpdateDownloadAsync()
									})
								}
							})
						})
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
			Style(s.Width(s.Fill), s.Padding(14, Space4), s.Gap(Space3)).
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
					isReady := hasCand && app.isDesktopUpdateReadyFor(cand.Release)
					isBusy := app.isDesktopUpdateDownloadingOrVerifying()
					isFailed := strings.TrimSpace(app.desktopUpdate.installErr) != "" || dl.Phase == protocol.UpdateDownloadPhaseFailed

					badgeSVG, badgeInk := desktopUpdateSemanticIcon(spec, isReady || !hasCand, isFailed, !canInstall && hasCand)
					if !hasCand && !isFailed {
						badgeSVG = iconCircleCheck
						badgeInk = spec.BadgeSuccess
					}

					// Header row: semantic badge + title + status pill + tactile actions
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).Children(func() {
						ui.Row().Style(s.Grow(1), s.MinWidth(220), s.Align(s.Center), s.Gap(SpaceSnug), s.Wrap(true)).Children(func() {
							app.renderUpdateBadgeTile(spec, 34, badgeSVG, badgeInk)

							ui.Row().Style(s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
								ui.Text(m.DesktopUpdateCardTitle()).
									Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))

								pillText := m.DesktopUpdateUpToDate()
								pillFg := spec.BadgeSuccess
								pillBg := spec.BadgeSuccess.Alpha(0.14)
								if isReady {
									pillText = m.DesktopUpdateCardHeadingReady()
									pillFg = spec.BadgeSuccess
									pillBg = spec.BadgeSuccess.Alpha(0.14)
								} else if hasCand {
									pillText = m.DesktopUpdateAvailablePill()
									pillFg = s.Palette.Accent
									pillBg = s.Palette.Accent.Alpha(0.14)
								}
								ui.Text(pillText).Key("desktop-self-update-pill").Style(
									s.FontSize(11), s.FontWeight(s.Bold),
									s.TextColor(pillFg), s.Background(pillBg),
									s.Padding(2, Space2), s.Radius(RadiusPill),
								)
							})
						})

						ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
							checkDisabled := app.desktopUpdate.checkingAll || app.desktopUpdate.installing || app.pool == nil
							checkLabel := m.DesktopUpdateActionCheckAll()
							if app.desktopUpdate.checkingAll {
								checkLabel = m.SettingsUpdatesChecking()
							}
							app.renderUpdateSecondaryActionBtn(spec, "btn-desktop-update-check-all", checkLabel, checkDisabled, func() {
								app.checkAllHostsDesktopUpdatesAsync()
							})

							switch {
							case app.desktopUpdate.installing:
								app.renderUpdatePrimaryActionBtn(spec, "btn-desktop-update-installing", m.DesktopUpdatePhaseInstalling(), iconAppUpdate, true, nil)
							case isBusy:
								app.renderUpdateSecondaryActionBtn(spec, "btn-desktop-update-cancel", m.DesktopUpdateActionCancel(), false, func() {
									app.cancelDesktopUpdateDownload()
								})
							case isReady:
								app.renderUpdatePrimaryActionBtn(spec, "btn-desktop-update-install", m.DesktopUpdateActionInstallRestart(), iconRefreshCw, !canInstall, func() {
									app.installDesktopUpdateAndRestartAsync()
								})
							case hasCand:
								btnLabel := m.DesktopUpdateActionDownload()
								if dl.Phase == protocol.UpdateDownloadPhaseFailed {
									btnLabel = m.DesktopUpdateActionRetry()
								}
								app.renderUpdatePrimaryActionBtn(spec, "btn-desktop-update-download", btnLabel, iconAppUpdate, false, func() {
									app.startDesktopUpdateDownloadAsync()
								})
							}
						})
					})

					// Recessed key-value build metadata panel (symmetric with Mobile Settings card)
					ui.Column().Key("desktop-self-update-meta-tray").
						Style(
							s.Width(s.Fill),
							s.Background(spec.Tokens.TrayBg),
							s.Radius(RadiusLG),
							s.Padding(SpaceSnug, Space3),
							s.Gap(SpaceTight),
						).
						Children(func() {
							renderKV := func(label, val, valKey string, valColor s.Color, bold bool) {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(Space3), s.Wrap(true)).Children(func() {
									ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									valAttrs := []s.Attr{
										s.Font("monospace"),
										s.FontSize(12),
										s.TextColor(valColor),
									}
									if bold {
										valAttrs = append(valAttrs, s.FontWeight(s.Semibold))
									}
									t := ui.Text(val).Style(valAttrs...)
									if valKey != "" {
										t.Key(valKey)
									}
								})
							}

							renderKV(m.DesktopUpdateCurrentBuild(), app.desktopCurrentBuildDisplay(), "desktop-self-update-current", spec.UI.Text, false)

							if hasCand {
								hostLabel := strings.TrimSpace(cand.HostName)
								if hostLabel == "" {
									hostLabel = cand.HostID
								}
								latestParts := []string{formatUpdateVersionLabel(cand.Release)}
								if cand.Release.SizeBytes > 0 {
									latestParts = append(latestParts, formatUpdateBytes(cand.Release.SizeBytes))
								}
								if shortCommit := shortUpdateCommit(cand.Release.GitCommit); shortCommit != "—" {
									latestParts = append(latestParts, shortCommit)
								}
								renderKV(m.DesktopUpdateLatestBuild(), strings.Join(latestParts, " · "), "desktop-self-update-latest", spec.UI.Accent, true)
								if hostLabel != "" {
									renderKV(m.DesktopUpdateSourceHost(), hostLabel, "desktop-self-update-host", spec.UI.Text, false)
								}
								if otaURL := strings.TrimSpace(cand.UpdatesURL); otaURL != "" && cand.Release.Source == protocol.UpdateSourceExternalManifest {
									renderKV(m.SettingsUpdatesSourceLabel(), otaURL, "desktop-self-update-ota-url", spec.UI.TextMuted, false)
								}
								if shortSHA := shortUpdateSHA256(cand.Release.SHA256); shortSHA != "—" {
									renderKV("SHA-256", shortSHA, "desktop-self-update-sha", spec.UI.TextMuted, false)
								}
								if notes := strings.TrimSpace(cand.Release.Notes); notes != "" {
									ui.Text(notes).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								}
							}
						})

					// Progress telemetry bar while downloading / verifying
					if isBusy {
						app.renderUpdateProgressBlock(spec, m, dl, "desktop-self-update")
					} else if isReady {
						ui.Row().Key("desktop-self-update-ready-note").
							Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).
							Children(func() {
								ui.Icon(iconCircleCheck).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(spec.BadgeSuccess))
								ui.Text(m.DesktopUpdateCardVerifiedSubtitle()).
									Style(s.FontSize(12), s.TextColor(spec.BadgeSuccess))
							})
					}

					// Non-writable / dev-build guidance
					if !canInstall {
						app.renderUpdateCallout("desktop-self-update-blocked-hint", spec.BadgeWarning, app.localizedInstallBlockedHint(m, target), false)
					}

					// Status / error feedback
					if errMsg := strings.TrimSpace(app.desktopUpdate.installErr); errMsg != "" {
						app.renderUpdateCallout("desktop-self-update-install-err", spec.BadgeDeletion, errMsg, true)
					} else if dl.Phase == protocol.UpdateDownloadPhaseFailed && strings.TrimSpace(dl.ErrorMessage) != "" {
						app.renderUpdateCallout("desktop-self-update-dl-err", spec.BadgeDeletion, dl.ErrorMessage, true)
					} else if app.desktopUpdate.checkAllErr != "" {
						app.renderUpdateCallout("desktop-self-update-check-err", spec.BadgeDeletion, app.desktopUpdate.checkAllErr, true)
					} else if app.desktopUpdate.checkAllStatus != "" {
						ui.Text(app.desktopUpdate.checkAllStatus).
							Key("desktop-self-update-check-status").
							Style(s.FontSize(12), s.TextColor(spec.BadgeSuccess))
					}
				})
			})
	})
}
