package gui

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) clockNow() time.Time {
	if !app.lastFrameNow.IsZero() {
		return app.lastFrameNow
	}
	return time.Now()
}

func (app *App) renderRightPanel(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	reg := app.vim.Registry()
	tb := computeTitleBarClearance(c.TitleBar())
	shellPad := app.shellOuterInsets(tb)
	diffFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxDiff

	col := ui.Column(c.Key("right-panel")).
		Fill().
		Transition(transitionInteractiveColors())
	col = animatePanelSlideEnter(c, app.hasRenderedFrame, col, 10, 0)
	if app.insetCards {
		borderCol := spec.Tokens.HairlineBorder
		if diffFocused {
			borderCol = spec.Tokens.ActiveBorder
		}
		col.Background(spec.Tokens.CardBg).
			Radius(RadiusCard).
			Clip().
			Border(BorderEmphasisWidth(spec.Dark, diffFocused), borderCol)
	} else {
		col.Background(spec.HeaderBg).
			BorderWidth(0, 0, 0, 1).
			BorderColor(spec.Tokens.HairlineBorder)
	}

	col.Children(func() {
		// Tab Header: [Diff] [Files(N)] [Plan] ... [✕]
		tabBorderW := float32(1)
		tabBorderCol := spec.Tokens.HairlineBorder
		if !app.insetCards && diffFocused {
			tabBorderW = BorderEmphasisWidth(spec.Dark, true)
			tabBorderCol = spec.Tokens.ActiveBorder
		}
		padRight := titleBarEdgePad(SpaceSnug, tb.Right, shellPad.Right)
		ui.Row(c.Key("right-panel-header")).
			Height(tb.Height).
			FillWidth().
			DragWindow().
			Padding(0, padRight, 0, SpaceSnug).
			Gap(SpaceTight).
			AlignItems(ui.Center).
			BorderWidth(0, 0, tabBorderW, 0).
			BorderColor(tabBorderCol).
			Children(func() {
				ui.Row(c.Key("right-panel-tablist")).Role(ui.RoleTabList).Gap(SpaceTight).AlignItems(ui.Center).Children(func() {
					app.renderTabButton(c, rightTabDiff, m.RightTabDiff())
					app.renderTabButton(c, rightTabFiles, m.RightTabFiles(len(app.diffFiles)))
					app.renderTabButton(c, rightTabPlan, m.RightTabPlan())
				})
				ui.Spacer(c)
				if ui.Button(c.Key("btn-close-right"), "✕").
					Label(m.RightClose()).
					KeepFocus().
					Padding(3, Space2).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleRightPanel, nil)
				}
			})

		ui.Box(c.Key("right-panel-body")).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Children(func() {
			switch app.rightTab {
			case rightTabFiles:
				ui.Box(c.Key("right-tab-body-files")).
					Fill().
					Transition(transitionViewCrossfade()).
					Children(func() {
						app.renderFilesTab(c, spec)
					})
			case rightTabPlan:
				ui.Box(c.Key("right-tab-body-plan")).
					Fill().
					Transition(transitionViewCrossfade()).
					Children(func() {
						app.renderPlanTab(c, spec)
					})
			default:
				ui.Box(c.Key("right-tab-body-diff")).
					Fill().
					Transition(transitionViewCrossfade()).
					Children(func() {
						app.renderDiffTab(c, spec)
					})
			}
		})
	})
}

func (app *App) renderTabButton(c *ui.Context, idx int, label string) {
	t := c.Theme()
	selected := app.rightTab == idx
	btn := ui.Button(c.Key(fmt.Sprintf("right-tab-%d", idx)), label).
		Role(ui.RoleTab).
		Selected(selected).
		KeepFocus().
		Padding(4, 10).
		Transition(transitionInteractiveColors())
	if selected {
		btn.Background(t.SurfaceHover).Border(1, t.Accent)
	}
	if btn.Clicked() {
		if app.rightTab == rightTabPlan && idx != rightTabPlan {
			app.planInputWasFocused = false
			if app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxOverlay {
				app.returnToNormalFocus(vim.CtxDiff)
			}
		}
		app.rightTab = idx
	}
}

func (app *App) stepRightTab(delta int) {
	app.rightPanelOpen = true
	const numTabs = 3
	next := (app.rightTab + delta) % numTabs
	if next < 0 {
		next += numTabs
	}
	app.rightTab = next
}

func (app *App) setRightTab(tab int) {
	app.rightPanelOpen = true
	if tab < rightTabDiff {
		tab = rightTabDiff
	} else if tab > rightTabPlan {
		tab = rightTabPlan
	}
	app.rightTab = tab
}

func (app *App) currentDiffHunkIndex() int {
	if app.diffState == nil {
		return 0
	}
	hunks := app.diffState.Hunks()
	if len(hunks) == 0 {
		return 0
	}
	if app.activeHunkIdx < 0 {
		return 0
	}
	if app.activeHunkIdx >= len(hunks) {
		return len(hunks) - 1
	}
	return app.activeHunkIdx
}

