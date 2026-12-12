package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

var errNativeDialogUnavailable = errors.New("native directory chooser is unavailable in headless mode")

// DirectoryDialogOptions configures the native OS folder chooser.
type DirectoryDialogOptions struct {
	Title       string
	DefaultPath string
	ButtonLabel string
}

// DirectoryPickerFunc opens a directory chooser and returns ("", nil) when canceled.
type DirectoryPickerFunc func(ctx context.Context, opts DirectoryDialogOptions) (string, error)

// SetDirectoryPicker overrides the OS directory chooser (useful for headless testing).
func (app *App) SetDirectoryPicker(fn DirectoryPickerFunc) {
	app.directoryPicker = fn
}

func (app *App) defaultDirectoryPicker(ctx context.Context, opts DirectoryDialogOptions) (string, error) {
	win := app.window()
	if app.headless || win == nil {
		return "", errNativeDialogUnavailable
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      win,
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		ButtonLabel: opts.ButtonLabel,
		Directory:   true,
		Multiple:    false,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (app *App) isStrictModalOpen() bool {
	return app.securityAlert != nil || ensureBool(&app.projectModalOpen).Peek() || ensureBool(&app.deleteConfirmOpen).Peek()
}

func (app *App) openProjectModal(auto bool) {
	if app.securityAlert != nil {
		return
	}
	if auto {
		if app.projectModalDismissedEmpty || app.settingsOpen || ensureBool(&app.projectModalOpen).Peek() {
			return
		}
	} else {
		app.projectModalDismissedEmpty = false
	}

	if !app.settingsOpen {
		app.capturePrevOverlayContext()
	}

	// Dismiss transient non-security overlays without breaking Settings if opened from Settings -> Projects.
	app.cancelComposerFocusPending()
	app.cancelWhichKeyTimer()
	app.forceWhichKey = false
	if app.vim != nil {
		app.vim.ClearPending()
	}
	if app.flashRuntime != nil && app.flashActive {
		_, _ = app.flashRuntime.HandleKey("<Esc>")
	}
	app.flashActive = false
	ensureBool(&app.pickerOpen).Set(false)
	ensureBool(&app.archivedModalOpen).Set(false)
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.closeComposerNonModalPopovers()
	ensureBool(&app.projectModalOpen).Set(true)
	app.openProjModalErr = ""
	app.openProjFocusPending = true
	app.openProjTargetHostID = app.defaultProjectTargetHostID()
	app.openProjProfile = protocol.WorkspaceProfileAuto
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyShell()
	app.notifyVim()
}

func (app *App) closeOpenProjectModal(userDismissed bool) {
	if !ensureBool(&app.projectModalOpen).Peek() {
		return
	}
	ensureBool(&app.projectModalOpen).Set(false)
	app.openProjModalErr = ""
	if userDismissed && len(app.projects) == 0 {
		app.projectModalDismissedEmpty = true
	}
	if app.settingsOpen {
		app.vim.SetMode(vim.ModeOverlay)
		app.vim.SetContext(vim.CtxOverlay)
		app.modalRootHandle.Focus()
		app.notifyOverlay()
		app.notifyShell()
		app.notifyVim()
		return
	}
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) availableProjectHosts() []client.HostState {
	hosts := app.effectiveHosts()
	if len(hosts) == 0 {
		phase := client.PhaseLive
		connected := true
		if app.pool != nil {
			phase = client.PhaseDisconnected
			connected = false
		}
		return []client.HostState{
			{
				Host: protocol.HostInfo{
					ID:        "host-local",
					Name:      "local",
					Mode:      protocol.TransportLocal,
					Address:   "127.0.0.1",
					Connected: connected,
				},
				ActiveMode: protocol.TransportLocal,
				Phase:      phase,
			},
		}
	}
	return hosts
}

func isLocalHostState(hs client.HostState) bool {
	if hs.ActiveMode == protocol.TransportLocal || hs.Host.Mode == protocol.TransportLocal {
		return true
	}
	if hs.ActiveMode == "" && hs.Host.Mode == "" && (hs.Host.ID == "host-local" || strings.EqualFold(hs.Host.Name, "local")) {
		return true
	}
	return false
}

func (app *App) defaultProjectTargetHostID() string {
	hosts := app.availableProjectHosts()
	for _, hs := range hosts {
		if isLocalHostState(hs) && !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs.Host.ID
		}
	}
	for _, hs := range hosts {
		if !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs.Host.ID
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) {
			return hs.Host.ID
		}
	}
	if len(hosts) > 0 {
		return hosts[0].Host.ID
	}
	return "host-local"
}

