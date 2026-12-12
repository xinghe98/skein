package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderSettingRowWideReading(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.wideReading, func() bool {
		app.settingsRev.Get()
		app.shellRev.Get()
		return app.wideReading
	})
	renderSettingsRow("wide-reading", m.SettingsRowWideReading(), m.SettingsRowWideReadingDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-wide-reading").
			Label(m.SettingsRowWideReading()).
			OnChange(func() { app.setWideReadingPreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowAutoApproveOffice(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.autoApproveSafeOfficeCommands, func() bool {
		app.settingsRev.Get()
		return app.autoApproveSafeOfficeCommands
	})
	renderSettingsRow("auto-approve-office", m.SettingsRowAutoApproveOffice(), m.SettingsRowAutoApproveOfficeDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-auto-approve-office").
			Label(m.SettingsRowAutoApproveOffice()).
			OnChange(func() { app.setAutoApproveSafeOfficePreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowBackupOfficeOverwrite(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.backupBeforeOfficeOverwrite, func() bool {
		app.settingsRev.Get()
		return app.backupBeforeOfficeOverwrite
	})
	renderSettingsRow("backup-office-overwrite", m.SettingsRowBackupOfficeOverwrite(), m.SettingsRowBackupOfficeOverwriteDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-backup-office").
			Label(m.SettingsRowBackupOfficeOverwrite()).
			OnChange(func() { app.setBackupBeforeOfficeOverwritePreference(sig.Peek()) })
	})
}

func (app *App) refreshOfficeToolchainAsync(force bool) {
	if app.pool == nil {
		return
	}
	hostID, _, _, _, _ := app.resolveWorkspaceScope()
	if hostID == "" {
		hostID = app.bestPairingHostID()
	}
	if hostID == "" || !app.hasLivePoolHost(hostID) {
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	if !force && app.officeToolchain != nil && app.officeToolchainHostID == resolvedHost {
		return
	}
	if app.officeToolchainLoading {
		return
	}
	app.officeToolchainLoading = true
	app.officeToolchainErr = ""
	app.notifySettings()

	app.bgWG.Add(1)
	go func(hid string, frc bool) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		report, err := app.pool.ProbeOfficeToolchain(ctx, hid, frc)
		out := &pendingToolchainOutcome{hostID: hid}
		if err != nil {
			out.err = err.Error()
		} else {
			repCopy := report
			out.report = &repCopy
		}
		app.officeMu.Lock()
		app.pendingOffice.toolchain = out
		app.officeMu.Unlock()
		app.invalidateUI()
	}(resolvedHost, force)
}

func (app *App) renderSettingBlockOfficeToolchain(_ ThemeSpec) {
	m := app.msgs()
	ui.Column().Key("settings-office-toolchain-card").
		Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(Space2)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
				ui.Text(m.SettingsSecOfficeToolchain()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1))
				ui.Button(m.SettingsToolchainRefresh()).Key("btn-settings-toolchain-refresh").
					Disabled(func() bool {
						app.settingsRev.Get()
						return app.officeToolchainLoading || app.pool == nil
					}).
					KeepFocus().
					Style(s.Padding(4, 10)).
					OnClick(func() {
						app.refreshOfficeToolchainAsync(true)
					})
			})

			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				curMsgs := app.msgs()

				if app.officeToolchainLoading && app.officeToolchain == nil {
					ui.Text(curMsgs.SettingsToolchainChecking()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				if app.officeToolchainErr != "" {
					ui.Text(app.officeToolchainErr).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
					return
				}
				rep := app.officeToolchain
				if rep == nil {
					ui.Text(curMsgs.SettingsToolchainOffline()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}

				renderToolBadge := func(available bool) {
					lbl := curMsgs.SettingsToolchainMissing()
					col := spec.BadgeWarning
					if available {
						lbl = curMsgs.SettingsToolchainAvailable()
						col = spec.BadgeSuccess
					}
					ui.Text(lbl).Style(
						s.FontSize(10.5),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(col),
						s.Background(col.Alpha(0.14)),
						s.Padding(2, 7),
						s.Radius(RadiusPill),
					)
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
					// Python runtime summary row
					pyDetail := rep.PythonVersion
					if pyDetail == "" && rep.PythonBinary != "" {
						pyDetail = rep.PythonBinary
					}
					ui.Row().Key("toolchain-row-python").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Padding(Space1, 0)).Children(func() {
						ui.Text("Python").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						if pyDetail != "" {
							ui.Text(pyDetail).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
						} else {
							ui.Spacer()
						}
						renderToolBadge(rep.PythonAvailable)
					})

					for i, tool := range rep.Tools {
						tool := tool
						ui.Row().Key(fmt.Sprintf("toolchain-row-%d-%s", i, tool.Name)).
							Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Padding(Space1, 0), s.Wrap(true)).
							Children(func() {
								ui.Text(tool.Name).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
								detail := tool.Version
								if detail == "" {
									detail = tool.BinaryPath
								}
								if detail != "" {
									ui.Text(detail).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
								} else {
									ui.Spacer()
								}
								renderToolBadge(tool.Available)
								if !tool.Available && strings.TrimSpace(tool.InstallHint) != "" {
									hint := strings.TrimSpace(tool.InstallHint)
									ui.Button(curMsgs.SettingsToolchainCopyHint()).Key("btn-toolchain-hint-" + tool.Name).
										Tooltip(hint).
										KeepFocus().
										Style(s.Padding(2, 8)).
										OnClick(func() {
											app.writeClipboardText(hint)
											app.showToast(app.msgs().SettingsToolchainCopiedHintToast(), false)
										})
								}
							})
					}
				})
			})
		})
}