func (app *App) stepDiffHunk(delta int) {
	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	if app.diffState == nil {
		return
	}
	hunks := app.diffState.Hunks()
	if len(hunks) == 0 {
		app.activeHunkIdx = 0
		return
	}
	cur := app.currentDiffHunkIndex()
	app.activeHunkIdx = max(0, min(cur+delta, len(hunks)-1))
	app.diffState.GoToHunk(app.activeHunkIdx)
}

func (app *App) renderDiffTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()

	if len(app.diffFiles) == 0 {
		ui.Column(c).Fill().Center().Padding(20, 16).Children(func() {
			ui.Text(c, m.DiffEmptyHint()).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}

	ui.Column(c).Fill().Children(func() {
		// Active file bar (basename-first for deep/CJK paths) + Hunk Keep/Revert & Inline Note actions
		if app.activeFileIdx < len(app.diffFiles) {
			f := app.diffFiles[app.activeFileIdx]
			base := path.Base(f.Path)
			dir := path.Dir(f.Path)
			ui.Column(c).
				FillWidth().
				Padding(6, 12).
				Gap(6).
				Background(t.Surface).
				BorderWidth(0, 0, 1, 0).
				BorderColor(t.Border).
				Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, f.Status).FontSize(12).Bold().TextColor(t.Accent)
						ui.Text(c, base).FontSize(12).Bold().SingleLine()
						if dir != "." && dir != "" {
							ui.Text(c, dir).
								FontSize(11).
								TextColor(t.TextMuted).
								SingleLine().
								TruncateMiddle().
								Grow(1)
						} else {
							ui.Spacer(c)
						}
						ui.Text(c, fmt.Sprintf("+%d", f.Additions)).
							FontSize(11).
							TextColor(spec.BadgeAddition)
						ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).
							FontSize(11).
							TextColor(spec.BadgeDeletion)
					})
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						var hunks []editor.DiffHunk
						if app.diffState != nil {
							hunks = app.diffState.Hunks()
						}
						hasHunks := len(hunks) > 0
						reg := app.vim.Registry()
						if hasHunks {
							curPos := min(max(1, app.activeHunkIdx+1), len(hunks))
							ui.Text(c.Key("diff-hunk-pos"), m.DiffHunkPosition(curPos, len(hunks))).
								FontSize(11).
								Bold().
								TextColor(t.Accent).
								Background(t.Accent.Alpha(0.14)).
								Padding(2, 7).
								Radius(4).
								ContentTransition(contentTransitionNumeric())
							if ui.Button(c.Key("btn-diff-hunk-prev"), "‹").
								Label(m.DiffHunkPrevLabel()).
								KeepFocus().
								Padding(2, 6).
								Clicked() {
								app.stepDiffHunk(-1)
							}
							if ui.Button(c.Key("btn-diff-hunk-next"), "›").
								Label(m.DiffHunkNextLabel()).
								KeepFocus().
								Padding(2, 6).
								Clicked() {
								app.stepDiffHunk(1)
							}
						}
						if ui.Button(c.Key("btn-diff-keep"), m.DiffKeepHunk()).
							KeepFocus().
							Disabled(!hasHunks).
							Padding(2, 8).
							Clicked() && hasHunks {
							_ = reg.Execute(vim.ActionDiffApplyHunk, nil)
						}
						if ui.Button(c.Key("btn-diff-revert"), m.DiffRevertHunk()).
							KeepFocus().
							Disabled(!hasHunks).
							Padding(2, 8).
							Clicked() && hasHunks {
							_ = reg.Execute(vim.ActionDiffRevertHunk, nil)
						}
						if ui.Button(c.Key("btn-add-diff-note"), "+ "+m.DiffAddAnnotation()).
							KeepFocus().
							Padding(SpaceHair, Space2).
							Clicked() {
							_ = reg.Execute(vim.ActionDiffAddNote, nil)
						}
						if len(app.diffNotes) > 0 {
							sendAllLabel := m.DiffSendAllNotes(len(app.diffNotes))
							if app.sendingNotes {
								sendAllLabel = m.DiffSendingNotes()
							}
							if ui.PrimaryButton(c.Key("btn-send-all-notes"), sendAllLabel).
								KeepFocus().
								Disabled(app.sendingNotes).
								Padding(SpaceHair, Space2).
								Clicked() && !app.sendingNotes {
								_ = reg.Execute(vim.ActionDiffSendAllNotes, nil)
							}
						}
						ui.Spacer(c)
						app.renderDiffOrderToggleBtn(c, spec)
					})
				})
		}

		app.syncDiffAnnotations()
		editor.DiffView(c.Key("diff-viewer"), app.diffState).Grow(1).FillWidth()
	})
}

