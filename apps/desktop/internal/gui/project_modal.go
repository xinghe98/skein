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
	if app.headless || app.win == nil {
		return "", errNativeDialogUnavailable
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      app.win,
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
	return app.securityAlert != nil || app.projectModalOpen
}

func (app *App) openProjectModal(auto bool) {
	if app.securityAlert != nil {
		return
	}
	if auto {
		if app.projectModalDismissedEmpty || app.settingsOpen || app.projectModalOpen {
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
	app.pickerOpen = false
	app.pickerWasOpen = false
	app.commandOpen = false
	app.commandWasFocused = false
	app.commandErr = ""
	app.closeComposerNonModalPopovers()

	app.projectModalOpen = true
	app.openProjModalErr = ""
	app.openProjFocusPending = true
	app.openProjTargetHostID = app.defaultProjectTargetHostID()
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeOpenProjectModal(userDismissed bool) {
	if !app.projectModalOpen {
		return
	}
	app.projectModalOpen = false
	app.openProjModalErr = ""
	if userDismissed && len(app.projects) == 0 {
		app.projectModalDismissedEmpty = true
	}
	if app.settingsOpen {
		app.vim.SetMode(vim.ModeOverlay)
		app.vim.SetContext(vim.CtxOverlay)
		app.modalRootHandle.Focus()
		return
	}
	app.returnToNormalFocus(app.restoredOverlayContext())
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
			if hs.Host.ID == app.openProjTargetHostID {
				return hs
			}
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
	if draft := strings.TrimSpace(app.openProjDraft); draft != "" {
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
		return
	}
	if app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID) {
		app.openProjModalErr = app.msgs().ProjectLocalHostDisconnectedHint()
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
			return
		}
	}

	app.openProjModalErr = ""

	if app.pool != nil {
		hid := app.resolvePoolHostID(targetHost.Host.ID)
		if hid == "" || !app.hasLivePoolHost(hid) {
			app.openProjModalErr = m.RemoteHostDisconnectedErr()
			return
		}
		name := filepath.Base(targetPath)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = targetPath
		}
		app.openProjInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			opened, err := app.pool.OpenProject(ctx, hid, targetPath, name)
			if err == nil {
				app.refreshHostWorkspace(app.bgCtx, hid)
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
		}()
		return
	}

	// Headless / offline mode without a live daemon pool: verify Git repository locally.
	if localTarget && !hasGitDirectoryInAncestors(targetPath) {
		app.openProjModalErr = m.ProjectErrNotGitRepo()
		return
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
		ID:            fmt.Sprintf("proj-local-%d", app.nextMsgID),
		HostID:        targetHost.Host.ID,
		Name:          name,
		HostCapsule:   capsule,
		RootPath:      targetPath,
		DefaultBranch: "main",
	}
	app.projects = append(app.projects, pg)
	app.selectedProjIdx = len(app.projects) - 1
	app.selectedProjectID = pg.ID
	app.openProjDraft = ""
	app.openProjModalErr = ""
	app.projectModalOpen = false
	app.projectModalDismissedEmpty = false
	app.settingsOpen = false
	app.createNewThread(len(app.projects) - 1)
	app.returnToNormalFocus(vim.CtxTimeline)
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
	app.projectModalOpen = false
	app.openProjModalErr = ""
	app.settingsOpen = false
	for i, item := range app.projects {
		if item.ID == pg.ID {
			app.selectProject(i)
			break
		}
	}
	app.returnToNormalFocus(vim.CtxTimeline)
}

