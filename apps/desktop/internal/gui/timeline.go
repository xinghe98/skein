package gui

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderChatHeader(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	th := app.activeThread()

	ui.Row(c.Key("chat-header")).
		Height(44).
		FillWidth().
		Padding(0, 14).
		Gap(8).
		AlignItems(ui.Center).
		Background(spec.HeaderBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(t.Border).
		Children(func() {
			if !app.sidebarOpen {
				if ui.Button(c.Key("btn-expand-sidebar"), "◧").
					Label(m.HeaderToggleSidebar()).
					KeepFocus().
					Padding(4, 8).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleSidebar, nil)
				}
			}

			if th != nil {
				ui.Text(c, th.ProjectName+" /").FontSize(13).TextColor(t.TextMuted)
				ui.EditableText(c.Key("thread-title-"+th.ID), &th.Title)
				ui.Text(c, "["+th.HostCapsule+"]").
					FontSize(11).
					TextColor(t.Accent).
					Background(t.Accent.Alpha(0.14)).
					Padding(2, 6).
					Radius(5)
			}

			ui.Spacer(c)

			// Wave 0 hot-switch controls: Theme / Locale / Preset (all via ActionRegistry)
			if ui.Button(c.Key("btn-cycle-theme"), m.HeaderThemeCycle(spec.Name)).
				KeepFocus().
				Padding(4, 8).
				Clicked() {
				_ = reg.Execute(vim.ActionCycleTheme, nil)
			}
			if ui.Button(c.Key("btn-toggle-locale"), m.HeaderLocaleSwitch(app.effectiveLocale())).
				KeepFocus().
				Padding(4, 8).
				Clicked() {
				_ = reg.Execute(vim.ActionToggleLocale, nil)
			}
			if ui.Button(c.Key("btn-toggle-preset"), m.HeaderPresetSwitch(string(app.vim.Preset()))).
				KeepFocus().
				Padding(4, 8).
				Clicked() {
				_ = reg.Execute(vim.ActionTogglePreset, nil)
			}

			if th != nil && (th.Additions > 0 || th.Deletions > 0) {
				if ui.Button(c.Key("btn-commit-summary"), m.HeaderCommitSummary(th.Additions, th.Deletions)).
					KeepFocus().
					Padding(4, 8).
					Clicked() {
					app.rightPanelOpen = true
					app.rightTab = rightTabDiff
				}
			}

			ui.Button(c.Key("btn-open-editor"), m.HeaderOpenEditor()).KeepFocus().Padding(4, 8)

			if ui.Button(c.Key("btn-toggle-terminal"), "⌨").
				Label(m.HeaderToggleTerminal()).
				KeepFocus().
				Padding(4, 8).
				Clicked() {
				_ = reg.Execute(vim.ActionToggleTerminal, nil)
			}
			if ui.Button(c.Key("btn-toggle-right"), "◨").
				Label(m.HeaderToggleRightPanel()).
				KeepFocus().
				Padding(4, 8).
				Clicked() {
				_ = reg.Execute(vim.ActionToggleRightPanel, nil)
			}
		})
}

func (app *App) renderChatPane(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	th := app.activeThread()

	ui.Column(c.Key("chat-pane")).Fill().Children(func() {
		// Centered MessagesTimeline
		var msgs []*timelineMessage
		if th != nil {
			msgs = th.Messages
		}
		app.timelineList.Key = func(i int) any { return msgs[i].ID }
		app.timelineList.FollowEnd = true
		app.timelineList.FollowAnimation = &ui.Smooth

		ui.List(c.Key("messages-timeline"), &app.timelineList, len(msgs), func(i int) {
			app.renderTimelineMessage(c, spec, th, msgs[i])
		}).Grow(1).FillWidth().Padding(18, 24).Gap(16).Children(func() {
			if len(msgs) == 0 {
				ui.Text(c, m.TimelineEmptyHint(app.vim.InsertHintKey())).
					TextColor(t.TextMuted).
					Margin(ui.Auto)
			}
		})

		// Centered floating Composer + PendingApproval + BranchToolbar dock
		ui.Row(c).FillWidth().Padding(0, 20, 10, 20).Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(780).Gap(6).Children(func() {
				if th != nil && th.PendingApproval != nil {
					app.renderApprovalBanner(c, spec, th.PendingApproval)
				}
				app.renderFloatingComposer(c, spec, th)
				app.renderBranchToolbar(c, spec, th)
			})
		})
	})
}