func (app *App) renderDiffNoteCard(c *ui.Context, noteID int) {
	t := c.Theme()
	m := app.msgs()
	idx := -1
	for i := range app.diffNotes {
		if app.diffNotes[i].ID == noteID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	note := &app.diffNotes[idx]

	ui.Column(c.Key(fmt.Sprintf("diff-note-%d", noteID))).
		FillWidth().
		Padding(6, 12).
		Gap(6).
		Background(t.Surface).
		Border(1, t.Accent.Alpha(0.5)).
		Radius(8).
		Transition(transitionInlineTray()).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "💬 "+m.DiffAnnotationTitle(note.Line+1)).
					FontSize(11).
					Bold().
					TextColor(t.Accent).
					Grow(1)
				if ui.PrimaryButton(c.Key(fmt.Sprintf("send-note-%d", noteID)), m.DiffAnnotationSend()).
					KeepFocus().
					Disabled(app.sendingNotes).
					Padding(2, 8).
					Clicked() && !app.sendingNotes {
					app.sendAnnotationToAgent(*note)
					app.returnToNormalFocus(vim.CtxDiff)
				}
				if ui.Button(c.Key(fmt.Sprintf("del-note-%d", noteID)), m.DiffAnnotationRemove()).
					KeepFocus().
					Padding(2, 8).
					Clicked() {
					app.removeInlineNote(noteID)
					app.returnToNormalFocus(vim.CtxDiff)
				}
			})
			h := app.noteHandles[noteID]
			borderCol := t.Border
			if h.Focused(c) {
				borderCol = t.Accent
			}
			noteInput := ui.TextAreaBase(c.Key(fmt.Sprintf("note-input-%d", noteID)), &note.Text).
				Bind(&h).
				Lines(2, 5).
				Label(m.DiffAnnotationTitle(note.Line + 1)).
				FillWidth().
				Padding(6, 10).
				Background(t.Background).
				Border(1, borderCol).
				Radius(6).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
						return false
					}
					if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods&ui.Cmd != 0) {
						note.Text = k.Text()
						app.sendAnnotationToAgent(*note)
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					return false
				})
			app.noteHandles[noteID] = h
			if app.pendingFocusNoteID == noteID {
				app.pendingFocusNoteID = 0
				h.Focus(c)
			}
			noteFocused := h.Focused(c)
			if noteInput.PressedInside() || (noteFocused && !app.noteWasFocused[noteID]) {
				app.vim.SetMode(vim.ModeDiffNote)
				app.vim.SetContext(vim.CtxDiff)
			}
			app.noteWasFocused[noteID] = noteFocused
			if noteInput.Changed() {
				app.syncDiffAnnotations()
			}
		})
}