func (app *App) selectedProjectTargetHost() client.HostState {
	hosts := app.availableProjectHosts()
	if app.openProjTargetHostID != "" {
		for _, hs := range hosts {
			if hs.Host.ID == app.openProjTargetHostID && !app.isHostConnectingOrSyncing(hs.Host.ID) {
				return hs
			}
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) && !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs
		}
	}
	for _, hs := range hosts {
		if !app.isHostConnectingOrSyncing(hs.Host.ID) {
			return hs
		}
	}
	for _, hs := range hosts {
		if isLocalHostState(hs) {
			return hs
		}
	}
	return hosts[0]
}

func (app *App) deriveBrowseStartDir() string {
	if draft := strings.TrimSpace(ensureString(&app.openProjDraft).Peek()); draft != "" {
		clean := filepath.Clean(draft)
		if info, err := os.Stat(clean); err == nil {
			if info.IsDir() {
				return clean
			}
			return filepath.Dir(clean)
		}
		parent := filepath.Dir(clean)
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
	}
	for _, pg := range app.projects {
		if pg.RootPath != "" && (pg.HostCapsule == "local" || pg.HostID == "host-local") {
			parent := filepath.Dir(filepath.Clean(pg.RootPath))
			if info, err := os.Stat(parent); err == nil && info.IsDir() {
				return parent
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return ""
}

func (app *App) triggerBrowseLocalDirectory() {
	if app.browseDirInFlight || app.openProjInFlight {
		return
	}
	targetHost := app.selectedProjectTargetHost()
	if !isLocalHostState(targetHost) {
		app.openProjModalErr = app.msgs().ProjectRemoteHostBrowseHint()
		app.notifyOverlay()
		return
	}
	if app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID) {
		app.openProjModalErr = app.msgs().ProjectLocalHostDisconnectedHint()
		app.notifyOverlay()
		return
	}

	pickerFn := app.directoryPicker
	if pickerFn == nil {
		pickerFn = app.defaultDirectoryPicker
	}

	m := app.msgs()
	opts := DirectoryDialogOptions{
		Title:       m.ProjectModalTitle(),
		DefaultPath: app.deriveBrowseStartDir(),
		ButtonLabel: m.EmptyWorkspaceOpenProject(),
	}

	app.browseDirInFlight = true
	app.openProjModalErr = ""
	app.notifyOverlay()
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		chosen, err := pickerFn(app.bgCtx, opts)
		if app.bgCtx.Err() != nil {
			return
		}
		app.poolMu.Lock()
		app.pendingBrowseDirDone = true
		app.pendingBrowseDirPath = chosen
		app.pendingBrowseDirErr = err
		app.poolMu.Unlock()
		app.invalidateUI()
	}()
}

func (app *App) submitOpenProject(rawPath string) {
	m := app.msgs()
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		app.openProjModalErr = m.ProjectErrEmptyPath()
		app.notifyOverlay()
		return
	}
	if app.openProjInFlight {
		return
	}

	targetHost := app.selectedProjectTargetHost()
	localTarget := isLocalHostState(targetHost)
	targetPath := trimmed
	if localTarget {
		targetPath = filepath.Clean(trimmed)
		info, err := os.Stat(targetPath)
		if err != nil || !info.IsDir() {
			app.openProjModalErr = m.ProjectErrNotDir(targetPath)
			app.notifyOverlay()
			return
		}
	}

	app.openProjModalErr = ""

	if app.pool != nil {
		hid := app.resolvePoolHostID(targetHost.Host.ID)
		if hid == "" || !app.hasLivePoolHost(hid) {
			app.openProjModalErr = m.RemoteHostDisconnectedErr()
			app.notifyOverlay()
			return
		}
		name := filepath.Base(targetPath)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = targetPath
		}
		chosenProfile := app.openProjProfile
		if !chosenProfile.Valid() {
			chosenProfile = protocol.WorkspaceProfileAuto
		}
		app.openProjInFlight = true
		app.notifyOverlay()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
			defer cancel()
			opened, err := app.pool.OpenProject(ctx, hid, targetPath, name)
			if err == nil && strings.TrimSpace(opened.ID) != "" && chosenProfile != "" && chosenProfile != protocol.WorkspaceProfileAuto {
				if updated, profErr := app.pool.SetProjectProfile(ctx, hid, opened.ID, chosenProfile); profErr == nil && updated.ID != "" {
					opened = updated
				}
			}
			app.poolMu.Lock()
			app.pendingOpenProjDone = true
			if err != nil {
				app.pendingOpenProjErr = app.localizeOpenProjectError(err)
			} else {
				app.pendingOpenProjSucceeded = true
				app.pendingOpenProjClearDraft = true
				app.pendingOpenProjID = opened.ID
				app.pendingOpenProjErr = ""
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
			if err == nil && strings.TrimSpace(opened.ID) != "" {
				app.refreshOpenedProjectAsync(hid, opened.ID)
			}
		}()
		return
	}

	// Headless / offline mode without a live daemon pool: accept both Git repositories
	// and plain folders (auto-detecting WorkspaceKind).
	wsKind := protocol.WorkspaceKindFolder
	defaultBranch := ""
	if !localTarget || hasGitDirectoryInAncestors(targetPath) {
		wsKind = protocol.WorkspaceKindGit
		defaultBranch = "main"
	}
	chosenProfile := app.openProjProfile
	if !chosenProfile.Valid() {
		chosenProfile = protocol.WorkspaceProfileAuto
	}

	name := filepath.Base(targetPath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = targetPath
	}
	app.nextMsgID++
	capsule := formatHostCapsule(targetHost)
	if capsule == "" {
		capsule = "local"
	}
	pg := &projectGroup{
		ID:               fmt.Sprintf("proj-local-%d", app.nextMsgID),
		HostID:           targetHost.Host.ID,
		Name:             name,
		HostCapsule:      capsule,
		RootPath:         targetPath,
		DefaultBranch:    defaultBranch,
		WorkspaceKind:    wsKind,
		WorkspaceProfile: chosenProfile,
	}
	app.projects = append(app.projects, pg)
	app.selectedProjIdx = len(app.projects) - 1
	app.selectedProjectID = pg.ID
	app.applyDefaultRightTabForProject(pg)
	ensureString(&app.openProjDraft).Set("")
	app.openProjModalErr = ""
	ensureBool(&app.projectModalOpen).Set(false)
	app.projectModalDismissedEmpty = false
	app.settingsOpen = false
	app.createNewThread(len(app.projects) - 1)
	app.returnToNormalFocus(vim.CtxTimeline)
	app.notifyWorkspace()
	app.notifyOverlay()
	app.notifyShell()
}