// -----------------------------------------------------------------------------
// Settings -> Projects: Workspace Profile & Project Memories / Templates CRUD
// -----------------------------------------------------------------------------

func (app *App) refreshProjectMemoriesAsync(projectID string, force bool) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	pg := app.projectByID(projectID)
	if pg == nil {
		return
	}
	if app.pool == nil || !app.hasLivePoolHost(pg.HostID) {
		return
	}
	if app.projectMemoriesLoading == nil {
		app.projectMemoriesLoading = make(map[string]bool)
	}
	if app.projectMemoriesLoading[projectID] {
		return
	}
	if !force && app.projectMemories != nil {
		if _, loaded := app.projectMemories[projectID]; loaded {
			return
		}
	}
	resolvedHost := app.resolvePoolHostID(pg.HostID)
	app.projectMemoriesLoading[projectID] = true
	if app.projectMemoriesErr != nil {
		app.projectMemoriesErr[projectID] = ""
	}
	app.notifySettings()

	app.bgWG.Add(1)
	go func(hid, pid string) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()
		recs, err := app.pool.ListMemories(ctx, hid, pid, "", "")
		out := pendingMemoriesListOutcome{
			projectID: pid,
			records:   recs,
		}
		if err != nil {
			out.err = err.Error()
		}
		app.officeMu.Lock()
		app.pendingOffice.memoriesList = append(app.pendingOffice.memoriesList, out)
		app.officeMu.Unlock()
		app.invalidateUI()
	}(resolvedHost, projectID)
}

func (app *App) saveProjectMemory(projectID string) {
	projectID = strings.TrimSpace(projectID)
	key := strings.TrimSpace(ensureString(&app.memoryKeyDraft).Peek())
	content := strings.TrimSpace(ensureString(&app.memoryContentDraft).Peek())
	scope := strings.TrimSpace(app.memoryScopeChoice)
	if scope == "" {
		scope = "project"
	}
	if projectID == "" || key == "" || content == "" {
		return
	}
	pg := app.projectByID(projectID)
	if pg == nil {
		return
	}

	if app.pool != nil && app.hasLivePoolHost(pg.HostID) {
		resolvedHost := app.resolvePoolHostID(pg.HostID)
		app.memorySaving = true
		app.notifySettings()
		app.bgWG.Add(1)
		go func(hid, pid, sc, k, c string) {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			err := app.pool.UpsertMemory(ctx, hid, protocol.MemoryUpsertParams{
				ProjectID: pid,
				Scope:     sc,
				Key:       k,
				Content:   c,
			})
			out := pendingMemoryMutateOutcome{
				projectID: pid,
				key:       k,
			}
			if err != nil {
				out.err = err.Error()
			}
			app.officeMu.Lock()
			app.pendingOffice.memoryMutate = append(app.pendingOffice.memoryMutate, out)
			app.officeMu.Unlock()
			app.invalidateUI()
		}(resolvedHost, projectID, scope, key, content)
		return
	}

	// Offline fallback CRUD
	if app.projectMemories == nil {
		app.projectMemories = make(map[string][]protocol.MemoryRecord)
	}
	recs := app.projectMemories[projectID]
	updated := false
	for i := range recs {
		if recs[i].Scope == scope && recs[i].Key == key {
			recs[i].Content = content
			recs[i].UpdatedAt = app.clockNow().UTC()
			updated = true
			break
		}
	}
	if !updated {
		recs = append(recs, protocol.MemoryRecord{
			ID:        fmt.Sprintf("mem-%s-%s", scope, key),
			ProjectID: projectID,
			Scope:     scope,
			Key:       key,
			Content:   content,
			UpdatedAt: app.clockNow().UTC(),
		})
	}
	app.projectMemories[projectID] = recs
	ensureString(&app.memoryKeyDraft).Set("")
	ensureString(&app.memoryContentDraft).Set("")
	app.showToast(app.msgs().SettingsProjectMemorySavedToast(key), false)
	app.notifySettings()
}