func (app *App) sendAnnotationToAgent(n diffNote) {
	if app.sendingNotes {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	filePath := "file"
	if n.FileIdx < len(app.diffFiles) {
		filePath = app.diffFiles[n.FileIdx].Path
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		sideStr := "new"
		if n.Side == editor.DiffOld {
			sideStr = "old"
		}
		ann := protocol.InlineAnnotation{
			ID:        fmt.Sprintf("note-%d", n.ID),
			FilePath:  filePath,
			Side:      sideStr,
			Line:      n.Line + 1,
			Comment:   n.Text,
			CreatedAt: time.Now().UTC(),
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		noteID := n.ID
		app.sendingNotes = true
		app.scrollTimelineToLatestOnSend()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			err := app.pool.SubmitAnnotations(ctx, hostID, protocol.SubmitAnnotationsParams{
				SessionID:   sessID,
				Prompt:      n.Text,
				Annotations: []protocol.InlineAnnotation{ann},
			})
			app.poolMu.Lock()
			if err == nil {
				app.pendingRemovedNoteIDs = append(app.pendingRemovedNoteIDs, noteID)
			}
			app.pendingSendingNotesDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:          app.nextMsgID,
		Role:        protocol.RoleUser,
		Attachments: []string{fmt.Sprintf("@%s:L%d", filePath, n.Line+1)},
		Content:     n.Text,
		Done:        true,
	})
	app.scrollTimelineToLatestOnSend()
	app.removeInlineNote(n.ID)
}

func (app *App) removeInlineNote(noteID int) {
	kept := app.diffNotes[:0]
	for _, n := range app.diffNotes {
		if n.ID != noteID {
			kept = append(kept, n)
		}
	}
	app.diffNotes = kept
	app.syncDiffAnnotations()
}

func (app *App) renderDiffOrderToggleBtn(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	reg := app.vim.Registry()
	lbl := m.DiffOrderSmart()
	if app.diffOrderMode == DiffOrderAlpha {
		lbl = m.DiffOrderAlpha()
	}
	btn := ui.Button(c.Key("btn-diff-sort-mode"), lbl).
		KeepFocus().
		Padding(SpaceHair, Space2).
		Radius(RadiusMD).
		Background(spec.Tokens.TrayBg).
		Border(1, spec.Tokens.HairlineBorder)
	if btn.Clicked() {
		_ = reg.Execute(vim.ActionDiffToggleOrder, nil)
	}
}

func (app *App) renderFilesTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	if len(app.diffFiles) == 0 {
		ui.Column(c).Fill().Center().Padding(20, Space4).Children(func() {
			ui.Text(c, m.DiffEmptyHint()).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	ordered := app.orderedDiffFiles()

	ui.Column(c).Fill().Children(func() {
		// Files header bar with Smart / A–Z ordering toggle
		ui.Row(c).
			FillWidth().
			Padding(SpaceTight, Space3).
			Gap(Space2).
			AlignItems(ui.Center).
			Background(t.Surface).
			BorderWidth(0, 0, 1, 0).
			BorderColor(spec.Tokens.HairlineBorder).
			Children(func() {
				ui.Text(c, m.SettingsRowDiffOrder()).
					FontSize(11).
					Bold().
					TextColor(t.TextMuted).
					Grow(1)
				app.renderDiffOrderToggleBtn(c, spec)
			})

		ui.Scroll(c.Key("right-files-scroll")).TrackScroll(&app.filesListScroll).Grow(1).FillWidth().Padding(SpaceSnug, Space3).Children(func() {
			if app.diffOrderMode == DiffOrderAlpha {
				ui.Column(c).FillWidth().Gap(SpaceTight).Children(func() {
					for _, item := range ordered {
						app.renderOrderedDiffFileRow(c, spec, item, true)
					}
				})
				return
			}

			var core, supporting, muted []OrderedDiffFile
			for _, item := range ordered {
				switch item.Importance {
				case DiffImportanceCore:
					core = append(core, item)
				case DiffImportanceSupporting:
					supporting = append(supporting, item)
				default:
					muted = append(muted, item)
				}
			}

			ui.Column(c).FillWidth().Gap(Space3).Children(func() {
				if len(core) > 0 {
					app.renderDiffFileTierGroup(c, spec, "core", m.DiffTierCore(), t.Text, core)
				}
				if len(supporting) > 0 {
					app.renderDiffFileTierGroup(c, spec, "supporting", m.DiffTierSupporting(), t.TextMuted, supporting)
				}
				if len(muted) > 0 {
					app.renderDiffFileTierGroup(c, spec, "muted", m.DiffTierMuted(), spec.Tokens.MutedFileText, muted)
				}
			})
		})
	})
}

func (app *App) renderDiffFileTierGroup(
	c *ui.Context,
	spec ThemeSpec,
	tierID string,
	heading string,
	headingCol ui.Color,
	items []OrderedDiffFile,
) {
	ui.Column(c.Key("diff-tier-"+tierID)).FillWidth().Gap(Space1).Children(func() {
		ui.Text(c, heading).
			FontSize(11).
			Bold().
			TextColor(headingCol).
			Padding(SpaceHair, Space1)
		for _, item := range items {
			app.renderOrderedDiffFileRow(c, spec, item, false)
		}
	})
}

func (app *App) renderOrderedDiffFileRow(c *ui.Context, spec ThemeSpec, item OrderedDiffFile, showTierTag bool) {
	t := c.Theme()
	m := app.msgs()
	i := item.OriginalIdx
	f := item.Stat
	base := path.Base(f.Path)
	dir := path.Dir(f.Path)
	isMuted := item.Importance == DiffImportanceMuted

	nameCol := t.Text
	if isMuted {
		nameCol = spec.Tokens.MutedFileText
	}
	dirCol := t.TextMuted
	if isMuted {
		dirCol = spec.Tokens.MutedFileText
	}

	selected := i == app.activeFileIdx
	row := ui.Row(c.Key(fmt.Sprintf("diff-file-%d", i))).
		Role(ui.RoleButton).
		Selected(selected).
		Label(f.Path).
		Focusable().
		TabStop(false).
		FillWidth().
		Padding(Space2, SpaceSnug).
		Gap(Space2).
		Radius(NestedRadius(RadiusCard, Space2)).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())
	if selected {
		row.Background(t.SurfaceHover).Border(1, spec.Tokens.HairlineBorder)
	} else if row.Hovered() {
		row.Background(spec.Tokens.TrayBg)
	}
	if row.Clicked() {
		app.activeHunkIdx = 0
		app.selectDiffFile(i)
		app.rightTab = rightTabDiff
		app.returnToNormalFocus(vim.CtxDiff)
	}
	row.Children(func() {
		statusCol := t.Accent
		if isMuted {
			statusCol = spec.Tokens.MutedFileText
		}
		ui.Text(c, f.Status).FontSize(12).Bold().TextColor(statusCol)
		if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				app.renderFlashTextLine(c, spec, fmt.Sprintf("file:%d", i), f.Path, 12, nameCol, false)
			})
		} else {
			ui.Text(c, base).FontSize(13).Bold().SingleLine().TextColor(nameCol)
			if dir != "." && dir != "" {
				ui.Text(c, dir).
					FontSize(11).
					TextColor(dirCol).
					SingleLine().
					TruncateMiddle().
					Grow(1)
			} else {
				ui.Spacer(c)
			}
		}
		if showTierTag && item.Importance != DiffImportanceCore {
			tag := m.DiffTierSupporting()
			if isMuted {
				tag = m.DiffTierMuted()
			}
			ui.Text(c, tag).
				FontSize(10).
				SingleLine().
				TextColor(spec.Tokens.MutedFileText).
				Background(spec.Tokens.TrayBg).
				Padding(1, 5).
				Radius(RadiusSM)
		}
		ui.Text(c, fmt.Sprintf("+%d", f.Additions)).FontSize(12).TextColor(spec.BadgeAddition)
		ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(12).TextColor(spec.BadgeDeletion)
	})
}