func (app *App) localizeOpenProjectError(err error) string {
	if err == nil {
		return ""
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.ErrorCode == protocol.ErrProjectNotFound ||
			strings.Contains(strings.ToLower(rpcErr.Message), "git repository") {
			return app.msgs().ProjectErrNotGitRepo()
		}
	}
	if strings.Contains(strings.ToLower(err.Error()), "git repository") {
		return app.msgs().ProjectErrNotGitRepo()
	}
	return app.localizeRPCError(err)
}

func hasGitDirectoryInAncestors(dir string) bool {
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

func platformPathExample() string {
	if runtime.GOOS == "windows" {
		return `C:\Users\name\repo`
	}
	return "~/projects/repo"
}

func (app *App) focusProject(pg *projectGroup) {
	if pg == nil {
		return
	}
	ensureBool(&app.projectModalOpen).Set(false)
	app.openProjModalErr = ""
	app.settingsOpen = false
	for i, item := range app.projects {
		if item.ID == pg.ID {
			app.selectProject(i)
			break
		}
	}
	app.returnToNormalFocus(vim.CtxTimeline)
	app.notifyOverlay()
	app.notifyShell()
	app.notifyWorkspace()
}

func (app *App) renderOpenProjectModal(_ ThemeSpec) {
	open := ensureBool(&app.projectModalOpen)
	onSignalFall(open, func() {
		app.openProjModalErr = ""
		if app.settingsOpen {
			app.vim.SetMode(vim.ModeOverlay)
			app.vim.SetContext(vim.CtxOverlay)
			app.modalRootHandle.Focus()
		} else if app.vim.Mode() == vim.ModeOverlay && !app.flashActive && app.securityAlert == nil {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifyOverlay()
		app.notifyShell()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		draftSig := ensureString(&app.openProjDraft)
		isBusy := func() bool {
			return app.openProjInFlight || app.browseDirInFlight
		}
		busyFn := func() bool {
			app.overlayRev.Get()
			return isBusy()
		}

		// Strict modal scrim: backdrop click swallows pointer events and NEVER auto-dismisses;
		// Escape is guarded while openProjInFlight || browseDirInFlight.
		backdrop.Key("open-project-modal-scrim").
			Style(
				s.Padding(Space5),
				transitionModalBackdrop().attr(),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.BackdropScrim
				}),
			).
			OnClick(func() {})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			if !isBusy() {
				app.closeOpenProjectModal(true)
			}
		})

		panel.Key("open-project-modal-panel").
			Role(ui.RoleDialog).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().ProjectModalTitle()
			}).
			Style(
				s.Width(560),
				s.MaxWidth(s.Percent(92)),
				s.MaxHeight(s.Percent(88)),
				s.Overflow(s.Scroll),
				s.Padding(16),
				s.Gap(SpaceSnug),
				s.BorderWidth(1),
				s.Radius(RadiusCard),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.ComposerBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			).
			OnClick(func() {})
		animateModalPanelEnter(panel)

		// Tier 1: Modal Header with explicit close button (×)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().ProjectModalTitle()
				}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().ProjectModalSubtitle()
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			closeBtn := ui.Button("✕").Key("btn-project-modal-close").
				Role(ui.RoleButton).
				Label(func() string {
					app.shellRev.Get()
					return app.msgs().CommonClose()
				}).
				Disabled(busyFn).
				Style(
					s.MinWidth(32),
					s.MinHeight(32),
					s.TextColor(s.Palette.TextMuted),
					s.Padding(4, 8),
					transitionInteractiveColors().attr(),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
					s.Pressed(s.Background(s.Palette.SurfaceHover)),
				)
			closeBtn.OnClick(func() {
				if !isBusy() {
					app.closeOpenProjectModal(true)
				}
			})
		})

		// Target Host Selector (when multiple hosts exist)
		ui.Dynamic(func() {
			app.overlayRev.Get()
			app.settingsRev.Get()
			app.shellRev.Get()
			hosts := app.availableProjectHosts()
			if len(hosts) <= 1 {
				return
			}
			m := app.msgs()
			targetHost := app.selectedProjectTargetHost()
			busy := isBusy()
			ui.Row().Key("project-target-host-row").
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).
				Children(func() {
					ui.Text(m.ProjectTargetHostLabel()).
						Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Row().Key("project-host-group").
						Role(ui.RoleRadioGroup).
						Style(s.Gap(6), s.Wrap(true)).
						Children(func() {
							for _, hs := range hosts {
								hs := hs
								hostConnecting := app.isHostConnectingOrSyncing(hs.Host.ID)
								selected := !hostConnecting && hs.Host.ID == targetHost.Host.ID
								lbl := formatHostCapsule(hs)
								if lbl == "" {
									lbl = hs.Host.Name
								}
								stateStyle := s.Hover(s.Background(s.Palette.SurfaceHover))
								if selected {
									stateStyle = s.Of(
										s.Background(s.Palette.SurfaceHover),
										s.BorderWidth(1),
										s.BorderColor(s.Palette.Accent),
										s.TextColor(s.Palette.Text),
									)
								}
								btn := ui.Button(lbl).Key("project-host-" + hs.Host.ID).
									Role(ui.RoleRadio).
									Checked(selected).
									Disabled(busy || hostConnecting).
									Style(
										s.Padding(3, 10),
										transitionInteractiveColors().attr(),
										stateStyle,
									)
								btn.OnClick(func() {
									if !isBusy() && !hostConnecting {
										app.openProjTargetHostID = hs.Host.ID
										app.openProjModalErr = ""
										app.notifyOverlay()
									}
								})
							}
						})
				})
		})

		// Workspace Profile Selector (Auto / Code / Office)
		ui.Row().Key("project-profile-row").
			Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).
			Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().WorkspaceProfileLabel()
				}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				ui.Dynamic(func() {
					app.overlayRev.Get()
					app.shellRev.Get()
					m := app.msgs()
					busy := isBusy()
					curProf := app.openProjProfile
					if !curProf.Valid() {
						curProf = protocol.WorkspaceProfileAuto
					}
					opts := []struct {
						id    protocol.WorkspaceProfile
						label string
					}{
						{protocol.WorkspaceProfileAuto, m.WorkspaceProfileAuto()},
						{protocol.WorkspaceProfileCode, m.WorkspaceProfileCode()},
						{protocol.WorkspaceProfileOffice, m.WorkspaceProfileOffice()},
					}
					ui.Row().Key("project-profile-group").Role(ui.RoleRadioGroup).Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, opt := range opts {
							opt := opt
							selected := curProf == opt.id
							stateStyle := s.Hover(s.Background(s.Palette.SurfaceHover))
							if selected {
								stateStyle = s.Of(
									s.Background(s.Palette.SurfaceHover),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Accent),
									s.TextColor(s.Palette.Text),
								)
							}
							btn := ui.Button(opt.label).Key("project-profile-" + string(opt.id)).
								Role(ui.RoleRadio).
								Checked(selected).
								Disabled(busy).
								Style(s.Padding(3, 10), transitionInteractiveColors().attr(), stateStyle)
							btn.OnClick(func() {
								if !isBusy() {
									app.openProjProfile = opt.id
									app.notifyOverlay()
								}
							})
						}
					})
				})
			})

		// Tier 2: Primary Entry Card — Open from Local Computer
		ui.Column().Key("project-local-card").
			Style(
				s.Width(s.Fill),
				s.Padding(10, 14),
				s.Gap(6),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(10),
			).
			Children(func() {
				browseDisabledFn := func() bool {
					app.overlayRev.Get()
					app.settingsRev.Get()
					app.shellRev.Get()
					targetHost := app.selectedProjectTargetHost()
					localTarget := isLocalHostState(targetHost)
					localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
					return !localTarget || localDisconnected || isBusy()
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(2)).Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseLocalTitle()
						}).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().ProjectBrowseLocalDesc()
						}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					ui.PrimaryButton(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						if app.browseDirInFlight {
							return app.msgs().ProjectBrowsingBtn()
						}
						return app.msgs().ProjectBrowseLocalBtn()
					}).Key("btn-browse-local-folder").
						Disabled(browseDisabledFn).
						Style(s.Padding(6, 14)).
						OnClick(func() {
							targetHost := app.selectedProjectTargetHost()
							localTarget := isLocalHostState(targetHost)
							localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
							if localTarget && !localDisconnected && !isBusy() {
								app.triggerBrowseLocalDirectory()
							}
						})
				})
				ui.Dynamic(func() {
					app.overlayRev.Get()
					app.settingsRev.Get()
					app.shellRev.Get()
					app.themeRev.Get()
					targetHost := app.selectedProjectTargetHost()
					localTarget := isLocalHostState(targetHost)
					localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
					if !localTarget {
						ui.Text(app.msgs().ProjectRemoteHostBrowseHint()).
							Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					} else if localDisconnected {
						spec := app.currentTheme()
						m := app.msgs()
						errDetail := app.localConnectErrorText()
						connecting := app.isLocalConnecting()
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Text(m.ProjectLocalHostDisconnectedHint()).
									Style(s.Grow(1), s.FontSize(11), s.TextColor(spec.BadgeWarning))
								ui.Button(m.RemoteReconnectAction()).
									Key("btn-project-modal-reconnect-local").
									Disabled(connecting).
									Style(
										s.FontSize(11),
										s.TextColor(spec.BadgeWarning),
										s.Background(spec.BadgeWarning.Alpha(0.14)),
										s.Padding(SpaceHair, SpaceTight),
										s.Radius(RadiusPill),
									).
									OnClick(func() {
										app.retryLocalConnect()
									})
							})
							if errDetail != "" {
								ui.Text(errDetail).
									Key("project-local-connect-err").
									Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
						})
					}
				})
			})

		// Tier 3: Existing / Opened Projects (wrapped in ui.ScrollView so wheel scrolling works cleanly)
		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			return len(app.projects) > 0
		}, func() {
			ui.Column().Key("project-recent-section").Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().ProjectRecentSection()
				}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				ui.ScrollView().Key("project-modal-recent-scroll").
					Style(
						s.Width(s.Fill),
						s.MaxHeight(104),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(10),
						s.Padding(4),
					).
					Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Dynamic(func() {
								app.sidebarRev.Get()
								app.themeRev.Get()
								app.shellRev.Get()
								spec := app.currentTheme()
								for _, pg := range app.projects {
									pg := pg
									row := ui.Row().Key("project-modal-item-"+pg.ID).
										Role(ui.RoleButton).
										Label(pg.Name).
										Focusable().
										Style(
											s.Width(s.Fill),
											s.Align(s.Center),
											s.Gap(8),
											s.Padding(7, 10),
											s.Radius(6),
											s.Cursor(s.CursorPointer),
											transitionInteractiveColors().attr(),
											s.Hover(s.Background(s.Palette.SurfaceHover)),
											s.Pressed(s.Background(s.Palette.SurfaceHover)),
										)
									row.OnClick(func() {
										if !isBusy() {
											app.focusProject(pg)
										}
									})
									row.Children(func() {
										renderProjectBadge(spec, pg.ID, pg.Name, pg.IconHash, pg.IconPNGBase64, 20, 20, 9, 0, 0)
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
											ui.Text(pg.Name).
												Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Text))
											if pg.RootPath != "" {
												ui.Text(pg.RootPath).
													Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
													TruncateMiddle().
													Tooltip(pg.RootPath)
											}
										})
										ui.Text("["+pg.HostCapsule+"]").
											Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Background(spec.SidebarBg), s.Padding(2, 6), s.Radius(4))
										ui.Text("→").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
								}
							})
						})
					})
			})
		})

		// Tier 4: Manual Path Input (kept mounted outside dynamic error banner) + Footer Buttons
		ui.Column().Key("project-manual-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				app.shellRev.Get()
				return app.msgs().ProjectManualPathLabel()
			}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			inp := ui.TextInput(draftSig).
				Placeholder(func() string {
					app.shellRev.Get()
					return app.msgs().ProjectManualPathPlaceholder(platformPathExample())
				}).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						if !isBusy() {
							app.closeOpenProjectModal(true)
						}
						return true
					}
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						draftSig.Set(k.Text())
						app.submitOpenProject(k.Text())
						return true
					}
					return false
				}).Key("open-project-manual-input").
				Ref(&app.openProjHandle).
				Label(func() string {
					app.shellRev.Get()
					return app.msgs().ProjectManualPathLabel()
				}).
				Style(s.Width(s.Fill))

			if app.openProjFocusPending {
				app.openProjFocusPending = false
				inp.AutoFocus()
			}
			ui.Watch(app.overlayRev.Get, func(_, _ uint64) {
				if app.openProjFocusPending && app.openProjHandle.Valid() {
					app.openProjFocusPending = false
					app.openProjHandle.Focus()
				}
			})
			inp.OnChange(func() {
				if app.openProjModalErr != "" {
					app.openProjModalErr = ""
					app.notifyOverlay()
				}
			})

			ui.Show(func() bool {
				app.overlayRev.Get()
				return app.openProjModalErr != ""
			}, func() {
				ui.Row().Key("project-modal-error").
					Role(ui.RoleAlert).
					Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Gap(8),
						s.Align(s.Center),
						s.BorderWidth(1),
						s.Radius(8),
						transitionInlineBanner().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return s.Of(
								s.Background(spec.BadgeDeletion.Alpha(0.10)),
								s.BorderColor(spec.BadgeDeletion.Alpha(0.60)),
							)
						}),
					).
					Children(func() {
						ui.Text(func() string {
							app.overlayRev.Get()
							return "⚠ " + app.openProjModalErr
						}).Style(
							s.FontSize(12),
							s.Grow(1),
							s.MinWidth(0),
							s.TextColor(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeDeletion
							}),
						)
					})
			})
		})

		// Footer Actions: Cancel + Open Project
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.Button(func() string {
				app.shellRev.Get()
				return app.msgs().CommonCancel()
			}).Key("btn-project-modal-cancel").
				Disabled(busyFn).
				Style(s.Padding(6, 14)).
				OnClick(func() {
					if !isBusy() {
						app.closeOpenProjectModal(true)
					}
				})
			ui.PrimaryButton(func() string {
				app.overlayRev.Get()
				app.shellRev.Get()
				if app.openProjInFlight {
					return app.msgs().ProjectOpeningBtn()
				}
				return app.msgs().EmptyWorkspaceOpenProject()
			}).Key("btn-project-modal-submit").
				Disabled(func() bool {
					app.overlayRev.Get()
					app.shellRev.Get()
					targetHost := app.selectedProjectTargetHost()
					return strings.TrimSpace(draftSig.Get()) == "" || isBusy() || app.isHostConnectingOrSyncing(targetHost.Host.ID)
				}).
				Style(s.Padding(6, 16)).
				OnClick(func() {
					targetHost := app.selectedProjectTargetHost()
					if strings.TrimSpace(draftSig.Peek()) != "" && !isBusy() && !app.isHostConnectingOrSyncing(targetHost.Host.ID) {
						app.submitOpenProject(draftSig.Peek())
					}
				})
		})
	})
}