func (app *App) deleteProjectMemory(projectID, scope, key string) {
	projectID = strings.TrimSpace(projectID)
	scope = strings.TrimSpace(scope)
	key = strings.TrimSpace(key)
	if projectID == "" || key == "" {
		return
	}
	pg := app.projectByID(projectID)
	if pg == nil {
		return
	}

	if app.pool != nil && app.hasLivePoolHost(pg.HostID) {
		resolvedHost := app.resolvePoolHostID(pg.HostID)
		app.memorySaving = true
		app.notifySettings()
		app.bgWG.Add(1)
		go func(hid, pid, sc, k string) {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			err := app.pool.DeleteMemory(ctx, hid, protocol.MemoryDeleteParams{
				ProjectID: pid,
				Scope:     sc,
				Key:       k,
			})
			out := pendingMemoryMutateOutcome{
				projectID: pid,
				key:       k,
				deleted:   true,
			}
			if err != nil {
				out.err = err.Error()
			}
			app.officeMu.Lock()
			app.pendingOffice.memoryMutate = append(app.pendingOffice.memoryMutate, out)
			app.officeMu.Unlock()
			app.invalidateUI()
		}(resolvedHost, projectID, scope, key)
		return
	}

	if app.projectMemories != nil {
		recs := app.projectMemories[projectID]
		next := recs[:0]
		for _, r := range recs {
			if r.Scope == scope && r.Key == key {
				continue
			}
			next = append(next, r)
		}
		app.projectMemories[projectID] = next
	}
	app.showToast(app.msgs().SettingsProjectMemoryDeletedToast(key), false)
	app.notifySettings()
}

func (app *App) renderSettingsProjectOfficeControls(spec ThemeSpec, pg *projectGroup, hostConnecting bool) {
	if pg == nil {
		return
	}
	m := app.msgs()
	expanded := app.projectMemoriesExpanded != nil && app.projectMemoriesExpanded[pg.ID]

	ui.Column().Key("settings-proj-office-"+pg.ID).
		Style(s.Width(s.Fill), s.Padding(0, 16, 12, 52), s.Gap(Space2)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
				ui.Text(m.WorkspaceProfileLabel()).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
				renderSegmentedControl("settings-proj-profile-"+pg.ID, []segmentedOption{
					{ID: string(protocol.WorkspaceProfileAuto), Label: m.WorkspaceProfileAuto()},
					{ID: string(protocol.WorkspaceProfileCode), Label: m.WorkspaceProfileCode()},
					{ID: string(protocol.WorkspaceProfileOffice), Label: m.WorkspaceProfileOffice()},
				}, func() string {
					app.settingsRev.Get()
					app.officeRev.Get()
					if pg.WorkspaceProfile == "" {
						return string(protocol.WorkspaceProfileAuto)
					}
					return string(pg.WorkspaceProfile)
				}, func(next string) {
					if !hostConnecting {
						app.setProjectWorkspaceProfile(pg, protocol.WorkspaceProfile(next))
					}
				})

				ui.Spacer()

				memLabel := m.SettingsProjectMemoriesBtn()
				if recs := app.projectMemories[pg.ID]; len(recs) > 0 {
					memLabel = fmt.Sprintf("%s (%d)", memLabel, len(recs))
				}
				ui.Button(memLabel).Key("btn-settings-proj-memories-"+pg.ID).
					Disabled(hostConnecting).
					KeepFocus().
					Style(s.Padding(3, 10)).
					OnClick(func() {
						if hostConnecting {
							return
						}
						if app.projectMemoriesExpanded == nil {
							app.projectMemoriesExpanded = make(map[string]bool)
						}
						nextOpen := !app.projectMemoriesExpanded[pg.ID]
						app.projectMemoriesExpanded[pg.ID] = nextOpen
						if nextOpen {
							app.memoryEditProjectID = pg.ID
							if app.memoryScopeChoice == "" {
								app.memoryScopeChoice = "project"
							}
							app.refreshProjectMemoriesAsync(pg.ID, false)
						}
						app.notifySettings()
					})
			})

			if !expanded {
				return
			}

			app.renderSettingsProjectMemoriesDrawer(spec, pg, hostConnecting)
		})
}