func nextPlanStepStatus(cur string) string {
	switch cur {
	case "pending":
		return "in_progress"
	case "in_progress":
		return "done"
	case "done":
		return "skipped"
	default:
		return "pending"
	}
}

func (app *App) appendPlanStepFromDraft() {
	title := strings.TrimSpace(app.planNewStepDraft)
	if title == "" {
		return
	}
	app.planSteps = append(app.planSteps, protocol.PlanStep{
		ID:     fmt.Sprintf("step-%d", len(app.planSteps)+1),
		Title:  title,
		Status: "pending",
	})
	app.planNewStepDraft = ""
	app.planDirty = true
}

func localizedPlanStatus(m locales.Messages, status string) string {
	switch status {
	case "in_progress":
		return m.PlanStatusInProgress()
	case "done":
		return m.PlanStatusDone()
	case "skipped":
		return m.PlanStatusSkipped()
	case "failed":
		return m.PlanStatusFailed()
	default:
		return m.PlanStatusPending()
	}
}

func (app *App) renderPlanTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	th := app.activeThread()
	threadRunning := app.isThreadRunning(th)
	compactRight := app.rightPanelWidth > 0 && app.rightPanelWidth < 360

	doneCount := 0
	for _, st := range app.planSteps {
		if st.Status == "done" {
			doneCount++
		}
	}
	anyPlanInputFocused := false
	deleteIdx := -1
	activePlanSaving := app.isActivePlanSaving()

	ui.Column(c).Fill().Children(func() {
		// Plan Header Bar: Summary · [Unsent] · [Cancel] · [Edit Plan / Done] · [Send Revised Plan / Sending…]
		ui.Row(c).
			FillWidth().
			MinHeight(36).
			Padding(SpaceTight, Space3).
			Gap(Space2).
			AlignItems(ui.Center).
			Wrap().
			Background(t.Surface).
			BorderWidth(0, 0, 1, 0).
			BorderColor(spec.Tokens.HairlineBorder).
			Children(func() {
				headerTxt := m.RightTabPlan()
				if len(app.planSteps) > 0 {
					if doneCount == len(app.planSteps) && !compactRight {
						headerTxt = m.PlanTrayAllDone(len(app.planSteps))
					} else {
						headerTxt = m.PlanTraySummary(doneCount, len(app.planSteps))
					}
				}
				ui.Text(c, headerTxt).
					FontSize(11).
					Bold().
					TextColor(t.TextMuted).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					Grow(1)

				ui.Row(c).AlignItems(ui.Center).Gap(SpaceTight).Wrap().MaxWidthPercent(100).Children(func() {
					if !app.planEditMode && app.planDirty {
						ui.Text(c, m.PlanUnsentBadge()).
							Key("plan-unsent-badge").
							FontSize(10).
							Bold().
							SingleLine().
							TextColor(spec.Tokens.StatusApproval).
							Background(spec.Tokens.CardBg).
							Border(1, spec.Tokens.StatusApproval.Alpha(0.55)).
							Padding(SpaceHair, SpaceTight).
							Radius(RadiusSM)
					}

					if app.planEditMode {
						if ui.Button(c.Key("btn-plan-cancel"), m.PlanCancelEditBtn()).
							KeepFocus().
							Disabled(activePlanSaving).
							Padding(SpaceHair+1, Space2).
							Clicked() && !activePlanSaving {
							app.cancelPlanEditMode()
						}
					}

					editLbl := m.PlanEditBtn()
					if app.planEditMode {
						editLbl = m.PlanDoneEditBtn()
					}
					if ui.Button(c.Key("btn-plan-edit-toggle"), editLbl).
						KeepFocus().
						Disabled(activePlanSaving).
						Padding(SpaceHair+1, Space2).
						Clicked() && !activePlanSaving {
						_ = reg.Execute(vim.ActionPlanEditToggle, nil)
					}

					if app.planEditMode || app.planDirty {
						canSend := len(app.planSteps) > 0 && !app.planSavingInFlight
						sendLbl := m.PlanSendRevisedBtn()
						if app.planSavingInFlight {
							sendLbl = m.PlanSendingBtn()
						}
						if ui.PrimaryButton(c.Key("btn-plan-send-revised"), sendLbl).
							KeepFocus().
							Disabled(!canSend).
							Padding(SpaceHair+1, SpaceSnug).
							Clicked() && canSend {
							app.submitRevisedPlan()
						}
					}
				})
			})

		if len(app.planSteps) == 0 && !app.planEditMode {
			ui.Column(c).Grow(1).FillWidth().Center().Padding(20, Space4).Children(func() {
				ui.Text(c, m.PlanEmptyHint()).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		ui.Scroll(c.Key("right-plan-scroll")).TrackScroll(&app.planListScroll).Grow(1).FillWidth().Padding(Space3, 14).Children(func() {
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				for i := range app.planSteps {
					i := i
					st := &app.planSteps[i]
					glyph, col := planStepGlyphAndColor(spec, st.Status, threadRunning)

					ui.Row(c.Key(fmt.Sprintf("plan-step-%d", i))).
						FillWidth().
						Padding(SpaceTight, Space2).
						Gap(Space2).
						Radius(RadiusLG).
						Background(t.Surface).
						Border(1, spec.Tokens.HairlineBorder).
						AlignItems(ui.Center).
						Children(func() {
							if app.planEditMode {
								if ui.Button(c.Key(fmt.Sprintf("btn-plan-status-%d", i)), glyph).
									KeepFocus().
									Disabled(activePlanSaving).
									Tooltip(localizedPlanStatus(m, st.Status)).
									TextColor(col).
									Padding(SpaceHair, SpaceTight).
									Radius(RadiusSM).
									Clicked() && !activePlanSaving {
									st.Status = nextPlanStepStatus(st.Status)
									app.planDirty = true
								}
								h := app.planStepHandles[i]
								inp := ui.TextInput(c.Key(fmt.Sprintf("plan-step-input-%d", i)), &st.Title).
									Bind(&h).
									Label(st.Title).
									ReadOnly(activePlanSaving).
									Grow(1).
									MinWidth(0).
									Radius(RadiusSM).
									OnTextKey(func(k ui.TextKey) bool {
										if k.Key == ui.KeyEscape && k.Mods == 0 {
											app.returnToNormalFocus(vim.CtxDiff)
											return true
										}
										return false
									})
								app.planStepHandles[i] = h
								stepFocused := h.Focused(c)
								if stepFocused {
									anyPlanInputFocused = true
								}
								if inp.PressedInside() || stepFocused {
									anyPlanInputFocused = true
									if app.vim.Mode() != vim.ModeInsert {
										app.vim.SetMode(vim.ModeInsert)
										app.vim.SetContext(vim.CtxOverlay)
									}
								}
								if inp.Changed() {
									app.planDirty = true
								}
								if ui.Button(c.Key(fmt.Sprintf("btn-plan-delete-%d", i)), "✕").
									Label(m.PlanDeleteStepLabel()).
									Tooltip(m.PlanDeleteStepLabel()).
									KeepFocus().
									Disabled(activePlanSaving).
									Padding(SpaceHair, SpaceTight).
									Radius(RadiusSM).
									Clicked() && !activePlanSaving {
									deleteIdx = i
								}
							} else {
								ui.Text(c, glyph).Bold().TextColor(col)
								title := ui.Text(c, st.Title).MinWidth(0).Grow(1)
								if st.Status == "skipped" {
									title.TextColor(t.TextMuted).Strikethrough()
								}
							}
						})
				}

				if app.planEditMode {
					ui.Row(c.Key("plan-add-row")).
						FillWidth().
						Padding(SpaceTight, Space2).
						Gap(Space2).
						Radius(RadiusLG).
						Background(spec.Tokens.TrayBg).
						Border(1, spec.Tokens.HairlineBorder).
						AlignItems(ui.Center).
						Children(func() {
							addInp := ui.TextInput(c.Key("plan-add-input"), &app.planNewStepDraft).
								Bind(&app.planNewStepHandle).
								Placeholder(m.PlanAddStepPlaceholder()).
								Label(m.PlanAddStepPlaceholder()).
								ReadOnly(activePlanSaving).
								Grow(1).
								MinWidth(0).
								Radius(RadiusSM).
								OnTextKey(func(k ui.TextKey) bool {
									if k.Key == ui.KeyEscape && k.Mods == 0 {
										app.returnToNormalFocus(vim.CtxDiff)
										return true
									}
									if k.Key == ui.KeyEnter && k.Mods == 0 && !activePlanSaving {
										app.planNewStepDraft = k.Text()
										app.appendPlanStepFromDraft()
										k.SetText("")
										return true
									}
									return false
								})
							addFocused := app.planNewStepHandle.Focused(c)
							if addFocused {
								anyPlanInputFocused = true
							}
							if addInp.PressedInside() || addFocused {
								anyPlanInputFocused = true
								if app.vim.Mode() != vim.ModeInsert {
									app.vim.SetMode(vim.ModeInsert)
									app.vim.SetContext(vim.CtxOverlay)
								}
							}
							canAdd := strings.TrimSpace(app.planNewStepDraft) != "" && !activePlanSaving
							if ui.Button(c.Key("btn-plan-add-step"), m.PlanAddStepBtn()).
								KeepFocus().
								Disabled(!canAdd).
								Padding(Space1, SpaceSnug).
								Radius(RadiusSM).
								Clicked() && canAdd {
								app.appendPlanStepFromDraft()
							}
						})
				}
			})
		})
	})

	if deleteIdx >= 0 {
		app.deletePlanStep(deleteIdx)
	}
	if app.planInputWasFocused && !anyPlanInputFocused && app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxOverlay {
		app.returnToNormalFocus(vim.CtxDiff)
	}
	app.planInputWasFocused = anyPlanInputFocused
}