func (app *App) renderTimelineMessage(c *ui.Context, spec ThemeSpec, th *threadItem, msg *timelineMessage) {
	t := c.Theme()
	m := app.msgs()

	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MaxWidth(760).Gap(8).Children(func() {
			if msg.Role == protocol.RoleUser {
				ui.Row(c).FillWidth().Children(func() {
					ui.Spacer(c)
					ui.Column(c).
						MaxWidth(560).
						Padding(10, 14).
						Gap(6).
						Radius(14).
						Background(t.Surface).
						Border(1, t.Border).
						Children(func() {
							if len(msg.Attachments) > 0 {
								ui.Row(c).Gap(6).Wrap().Children(func() {
									for _, att := range msg.Attachments {
										ui.Text(c, att).
											FontSize(11).
											TextColor(t.Accent).
											Background(t.Accent.Alpha(0.14)).
											Padding(2, 6).
											Radius(4)
									}
								})
							}
							ui.Text(c, msg.Content).Selectable()
						})
				})
				return
			}

			// Assistant: Thought + WorkLog + Streaming Markdown + Files Changed Chip
			if msg.ThoughtSec != "" {
				thoughtRow := ui.Row(c).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if thoughtRow.Clicked() && msg.ThoughtText != "" {
					msg.ThoughtOpen = !msg.ThoughtOpen
				}
				thoughtRow.Children(func() {
					arrow := "▸"
					if msg.ThoughtOpen {
						arrow = "▾"
					}
					ui.Text(c, arrow+" "+m.TimelineThought(msg.ThoughtSec)).
						FontSize(12).
						TextColor(t.TextMuted)
				})
				if msg.ThoughtOpen && msg.ThoughtText != "" {
					ui.Text(c, msg.ThoughtText).
						FontSize(12).
						TextColor(t.TextMuted).
						Padding(6, 10).
						BorderWidth(0, 0, 0, 2).
						BorderColor(t.Border)
				}
			}

			if msg.WorkLogFiles != "" {
				ui.Row(c).
					Gap(8).
					AlignItems(ui.Center).
					Padding(5, 10).
					Radius(6).
					Background(t.Surface).
					Border(1, t.Border).
					Children(func() {
						ui.Text(c, "▾ "+m.TimelineEditedSummary(msg.WorkLogFiles, msg.WorkLogAdd, msg.WorkLogDel)).
							FontSize(12).
							TextColor(t.TextMuted)
					})
			}

			if msg.Done {
				markdown.View(c, msg.Content, &app.mdOpts)
			} else {
				markdown.Stream(c, msg.Content, &app.mdOpts)
			}

			if msg.ShowFilesChip && th != nil {
				if ui.Button(c.Key("chip-files-changed"), "▤ "+m.TimelineFilesChangedChip(len(app.diffFiles), th.Additions, th.Deletions)).
					Padding(5, 10).
					Clicked() {
					app.rightPanelOpen = true
					app.rightTab = rightTabDiff
				}
			}
		})
	})
}

func (app *App) renderApprovalBanner(c *ui.Context, spec ThemeSpec, req *protocol.ApprovalRequest) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()

	ui.Row(c.Key("approval-banner")).
		FillWidth().
		Padding(8, 12).
		Gap(8).
		AlignItems(ui.Center).
		Radius(10).
		Background(spec.BadgeWarning.Alpha(0.12)).
		Border(1, spec.BadgeWarning.Alpha(0.55)).
		Children(func() {
			ui.Text(c, "⚠ "+m.ApprovalBannerTitle(req.Command)).
				FontSize(12).
				Bold().
				SingleLine().
				Grow(1).
				TextColor(t.Text)
			if ui.PrimaryButton(c.Key("btn-approve-once"), m.ApprovalApproveOnce()).
				Padding(4, 10).
				Clicked() {
				_ = reg.Execute(vim.ActionApprovalOnce, nil)
			}
			if ui.Button(c.Key("btn-approve-session"), m.ApprovalApproveSession()).
				Padding(4, 10).
				Clicked() {
				_ = reg.Execute(vim.ActionApprovalSession, nil)
			}
			if ui.Button(c.Key("btn-approve-deny"), m.ApprovalDeny()).
				Padding(4, 10).
				Clicked() {
				_ = reg.Execute(vim.ActionApprovalDeny, nil)
			}
		})
}