func (app *App) renderSettingsProjectMemoriesDrawer(spec ThemeSpec, pg *projectGroup, hostConnecting bool) {
	m := app.msgs()
	keySig := ensureString(&app.memoryKeyDraft)
	contentSig := ensureString(&app.memoryContentDraft)
	loading := app.projectMemoriesLoading != nil && app.projectMemoriesLoading[pg.ID]
	errText := ""
	if app.projectMemoriesErr != nil {
		errText = app.projectMemoriesErr[pg.ID]
	}
	records := app.projectMemories[pg.ID]

	ui.Column().Key("settings-proj-memories-drawer-"+pg.ID).
		Style(
			s.Width(s.Fill),
			s.Padding(Space3),
			s.Gap(Space2),
			s.Radius(RadiusMD),
			s.Background(spec.Tokens.TrayBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			if loading && len(records) == 0 {
				ui.Text(m.PreviewLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			} else if errText != "" {
				ui.Text(errText).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
			} else if len(records) == 0 {
				ui.Text(m.SettingsProjectMemoriesEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			} else {
				for ri, rec := range records {
					rec := rec
					ui.Row().Key(fmt.Sprintf("settings-memory-row-%s-%d", pg.ID, ri)).
						Style(
							s.Width(s.Fill),
							s.Padding(Space1, Space2),
							s.Gap(Space2),
							s.Align(s.Center),
							s.Radius(RadiusSM),
							s.Background(spec.Tokens.CardBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							ui.Text(rec.Scope).Style(
								s.FontSize(10),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.Accent),
								s.Background(s.Palette.Accent.Alpha(0.14)),
								s.Padding(1, 5),
								s.Radius(RadiusSM),
							)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
								ui.Text(rec.Key).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(s.Palette.Text))
								ui.Text(rec.Content).Style(s.FontSize(11), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(s.Palette.TextMuted))
							})
							ui.Button(m.SettingsProjectMemoryDelete()).Key(fmt.Sprintf("btn-settings-memory-del-%s-%s-%s", pg.ID, rec.Scope, rec.Key)).
								Disabled(hostConnecting || app.memorySaving).
								KeepFocus().
								Style(s.Padding(2, 8), s.NoShrink(true)).
								OnClick(func() {
									app.deleteProjectMemory(pg.ID, rec.Scope, rec.Key)
								})
						})
				}
			}

			// Add / Update form
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space1), s.Padding(Space1, 0, 0, 0)).Children(func() {
				ui.Text(m.SettingsProjectMemoriesAddTitle()).Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				renderSegmentedControl("settings-memory-scope-"+pg.ID, []segmentedOption{
					{ID: "project", Label: m.SettingsProjectMemoryScopeProject()},
					{ID: "template", Label: m.SettingsProjectMemoryScopeTemplate()},
					{ID: "office", Label: m.SettingsProjectMemoryScopeOffice()},
				}, func() string {
					app.settingsRev.Get()
					if app.memoryScopeChoice == "" {
						return "project"
					}
					return app.memoryScopeChoice
				}, func(next string) {
					app.memoryScopeChoice = next
					app.notifySettings()
				})

				ui.TextInput(keySig).
					Placeholder(m.SettingsProjectMemoryKeyPlaceholder()).
					Key("input-settings-memory-key-"+pg.ID).
					Style(s.Width(s.Fill), s.Height(30), s.FontSize(12), s.Padding(0, Space2))

				ui.TextInput(contentSig).
					Placeholder(m.SettingsProjectMemoryContentPlaceholder()).
					Key("input-settings-memory-content-"+pg.ID).
					Style(s.Width(s.Fill), s.Height(32), s.FontSize(12), s.Padding(0, Space2))

				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.PrimaryButton(m.SettingsProjectMemorySave()).Key("btn-settings-memory-save-"+pg.ID).
						Disabled(func() bool {
							app.settingsRev.Get()
							return hostConnecting || app.memorySaving ||
								strings.TrimSpace(keySig.Get()) == "" ||
								strings.TrimSpace(contentSig.Get()) == ""
						}).
						KeepFocus().
						Style(s.Padding(4, 12)).
						OnClick(func() {
							app.saveProjectMemory(pg.ID)
						})
				})
			})
		})
}