func (app *App) renderTerminalDrawer(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	ptyFocused := app.vim.Mode() == vim.ModeTerminal && app.vim.Context() == vim.CtxPTY
	borderW := float32(1)
	borderCol := t.Border
	if ptyFocused {
		borderW = 2
		borderCol = spec.StatusTerm
	}

	drawerCol := ui.Column(c.Key("terminal-drawer")).
		Fill().
		Background(spec.SidebarBg).
		BorderWidth(borderW, 0, 0, 0).
		BorderColor(borderCol).
		Transition(transitionInteractiveColors())
	drawerCol = animatePanelSlideEnter(c, app.hasRenderedFrame, drawerCol, 0, 10)
	drawerCol.Children(func() {
			ui.Row(c).
				Height(32).
				FillWidth().
				Padding(0, 12).
				Gap(8).
				AlignItems(ui.Center).
				Background(spec.HeaderBg).
				BorderWidth(0, 0, borderW, 0).
				BorderColor(borderCol).
				Children(func() {
					titleTxt := ui.Text(c, "▸ "+m.TerminalTitle()).FontSize(12).Bold()
					if ptyFocused {
						titleTxt.TextColor(spec.StatusTerm)
					}
					termHint := m.TerminalHint()
					if !app.vimEnabled {
						termHint = m.TerminalHintStandard()
					}
					ui.Text(c, termHint).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
					if app.term == nil {
						if ui.Button(c.Key("btn-spawn-pty"), m.TerminalSpawnShell()).
							Padding(2, 8).
							Clicked() {
							app.spawnPTY()
						}
					}
					if ui.Button(c.Key("btn-close-terminal"), "✕").
						Label(m.TerminalCloseLabel()).
						KeepFocus().
						Padding(2, 8).
						Clicked() {
						_ = reg.Execute(vim.ActionToggleTerminal, nil)
					}
				})

			if app.term != nil {
				termEl := terminal.View(c.Key("ghostty-pty-view"), app.term).
					Bind(&app.termHandle).
					Grow(1).
					FillWidth()
				if termEl.PressedInside() && app.vim.Mode() != vim.ModeTerminal {
					app.vim.SetMode(vim.ModeTerminal)
					app.vim.SetContext(vim.CtxPTY)
				}
			} else {
				reason := m.TerminalReasonOnDemand()
				if app.termErr != "" {
					reason = app.termErr
				}
				ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
					ui.Text(c, m.TerminalUnavailable(reason)).TextColor(t.TextMuted)
				})
			}
		})
}