func (m_app *App) renderZeroProjectEmptyState(_ ThemeSpec) {
	ui.Column().Key("empty-landing-pane").
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).
		Children(func() {
			ui.Show(func() bool {
				m_app.shellRev.Get()
				m_app.sidebarRev.Get()
				m_app.overlayRev.Get()
				return m_app.isBootConnecting()
			}, func() {
				c := ui.Current()
				animate := m_app.shouldAnimateThinkingIn(c)
				reduceMotion := c != nil && c.Preferences().ReduceMotion
				renderBootLoadingIndicator(
					"boot-connecting-loader",
					s.Palette.Accent,
					s.Palette.TextMuted,
					m_app.msgs().BootConnectingTitle(),
					animate,
					reduceMotion,
				)
			}, func() {
				ui.Column().Key("empty-landing-card").
					Style(
						s.Width(460),
						s.MaxWidth(s.Percent(92)),
						s.Padding(28, 32),
						s.Gap(14),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(12),
					).
					Children(func() {
						ui.Text(func() string {
							m_app.shellRev.Get()
							return m_app.msgs().EmptyLandingTitle()
						}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						ui.Text(func() string {
							m_app.shellRev.Get()
							return m_app.msgs().EmptyLandingBody()
						}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
							ui.PrimaryButton(func() string {
								m_app.shellRev.Get()
								return m_app.msgs().EmptyLandingOpenBtn()
							}).Key("btn-empty-open-project").Style(s.Padding(7, 16)).
								OnClick(func() {
									m_app.openProjectModal(false)
								})
							ui.Button(func() string {
								m_app.shellRev.Get()
								return m_app.msgs().EmptyLandingSettingsBtn()
							}).Key("btn-empty-open-settings").Style(s.Padding(7, 14)).
								OnClick(func() {
									m_app.openSettings(settingsPageGeneral)
								})
						})
					})
			})
		})
}