func (app *App) renderOpenProjectModal(c *ui.Context, spec ThemeSpec) {
	if !app.projectModalOpen || app.securityAlert != nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	hosts := app.availableProjectHosts()
	targetHost := app.selectedProjectTargetHost()
	localTarget := isLocalHostState(targetHost)
	localDisconnected := localTarget && app.pool != nil && !app.hasLivePoolHost(targetHost.Host.ID)
	browseDisabled := !localTarget || localDisconnected || app.browseDirInFlight || app.openProjInFlight
	busy := app.openProjInFlight || app.browseDirInFlight

	// Layer 1: Full-screen scrim swallowing pointer events, NEVER auto-dismissing on backdrop click,
	// and NEVER registering HandleInput so modal-internal ui.Scroll handles wheel events normally.
	ui.Overlay(c, func() {
		scrim := ui.Box(c.Key("open-project-modal-scrim")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Modal().
			Background(spec.Tokens.BackdropScrim).
			Padding(Space5).
			Transition(transitionModalBackdrop()).
			OnClick(func() {})
		if scrim.OverlayShortcut(0, ui.KeyEscape) && !busy {
			app.closeOpenProjectModal(true)
		}
		scrim.Children(func() {
				panel := ui.Column(c.Key("open-project-modal-panel")).
					Role(ui.RoleDialog).
					Label(m.ProjectModalTitle()).
					Width(560).
					MaxWidthPercent(92).
					MaxHeightPercent(88).
					Padding(20).
					Gap(Space4).
					Background(spec.ComposerBg).
					Border(1, spec.Tokens.HairlineBorder).
					Radius(RadiusCard).
					Shadow(0, 14, 36, 0, spec.Tokens.ModalShadow).
					OnClick(func() {})
				animateModalPanelEnter(c, panel).
					Children(func() {
						// Tier 1: Modal Header with explicit close button (×)
						ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, m.ProjectModalTitle()).
									FontSize(16).
									Bold().
									TextColor(t.Text)
								ui.Text(c, m.ProjectModalSubtitle()).
									FontSize(12).
									TextColor(t.TextMuted)
							})
							closeBtn := ui.Button(c.Key("btn-project-modal-close"), "✕").
								Role(ui.RoleButton).
								Label(m.CommonClose()).
								MinWidth(32).
								MinHeight(32).
								Disabled(busy).
								TextColor(t.TextMuted).
								Padding(4, 8).
								Transition(transitionInteractiveColors())
							if closeBtn.Hovered() {
								closeBtn.Background(t.SurfaceHover).TextColor(t.Text)
							}
							if closeBtn.Clicked() && !busy {
								app.closeOpenProjectModal(true)
							}
						})

						// Target Host Selector (when multiple hosts exist)
						if len(hosts) > 1 {
							ui.Row(c.Key("project-target-host-row")).
								FillWidth().
								AlignItems(ui.Center).
								Gap(8).
								Wrap().
								Children(func() {
									ui.Text(c, m.ProjectTargetHostLabel()).
										FontSize(12).
										Bold().
										TextColor(t.TextMuted)
									ui.Row(c.Key("project-host-group")).
										Role(ui.RoleRadioGroup).
										Gap(6).
										Wrap().
										Children(func() {
											for _, hs := range hosts {
												hs := hs
												selected := hs.Host.ID == targetHost.Host.ID
												lbl := formatHostCapsule(hs)
												if lbl == "" {
													lbl = hs.Host.Name
												}
												btn := ui.Button(c.Key("project-host-"+hs.Host.ID), lbl).
													Role(ui.RoleRadio).
													Checked(selected).
													Disabled(busy).
													Padding(3, 10).
													Transition(transitionInteractiveColors())
												if selected {
													btn.Background(t.SurfaceHover).Border(1, t.Accent).TextColor(t.Text)
												}
												if btn.Clicked() && !busy {
													app.openProjTargetHostID = hs.Host.ID
													app.openProjModalErr = ""
												}
											}
										})
								})
						}

						// Tier 2: Primary Entry Card — Open from Local Computer
						ui.Column(c.Key("project-local-card")).
							FillWidth().
							Padding(14, 16).
							Gap(8).
							Background(t.Surface).
							Border(1, t.Border).
							Radius(10).
							Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Wrap().Children(func() {
									ui.Column(c).Grow(1).MinWidth(200).Gap(2).Children(func() {
										ui.Text(c, m.ProjectBrowseLocalTitle()).
											FontSize(13).
											Bold().
											TextColor(t.Text)
										ui.Text(c, m.ProjectBrowseLocalDesc()).
											FontSize(12).
											TextColor(t.TextMuted)
									})
									browseLbl := m.ProjectBrowseLocalBtn()
									if app.browseDirInFlight {
										browseLbl = m.ProjectBrowsingBtn()
									}
									if ui.PrimaryButton(c.Key("btn-browse-local-folder"), browseLbl).
										Disabled(browseDisabled).
										Padding(6, 14).
										Clicked() && !browseDisabled {
										app.triggerBrowseLocalDirectory()
									}
								})
								if !localTarget {
									ui.Text(c, m.ProjectRemoteHostBrowseHint()).
										FontSize(11).
										TextColor(t.TextMuted)
								} else if localDisconnected {
									ui.Text(c, m.ProjectLocalHostDisconnectedHint()).
										FontSize(11).
										TextColor(spec.BadgeWarning)
								}
							})

						// Tier 3: Existing / Opened Projects (wrapped in ui.Scroll so wheel scrolling works cleanly)
						if len(app.projects) > 0 {
							ui.Column(c.Key("project-recent-section")).FillWidth().Gap(6).Children(func() {
								ui.Text(c, m.ProjectRecentSection()).
									FontSize(12).
									Bold().
									TextColor(t.TextMuted)
								ui.Scroll(c.Key("project-modal-recent-scroll")).
									FillWidth().
									MaxHeight(160).
									Background(t.Surface).
									Border(1, t.Border).
									Radius(10).
									Padding(4).
									Children(func() {
										ui.Column(c).FillWidth().Gap(2).Children(func() {
											for _, pg := range app.projects {
												pg := pg
												row := ui.Row(c.Key("project-modal-item-"+pg.ID)).
													Role(ui.RoleButton).
													Label(pg.Name).
													Focusable().
													FillWidth().
													AlignItems(ui.Center).
													Gap(8).
													Padding(7, 10).
													Radius(6).
													Cursor(ui.CursorPointer).
													Transition(transitionInteractiveColors())
												if row.Hovered() {
													row.Background(t.SurfaceHover)
												}
												if row.Clicked() && !busy {
													app.focusProject(pg)
												}
												row.Children(func() {
													ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
														ui.Text(c, pg.Name).
															FontSize(13).
															Bold().
															SingleLine().
															TextColor(t.Text)
														if pg.RootPath != "" {
															ui.Text(c, pg.RootPath).
																FontSize(11).
																SingleLine().
																TruncateMiddle().
																MinWidth(0).
																Tooltip(pg.RootPath).
																TextColor(t.TextMuted)
														}
													})
													ui.Text(c, "["+pg.HostCapsule+"]").
														FontSize(11).
														TextColor(t.TextMuted).
														Background(spec.SidebarBg).
														Padding(2, 6).
														Radius(4)
													ui.Text(c, "→").FontSize(12).TextColor(t.TextMuted)
												})
											}
										})
									})
							})
						}

						// Tier 4: Manual Path Input + Inline RoleAlert Error + Footer Buttons
						ui.Column(c.Key("project-manual-section")).FillWidth().Gap(8).Children(func() {
							ui.Text(c, m.ProjectManualPathLabel()).
								FontSize(12).
								Bold().
								TextColor(t.TextMuted)
							inp := ui.TextInput(c.Key("open-project-manual-input"), &app.openProjDraft).
								Bind(&app.openProjHandle).
								Placeholder(m.ProjectManualPathPlaceholder(platformPathExample())).
								Label(m.ProjectManualPathLabel()).
								FillWidth().
								OnTextKey(func(k ui.TextKey) bool {
									if k.Key == ui.KeyEscape && k.Mods == 0 {
										if !busy {
											app.closeOpenProjectModal(true)
										}
										return true
									}
									if k.Key == ui.KeyEnter && k.Mods == 0 {
										app.openProjDraft = k.Text()
										app.submitOpenProject(app.openProjDraft)
										return true
									}
									return false
								})
							if app.openProjFocusPending {
								app.openProjFocusPending = false
								app.openProjHandle.Focus(c)
							}
							if inp.Changed() {
								app.openProjModalErr = ""
							}

							if app.openProjModalErr != "" {
								ui.Row(c.Key("project-modal-error")).
									Role(ui.RoleAlert).
									FillWidth().
									Padding(8, 10).
									Gap(8).
									AlignItems(ui.Center).
									Background(spec.BadgeDeletion.Alpha(0.10)).
									Border(1, spec.BadgeDeletion.Alpha(0.60)).
									Radius(8).
									Transition(transitionInlineBanner()).
									Children(func() {
										ui.Text(c, "⚠ "+app.openProjModalErr).
											FontSize(12).
											TextColor(spec.BadgeDeletion).
											Grow(1).
											MinWidth(0)
									})
							}
						})

						// Footer Actions: Cancel + Open Project
						ui.Row(c).FillWidth().Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
							if ui.Button(c.Key("btn-project-modal-cancel"), m.CommonCancel()).
								Disabled(busy).
								Padding(6, 14).
								Clicked() && !busy {
								app.closeOpenProjectModal(true)
							}
							submitLbl := m.EmptyWorkspaceOpenProject()
							if app.openProjInFlight {
								submitLbl = m.ProjectOpeningBtn()
							}
							canSubmit := strings.TrimSpace(app.openProjDraft) != "" && !busy
							if ui.PrimaryButton(c.Key("btn-project-modal-submit"), submitLbl).
								Disabled(!canSubmit).
								Padding(6, 16).
								Clicked() && canSubmit {
								app.submitOpenProject(app.openProjDraft)
							}
						})
					})
			})
	})
}