func (app *App) renderTabline(c *ui.Context, spec ThemeSpec) {
	if !app.showTabline || len(app.flatThreads) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	active := app.activeThread()

	// Preserve stable numbered tab order across projects regardless of ephemeral Attention buckets.
	var tabs []*threadItem
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if app.indexOfThread(th.ID) >= 0 {
				tabs = append(tabs, th)
			}
		}
	}
	if len(tabs) == 0 {
		tabs = app.flatThreads
	}

	ui.ScrollHorizontal(c.Key("top-tabline-scroll")).
		Height(28).
		FillWidth().
		Background(spec.SidebarBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(spec.Tokens.HairlineBorder).
		Transition(transitionInlineBanner()).
		Children(func() {
			ui.Row(c.Key("top-tabline")).
				Padding(0, SpaceSnug).
				Gap(SpaceTight).
				FillHeight().
				AlignItems(ui.Center).
				Children(func() {
					limit := min(len(tabs), 8)
					for i := 0; i < limit; i++ {
						i := i
						th := tabs[i]
						selected := active != nil && active.ID == th.ID
						btn := ui.Button(c.Key("tabline-"+th.ID), m.TablinePrefix(i+1, th.Title)).
							MaxWidth(180).
							SingleLine().
							KeepFocus().
							Padding(SpaceHair, Space2).
							Transition(transitionInteractiveColors())
						if selected {
							btn.Background(t.SurfaceHover).Border(1, t.Accent)
						}
						if btn.Clicked() {
							app.returnToNormalFocus(vim.CtxTimeline)
							app.selectActiveThread(th)
						}
					}
				})
		})
}