func (app *App) renderFloatingComposer(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()

	isInsert := app.vim.Mode() == vim.ModeInsert
	placeholder := m.ComposerPlaceholder()
	if !isInsert {
		placeholder = m.ComposerPlaceholderNormal(
			string(app.vim.Preset()),
			app.vim.InsertHintKey(),
			app.vim.NavHintKeys(),
		)
	}

	card := ui.Column(c.Key("chat-composer")).
		FillWidth().
		Padding(10, 14).
		Gap(8).
		Radius(14).
		Background(spec.ComposerBg).
		Border(1, t.Border).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.22))

	if isInsert {
		card.Border(1, t.Accent)
	}
	if card.PressedInside() && app.vim.Mode() != vim.ModeInsert {
		_ = reg.Execute(vim.ActionModeInsert, nil)
	}

	card.Children(func() {
		area := ui.TextAreaBase(c.Key("composer-input"), &app.composerDraft).
			Bind(&app.composerHandle).
			Lines(2, 6).
			FillWidth().
			Label(m.ComposerSend()).
			Placeholder(placeholder).
			ReadOnly(!isInsert).
			InputMethod(app.vim.InputMethodEnabled()).
			OnTextKey(func(k ui.TextKey) bool {
				return app.handleComposerTextKey(c.Now(), k)
			})
		_ = area

		// Bottom composer controls: Model pill · Access mode · Send/Stop
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			modelLabel := "codex"
			accessLabel := m.ComposerAccessAsk()
			streaming := false
			if th != nil {
				modelLabel = "● " + th.ModelLabel
				switch th.AccessMode {
				case protocol.AccessAutoEdit:
					accessLabel = m.ComposerAccessAutoEdit()
				case protocol.AccessPlan:
					accessLabel = m.ComposerAccessPlan()
				default:
					accessLabel = m.ComposerAccessAsk()
				}
				if len(th.Messages) > 0 && !th.Messages[len(th.Messages)-1].Done {
					streaming = true
				}
			}

			ui.Text(c, modelLabel).
				FontSize(12).
				TextColor(t.TextMuted).
				Background(t.Surface).
				Padding(3, 8).
				Radius(6)

			if th != nil && ui.Button(c.Key("btn-cycle-access"), accessLabel+" ▾").
				Padding(3, 8).
				Clicked() {
				th.AccessMode = nextAccessMode(th.AccessMode)
			}

			ui.Spacer(c)

			if streaming && th != nil && th.Capabilities.SupportsCancel {
				if ui.Button(c.Key("btn-stop-turn"), m.ComposerStop()).
					Padding(5, 12).
					Clicked() {
					th.Messages[len(th.Messages)-1].Done = true
					th.Status = protocol.SessionIdle
				}
			} else {
				if ui.PrimaryButton(c.Key("btn-send-turn"), m.ComposerSend()+" ↵").
					Disabled(strings.TrimSpace(app.composerDraft) == "").
					Padding(5, 14).
					Clicked() {
					_ = reg.Execute(vim.ActionComposerSubmit, nil)
				}
			}
		})
	})
}

func (app *App) handleComposerTextKey(now time.Time, k ui.TextKey) bool {
	ts := now
	if ts.IsZero() {
		ts = app.clockNow()
	}
	app.vim.SetContext(vim.CtxComposer)

	switch k.Key {
	case ui.KeyEscape:
		if k.Mods == 0 {
			_, handled := app.vim.Dispatch(ts, "<Esc>")
			return handled
		}
	case ui.KeyEnter:
		chord := vim.NormalizeKey("Enter", k.Mods&ui.Shift != 0, k.Mods&ui.Alt != 0, k.Mods&ui.Cmd != 0)
		act, handled := app.vim.Dispatch(ts, chord)
		if handled && act == vim.ActionComposerSubmit {
			app.composerDraft = k.Text()
			app.submitPrompt()
			k.SetText("")
			return true
		}
		if handled && act == vim.ActionComposerNewline {
			return false // Let TextArea insert a line break
		}
	}
	return false
}

func (app *App) renderBranchToolbar(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	if th == nil {
		return
	}
	imeText := m.ImeOff()
	if app.vim.Mode() == vim.ModeInsert {
		imeText = m.ImeReady()
	}
	ui.Row(c.Key("branch-toolbar")).
		FillWidth().
		Padding(0, 6).
		AlignItems(ui.Center).
		Children(func() {
			ui.Text(c, "⬡ "+m.BranchToolbarContext(th.HostCapsule, th.WorktreeName, th.BranchName, imeText)).
				FontSize(11).
				TextColor(t.TextMuted)
		})
}

func nextAccessMode(cur protocol.AccessMode) protocol.AccessMode {
	switch cur {
	case protocol.AccessAsk:
		return protocol.AccessAutoEdit
	case protocol.AccessAutoEdit:
		return protocol.AccessPlan
	default:
		return protocol.AccessAsk
	}
}