func (m_app *App) renderZeroProjectEmptyState(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := m_app.msgs()

	ui.Column(c.Key("empty-landing-pane")).
		Fill().
		Center().
		Padding(24).
		Children(func() {
			if m_app.isBootConnecting() {
				ui.Column(c.Key("boot-connecting-card")).
					Width(420).
					MaxWidthPercent(92).
					Padding(28, 32).
					Gap(10).
					AlignItems(ui.Center).
					Background(t.Surface).
					Border(1, t.Border).
					Radius(12).
					Children(func() {
						ui.Text(c, m.BootConnectingTitle()).
							FontSize(15).
							Bold().
							TextColor(t.Text)
					})
				return
			}

			ui.Column(c.Key("empty-landing-card")).
				Width(460).
				MaxWidthPercent(92).
				Padding(28, 32).
				Gap(14).
				Background(t.Surface).
				Border(1, t.Border).
				Radius(12).
				Children(func() {
					ui.Text(c, m.EmptyLandingTitle()).
						FontSize(16).
						Bold().
						TextColor(t.Text)
					ui.Text(c, m.EmptyLandingBody()).
						FontSize(13).
						TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() {
						if ui.PrimaryButton(c.Key("btn-empty-open-project"), m.EmptyLandingOpenBtn()).
							Padding(7, 16).
							Clicked() {
							m_app.openProjectModal(false)
						}
						if ui.Button(c.Key("btn-empty-open-settings"), m.EmptyLandingSettingsBtn()).
							Padding(7, 14).
							Clicked() {
							m_app.openSettings(settingsPageGeneral)
						}
					})
				})
		})
}