func (app *App) renderStatusBar(c *ui.Context, spec ThemeSpec) {
	if app.statusbarStyle == "hidden" {
		return
	}
	t := c.Theme()
	m := app.msgs()
	mode := app.vim.Mode()
	winW, _ := c.Size()

	pillColor := spec.StatusNormal
	switch mode {
	case vim.ModeInsert, vim.ModeDiffNote:
		pillColor = spec.StatusInsert
	case vim.ModeTerminal:
		pillColor = spec.StatusTerm
	case vim.ModeVisual, vim.ModeOpPending:
		pillColor = spec.StatusVisual
	case vim.ModeCommand, vim.ModePicker:
		pillColor = spec.StatusCommand
	case vim.ModeOverlay:
		pillColor = spec.StatusOverlay
	}
	pillInk := ContrastInk(pillColor)
	ctxName := app.localizedContextName(app.vim.Context())
	isPrimaryBuf := isPrimaryBufferContext(app.vim.Context())
	pendingBadge := app.EffectivePendingDisplay()

	ctxFg := t.Text
	ctxBg := t.Surface
	if isPrimaryBuf {
		ctxFg = t.Accent
		ctxBg = t.Accent.Alpha(0.14)
	}

	statusBg := spec.SidebarBg
	if app.insetCards && !app.settingsOpen {
		statusBg = spec.Tokens.InsetFrameBg
	}

	if app.statusbarStyle == "lualine" {
		th := app.activeThread()
		ui.Row(c.Key("vim-status-bar")).
			Height(24).
			FillWidth().
			Padding(0, 10).
			Gap(8).
			AlignItems(ui.Center).
			Background(statusBg).
			BorderWidth(1, 0, 0, 0).
			BorderColor(spec.Tokens.HairlineBorder).
			Children(func() {
				if app.vimEnabled {
					ui.Text(c.Key("vim-status-mode"), " "+string(mode)+" ").
						FontSize(11).
						Bold().
						TextColor(pillInk).
						Background(pillColor).
						Padding(2, 7).
						Radius(4).
						Transition(transitionInteractiveColors()).
						ContentTransition(contentTransitionText())
					ui.Text(c, m.StatusBarLeft(ctxName)).
						FontSize(11).
						Bold().
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(ctxFg).
						Background(ctxBg).
						Padding(2, 7).
						Radius(4)
					if pendingBadge != "" {
						ui.Text(c, pendingBadge).
							Key("vim-status-pending").
							FontSize(11).
							Bold().
							TextColor(ContrastInk(spec.StatusCommand)).
							Background(spec.StatusCommand).
							Padding(2, 7).
							Radius(4)
					}
				}
				if th != nil {
					branch := th.SourceBranch()
					ui.Text(c, branch).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MaxWidth(140).
						Tooltip(branch).
						TextColor(t.TextMuted).
						Background(t.Surface).
						Padding(2, 7).
						Radius(4)
					if th.Additions > 0 || th.Deletions > 0 {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
								FontSize(11).
								TextColor(spec.BadgeAddition)
							ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
								FontSize(11).
								TextColor(spec.BadgeDeletion)
						})
					}
				}
				ui.Spacer(c)
				if hs, ok := app.activeHostState(); ok && (winW <= 0 || winW >= 920) {
					ui.Text(c, m.StatusPhaseLabel(hs.Host.Name, app.localizedPhase(hs.Phase))).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MaxWidth(240).
						TextColor(t.TextMuted)
				}
			})
		return
	}

	th := app.activeThread()
	ui.Row(c.Key("vim-status-bar")).
		Height(22).
		FillWidth().
		Padding(0, 10).
		Gap(10).
		AlignItems(ui.Center).
		Background(statusBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(spec.Tokens.HairlineBorder).
		Children(func() {
			if app.vimEnabled {
				ui.Text(c.Key("vim-status-mode"), string(mode)).
					FontSize(10).
					Bold().
					TextColor(pillInk).
					Background(pillColor).
					Padding(1, 6).
					Radius(3).
					Transition(transitionInteractiveColors()).
					ContentTransition(contentTransitionText())
				ctxLabel := ui.Text(c, m.StatusBarLeft(ctxName)).
					FontSize(11).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					Padding(1, 6).
					Radius(3).
					TextColor(ctxFg).
					Background(ctxBg)
				if isPrimaryBuf {
					ctxLabel.Bold()
				}
				if pendingBadge != "" {
					ui.Text(c, pendingBadge).
						Key("vim-status-pending").
						FontSize(10).
						Bold().
						TextColor(ContrastInk(spec.StatusCommand)).
						Background(spec.StatusCommand).
						Padding(1, 6).
						Radius(4)
				}
			} else if th != nil {
				branch := th.SourceBranch()
				if branch != "" {
					ui.Text(c, branch).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MaxWidth(140).
						Tooltip(branch).
						TextColor(t.TextMuted).
						Background(t.Surface).
						Padding(1, 6).
						Radius(3)
				}
				if th.Additions > 0 || th.Deletions > 0 {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
							FontSize(11).
							TextColor(spec.BadgeAddition)
						ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
							FontSize(11).
							TextColor(spec.BadgeDeletion)
					})
				}
			}
			ui.Spacer(c)
			if hs, ok := app.activeHostState(); ok {
				ui.Text(c, m.StatusPhaseLabel(hs.Host.Name, app.localizedPhase(hs.Phase))).
					FontSize(11).
					SingleLine().
					TruncateMiddle().
					MaxWidth(240).
					TextColor(t.TextMuted)
			}
		})
}

func isPrimaryBufferContext(ctx vim.Context) bool {
	switch ctx {
	case "", vim.CtxChat, vim.CtxTimeline, vim.CtxComposer, vim.CtxCompletion:
		return true
	default:
		return false
	}
}

func formatPendingStatusBadge(count int, seq string) string {
	switch {
	case count > 0 && seq != "":
		return fmt.Sprintf("%d%s", count, seq)
	case count > 0:
		return fmt.Sprintf("%d", count)
	case seq != "":
		return seq
	default:
		return ""
	}
}
