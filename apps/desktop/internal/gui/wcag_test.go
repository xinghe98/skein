package gui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestBuiltinThemesMeetWCAGAAAndQRContrast(t *testing.T) {
	const (
		minAA      = 4.5
		minNonText = 3.0
	)

	builtins := gui.BuiltinThemes()
	genThemes := gui.GeneratedOrderedThemes()
	wantOrder := []string{"Skein Dark", "Everforest", "Gruvbox", "Skein Light", "Dusk Dark", "Dusk Light"}
	if len(builtins) != len(wantOrder) {
		t.Fatalf("BuiltinThemes() len = %d, want %d", len(builtins), len(wantOrder))
	}
	if len(genThemes) != len(builtins) {
		t.Fatalf("GeneratedOrderedThemes() len = %d, want %d", len(genThemes), len(builtins))
	}
	for i, wantName := range wantOrder {
		if builtins[i].Name != wantName {
			t.Fatalf("BuiltinThemes()[%d].Name = %q, want %q", i, builtins[i].Name, wantName)
		}
		gp := genThemes[i]
		spec := builtins[i]
		if spec.UI.Background != style.Hex(gp.Background) ||
			spec.UI.Surface != style.Hex(gp.Surface) ||
			spec.UI.SurfaceHover != style.Hex(gp.SurfaceHover) ||
			spec.UI.Text != style.Hex(gp.Text) ||
			spec.UI.TextMuted != style.Hex(gp.TextMuted) ||
			spec.UI.Accent != style.Hex(gp.Accent) ||
			spec.SidebarBg != style.Hex(gp.SurfaceInset) ||
			spec.HeaderBg != style.Hex(gp.HeaderBg) ||
			spec.ComposerBg != style.Hex(gp.ComposerBg) ||
			spec.BadgeSuccess != style.Hex(gp.BadgeSuccess) ||
			spec.BadgeWarning != style.Hex(gp.BadgeWarning) ||
			spec.BadgeAddition != style.Hex(gp.BadgeAddition) ||
			spec.BadgeDeletion != style.Hex(gp.BadgeDeletion) ||
			spec.Tokens.Colleague1 != style.Hex(gp.Colleague1) ||
			spec.Tokens.Colleague2 != style.Hex(gp.Colleague2) ||
			spec.Tokens.Colleague3 != style.Hex(gp.Colleague3) ||
			spec.Tokens.Colleague4 != style.Hex(gp.Colleague4) {
			t.Errorf("theme %q base colors drifted from design/tokens.json (%s)", spec.Name, gp.ID)
		}
	}

	for _, spec := range builtins {
		u := spec.UI
		tok := spec.Tokens
		spawnFg, spawnBg, _ := gui.PeerKindBadgeStyle(spec, protocol.PeerMsgSpawn)
		peerWakeCol := gui.ApprovalBoundaryColor(spec, protocol.BoundaryPeerWake)
		peerSpawnCol := gui.ApprovalBoundaryColor(spec, protocol.BoundaryPeerSpawn)
		checks := []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"StatusNormal", gui.ContrastInk(spec.StatusNormal), spec.StatusNormal},
			{"StatusInsert", gui.ContrastInk(spec.StatusInsert), spec.StatusInsert},
			{"StatusTerm", gui.ContrastInk(spec.StatusTerm), spec.StatusTerm},
			{"StatusVisual", gui.ContrastInk(spec.StatusVisual), spec.StatusVisual},
			{"StatusCommand", gui.ContrastInk(spec.StatusCommand), spec.StatusCommand},
			{"StatusOverlay", gui.ContrastInk(spec.StatusOverlay), spec.StatusOverlay},
			{"FlashLabel", gui.EffectiveFlashLabelFg(spec), spec.FlashLabelBg},
			{"Text/Background", u.Text, u.Background},
			{"Text/Surface", u.Text, u.Surface},
			{"Text/InsetFrameBg", u.Text, tok.InsetFrameBg},
			{"Text/CardBg", u.Text, tok.CardBg},
			{"Text/TrayBg", u.Text, tok.TrayBg},
			{"Text/DiagBanner", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.16), u.Background)},
			{"DiagBanner/Counter", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.16), u.Background)},
			{"SettingsDiag/Message", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.12), u.Surface)},
			{"TextMuted/Background", u.TextMuted, u.Background},
			{"TextMuted/Surface", u.TextMuted, u.Surface},
			{"TextMuted/InsetFrameBg", u.TextMuted, tok.InsetFrameBg},
			{"TextMuted/CardBg", u.TextMuted, tok.CardBg},
			{"TextMuted/TrayBg", u.TextMuted, tok.TrayBg},
			{"TextMuted/SidebarBg", u.TextMuted, spec.SidebarBg},
			{"TextMuted/ComposerBg", u.TextMuted, spec.ComposerBg},
			{"TextMuted/SurfaceHover", u.TextMuted, u.SurfaceHover},
			{"MutedFileText/CardBg", tok.MutedFileText, tok.CardBg},
			{"MutedFileText/TrayBg", tok.MutedFileText, tok.TrayBg},
			{"Accent/Surface", u.Accent, u.Surface},
			{"Accent/CardBg", u.Accent, tok.CardBg},
			{"Accent/TrayBg", u.Accent, tok.TrayBg},
			{"Accent/PickerSelectedPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), u.SurfaceHover)},
			{"Accent/HeaderPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), spec.HeaderBg)},
			{"Accent/WhichKeyPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), spec.ComposerBg)},
			{"BadgeSuccess/SidebarPill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), spec.SidebarBg)},
			{"BadgeSuccess/SurfacePill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), u.Surface)},
			{"BadgeSuccess/ComposerPill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), spec.ComposerBg)},
			{"BadgeSuccess/SurfaceSecurity", spec.BadgeSuccess, u.Surface},
			{"BadgeWarning/HeaderPill", spec.BadgeWarning, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), spec.HeaderBg)},
			{"BadgeWarning/SurfacePill", spec.BadgeWarning, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), u.Surface)},
			{"BadgeWarning/ApprovalBanner", spec.BadgeWarning, gui.BlendOver(spec.BadgeWarning.Alpha(0.12), u.Background)},
			{"BadgeDeletion/ConflictCard", spec.BadgeDeletion, gui.BlendOver(spec.BadgeDeletion.Alpha(0.10), spec.ComposerBg)},
			{"BadgeDeletion/ComposerErr", spec.BadgeDeletion, spec.ComposerBg},
			{"BadgeDeletion/SurfaceSecurity", spec.BadgeDeletion, u.Surface},
			{"BadgeAddition/SurfaceDiff", spec.BadgeAddition, u.Surface},
			{"BadgeAddition/HeaderBg", spec.BadgeAddition, spec.HeaderBg},
			{"PrimaryButton", gui.ContrastInk(u.Accent), u.Accent},
			// Monochrome circular primary composer button (rest / hover / pressed)
			{"PrimaryBtn/Rest", tok.PrimaryBtnText, tok.PrimaryBtnBg},
			{"PrimaryBtn/Hover", tok.PrimaryBtnText, tok.PrimaryBtnHoverBg},
			{"PrimaryBtn/Active", tok.PrimaryBtnText, tok.PrimaryBtnActiveBg},
			// Monochrome secondary composer controls (Stop circle & Queue pill) over ComposerBg
			{"SecondaryStop/Rest", u.TextMuted, gui.BlendOver(tok.SecondaryBtnBg, spec.ComposerBg)},
			{"SecondaryStop/DangerHover", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), spec.ComposerBg)},
			{"SecondaryStop/DangerPressed", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.22), spec.ComposerBg)},
			{"SecondaryPill/Rest", u.Text, gui.BlendOver(tok.SecondaryBtnBg, spec.ComposerBg)},
			{"SecondaryPill/Hover", u.Text, gui.BlendOver(tok.SecondaryBtnHover, spec.ComposerBg)},
			{"SecondaryPill/Active", u.Text, gui.BlendOver(tok.SecondaryBtnActive, spec.ComposerBg)},
			// SurfaceTokens semantic status contrast pairs (solid surfaces + 0.14 alpha pills)
			{"StatusWorking/CardBg", tok.StatusWorking, tok.CardBg},
			{"StatusWorking/TrayBg", tok.StatusWorking, tok.TrayBg},
			{"StatusWorking/CardPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.CardBg)},
			{"StatusNeedsInput/CardBg", tok.StatusNeedsInput, tok.CardBg},
			{"StatusNeedsInput/TrayBg", tok.StatusNeedsInput, tok.TrayBg},
			{"StatusNeedsInput/CardPill", tok.StatusNeedsInput, gui.BlendOver(tok.StatusNeedsInput.Alpha(0.14), tok.CardBg)},
			{"StatusApproval/CardBg", tok.StatusApproval, tok.CardBg},
			{"StatusApproval/TrayBg", tok.StatusApproval, tok.TrayBg},
			{"StatusApproval/CardPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), tok.CardBg)},
			{"StatusPlan/CardBg", tok.StatusPlan, tok.CardBg},
			{"StatusPlan/TrayBg", tok.StatusPlan, tok.TrayBg},
			{"StatusPlan/CardPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), tok.CardBg)},
			{"StatusDone/CardBg", tok.StatusDone, tok.CardBg},
			{"StatusDone/TrayBg", tok.StatusDone, tok.TrayBg},
			{"StatusDone/CardPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.CardBg)},
			{"StatusFailed/CardBg", tok.StatusFailed, tok.CardBg},
			{"StatusFailed/TrayBg", tok.StatusFailed, tok.TrayBg},
			{"StatusFailed/CardPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), tok.CardBg)},
			{"StatusMuted/CardBg", tok.StatusMuted, tok.CardBg},
			{"StatusMuted/TrayBg", tok.StatusMuted, tok.TrayBg},
			// Approval banner text on tinted boundary surfaces + solid CardBg approval-boundary-badge
			{"ApprovalBanner/Text/Working", u.Text, gui.BlendOver(tok.StatusWorking.Alpha(0.12), u.Background)},
			{"ApprovalBanner/Text/Approval", u.Text, gui.BlendOver(tok.StatusApproval.Alpha(0.12), u.Background)},
			{"ApprovalBanner/Text/Failed", u.Text, gui.BlendOver(tok.StatusFailed.Alpha(0.12), u.Background)},
			{"ApprovalBadge/CardBg/Working", tok.StatusWorking, tok.CardBg},
			{"ApprovalBadge/CardBg/Approval", tok.StatusApproval, tok.CardBg},
			{"ApprovalBadge/CardBg/Failed", tok.StatusFailed, tok.CardBg},
			// Activity summary & detail status pills on TrayBg, SurfaceHover, and CardBg
			{"ActivitySummary/StatusWorking/TrayPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.TrayBg)},
			{"ActivitySummary/StatusDone/TrayPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.TrayBg)},
			{"ActivitySummary/StatusFailed/TrayPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), tok.TrayBg)},
			{"ActivitySummary/StatusWorking/HoverPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.SurfaceHover)},
			{"ActivitySummary/StatusFailed/HoverPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), u.SurfaceHover)},
			{"ActivityDetail/StatusWorking/CardPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.CardBg)},
			{"ActivityDetail/StatusDone/CardPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.CardBg)},
			{"ActivityDetail/StatusFailed/CardPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), tok.CardBg)},
			// ToolCallCard status pills on u.Surface
			{"ToolCallCard/StatusWorking", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Surface)},
			{"ToolCallCard/StatusDone", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Surface)},
			{"ToolCallCard/StatusFailed", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), u.Surface)},
			// Redesigned Settings & Open Project Modal contrast pairs (WCAG 2.1 AA >= 4.5:1)
			{"SettingsNavActive/Text", u.Text, u.SurfaceHover},
			{"SettingsNavActive/AccentIcon", u.Accent, u.SurfaceHover},
			{"SettingsNavInactive/TextMuted", u.TextMuted, spec.SidebarBg},
			{"SettingsThemeTileSelected/Text", u.Text, u.SurfaceHover},
			{"SettingsThemeTileSelected/Check", u.Accent, u.SurfaceHover},
			{"SettingsBrokenConfigNotice/Text", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), u.Background)},
			{"ProjectModalCloseBtn/Rest", u.TextMuted, spec.ComposerBg},
			{"ProjectModalCloseBtn/Hover", u.Text, u.SurfaceHover},
			{"ProjectModalError/Text", spec.BadgeDeletion, gui.BlendOver(spec.BadgeDeletion.Alpha(0.10), spec.ComposerBg)},
			// Vim modal pills, keymap source badges, visual selection & search highlight AA (>= 4.5:1)
			{"FocusNormalPill", gui.ContrastInk(spec.FocusNormal), spec.FocusNormal},
			{"KeymapSourcePreset/SidebarBg", u.TextMuted, spec.SidebarBg},
			{"KeymapSourceTOML/SidebarBg", spec.BadgeSuccess, spec.SidebarBg},
			{"KeymapSourcePlugin/SidebarBg", spec.StatusVisual, spec.SidebarBg},
			{"KeymapSourceApp/SidebarBg", u.Accent, spec.SidebarBg},
			{"TimelineVisualSelection/Text", u.Text, gui.BlendOver(gui.VisualSelectionBg(spec), u.Surface)},
			{"ComposerVisualSelection/Text", u.Text, gui.BlendOver(gui.VisualSelectionBg(spec), spec.ComposerBg)},
			{"SearchHighlight/Surface", u.Text, gui.BlendOver(spec.SearchHighlightBg, u.Surface)},
			{"SearchHighlight/Background", u.Text, gui.BlendOver(spec.SearchHighlightBg, u.Background)},
			{"StatusBarPrimaryCtx/SidebarBg", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), spec.SidebarBg)},
			// Multi-agent UX controls (Branch Toolbar, Sidebar)
			{"EnvModeWorktreePill/Accent", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), u.Background)},
			{"EnvModeLocal/Text", u.Text, u.Surface},
			{"SharedWorktreeWarning/Text", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), u.Background)},
			{"SidebarBranchBadge/Accent", u.Accent, spec.SidebarBg},
			{"SidebarBranchBadgeSelected/Accent", u.Accent, u.SurfaceHover},
			// Peer Collaboration UI contrast pairs (WCAG 2.1 AA >= 4.5:1)
			{"PeerCardKindInfo/TrayPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindInfo/HoverPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.SurfaceHover)},
			{"PeerCardKindQuestion/TrayPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindQuestion/HoverPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.SurfaceHover)},
			{"PeerCardKindAnswer/TrayPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindAnswer/HoverPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.SurfaceHover)},
			{"PeerCardKindAlert/TrayPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindAlert/HoverPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), u.SurfaceHover)},
			{"PeerCardKindHandoff/TrayPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindSpawn/TrayPill", spawnFg, gui.BlendOver(spawnBg, tok.TrayBg)},
			{"PeerCardKindSpawn/HoverPill", spawnFg, gui.BlendOver(spawnBg, u.SurfaceHover)},
			{"PeerCardKindClaim/NeutralCardBg", u.TextMuted, tok.CardBg},
			{"PeerCardJumpCTA/CardPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), tok.CardBg)},
			{"PeerCardJumpDisabled/TrayBg", u.TextMuted, tok.TrayBg},
			{"PeerCardReplyQuote/TrayBg", u.TextMuted, tok.TrayBg},
			{"PeerTurnRespondingTo/Background", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Background)},
			{"PeerTurnRespondingTo/Surface", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Surface)},
			{"SidebarOverlapPill/StatusApproval", tok.StatusApproval, tok.TrayBg},
			{"SidebarChildLineage/TrayBg", tok.StatusPlan, tok.TrayBg},
			{"ThreadParentPill/HeaderActive", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), spec.HeaderBg)},
			{"ThreadParentPill/HeaderDeleted", u.TextMuted, tok.TrayBg},
			{"ApprovalBanner/Text/PeerWake", u.Text, gui.BlendOver(peerWakeCol.Alpha(0.12), u.Background)},
			{"ApprovalBadge/CardBg/PeerWake", peerWakeCol, tok.CardBg},
			{"ApprovalBanner/Text/PeerSpawn", u.Text, gui.BlendOver(peerSpawnCol.Alpha(0.12), u.Background)},
			{"ApprovalBadge/CardBg/PeerSpawn", peerSpawnCol, tok.CardBg},
			// Selvedge & Shuttle peer slip rest-state & docket contrast pairs (WCAG 2.1 AA >= 4.5:1)
			{"PeerSlipKindQuestion/BackgroundPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Background)},
			{"PeerSlipKindQuestion/SurfacePill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Surface)},
			{"PeerSlipKindAnswer/BackgroundPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Background)},
			{"PeerSlipKindAnswer/SurfacePill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Surface)},
			{"PeerSlipKindAlert/BackgroundPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), u.Background)},
			{"PeerSlipKindAlert/SurfacePill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), u.Surface)},
			{"PeerSlipKindInfo/BackgroundPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Background)},
			{"PeerSlipKindInfo/SurfacePill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Surface)},
			{"PeerDocketBranchPill/TrayBg", u.TextMuted, tok.TrayBg},
			{"PeerDocketFooterMeta/CardBg", u.TextMuted, tok.CardBg},
			// Skein Markdown contrast pairs (WCAG 2.1 AA >= 4.5:1)
			{"MarkdownInlineCode/Text", u.Text, gui.BlendOver(u.Text.Alpha(0.09), u.Background)},
			{"MarkdownCodeBlockHeader/Muted", u.TextMuted, tok.TrayBg},
			{"MarkdownBlockquote/Text", u.Text, u.Background},
			{"MarkdownBlockquote/EditorialText", u.Text.Alpha(0.88), u.Background},
			{"MarkdownLink/Background", u.Accent, u.Background},
			// Colleague identity quartet (WCAG 2.1 AA >= 4.5:1 over surfaces + 0.14 alpha pills)
			{"Colleague1/Background", tok.Colleague1, u.Background},
			{"Colleague1/Surface", tok.Colleague1, u.Surface},
			{"Colleague1/CardBg", tok.Colleague1, tok.CardBg},
			{"Colleague1/TrayBg", tok.Colleague1, tok.TrayBg},
			{"Colleague1/SurfacePill", tok.Colleague1, gui.BlendOver(tok.Colleague1.Alpha(0.14), u.Surface)},
			{"Colleague1/CardPill", tok.Colleague1, gui.BlendOver(tok.Colleague1.Alpha(0.14), tok.CardBg)},
			{"Colleague2/Background", tok.Colleague2, u.Background},
			{"Colleague2/Surface", tok.Colleague2, u.Surface},
			{"Colleague2/CardBg", tok.Colleague2, tok.CardBg},
			{"Colleague2/TrayBg", tok.Colleague2, tok.TrayBg},
			{"Colleague2/SurfacePill", tok.Colleague2, gui.BlendOver(tok.Colleague2.Alpha(0.14), u.Surface)},
			{"Colleague2/CardPill", tok.Colleague2, gui.BlendOver(tok.Colleague2.Alpha(0.14), tok.CardBg)},
			{"Colleague3/Background", tok.Colleague3, u.Background},
			{"Colleague3/Surface", tok.Colleague3, u.Surface},
			{"Colleague3/CardBg", tok.Colleague3, tok.CardBg},
			{"Colleague3/TrayBg", tok.Colleague3, tok.TrayBg},
			{"Colleague3/SurfacePill", tok.Colleague3, gui.BlendOver(tok.Colleague3.Alpha(0.14), u.Surface)},
			{"Colleague3/CardPill", tok.Colleague3, gui.BlendOver(tok.Colleague3.Alpha(0.14), tok.CardBg)},
			{"Colleague4/Background", tok.Colleague4, u.Background},
			{"Colleague4/Surface", tok.Colleague4, u.Surface},
			{"Colleague4/CardBg", tok.Colleague4, tok.CardBg},
			{"Colleague4/TrayBg", tok.Colleague4, tok.TrayBg},
			{"Colleague4/SurfacePill", tok.Colleague4, gui.BlendOver(tok.Colleague4.Alpha(0.14), u.Surface)},
			{"Colleague4/CardPill", tok.Colleague4, gui.BlendOver(tok.Colleague4.Alpha(0.14), tok.CardBg)},
		}

		for idx, chk := range checks {
			ratio := gui.ContrastRatio(chk.fg, chk.bg)
			if idx >= 40 {
				t.Logf("theme %-10s AA %-32s = %.2f:1", spec.Name, chk.name, ratio)
			}
			if ratio < minAA {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, chk.name, ratio, minAA, chk.fg, chk.bg)
			}
		}

		// WCAG 2.1 SC 1.4.11 Non-text Contrast (>= 3.0:1) for UI component borders & indicators.
		nonTextChecks := []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"PrimaryBtnBg/ComposerBg", tok.PrimaryBtnBg, spec.ComposerBg},
			{"FocusNormal/ComposerBg", spec.FocusNormal, spec.ComposerBg},
			{"FocusNormal/Background", spec.FocusNormal, u.Background},
			{"StatusInsert/ComposerBg", spec.StatusInsert, spec.ComposerBg},
			{"StatusVisual/ComposerBg", spec.StatusVisual, spec.ComposerBg},
			{"StatusTerm/SidebarBg", spec.StatusTerm, spec.SidebarBg},
			{"StatusCommand/ComposerBg", spec.StatusCommand, spec.ComposerBg},
			{"EnvModeWorktree/Border", u.Accent.Alpha(0.75), u.Background},
			{"SharedWorktreeWarning/Border", spec.BadgeWarning.Alpha(0.75), u.Background},
			{"ModalErrorCard/Border", spec.BadgeDeletion.Alpha(0.75), spec.ComposerBg},
			// Selvedge & Shuttle non-text glyphs (WCAG 2.1 SC 1.4.11 >= 3.0:1)
			{"PeerSnag/Background", tok.StatusApproval.Alpha(0.90), u.Background},
			{"PeerSnag/Surface", tok.StatusApproval.Alpha(0.90), u.Surface},
		}
		for _, kh := range []struct {
			name string
			col  style.Color
		}{
			{"Question", tok.StatusWorking},
			{"Answer", tok.StatusDone},
			{"Alert", tok.StatusApproval},
			{"Info", tok.StatusPlan},
			{"Claim", u.TextMuted},
		} {
			nonTextChecks = append(nonTextChecks,
				struct {
					name string
					fg   style.Color
					bg   style.Color
				}{"PeerKnot/" + kh.name + "/Background", kh.col, u.Background},
				struct {
					name string
					fg   style.Color
					bg   style.Color
				}{"PeerKnot/" + kh.name + "/Surface", kh.col, u.Surface},
				struct {
					name string
					fg   style.Color
					bg   style.Color
				}{"PeerRing/" + kh.name + "/Background", kh.col.Alpha(0.85), u.Background},
				struct {
					name string
					fg   style.Color
					bg   style.Color
				}{"PeerRelayStitch/" + kh.name + "/Background", gui.PeerRelayStitchColor(spec, kh.col), u.Background},
				struct {
					name string
					fg   style.Color
					bg   style.Color
				}{"PeerBridgeShuttle/" + kh.name + "/CardBg", kh.col, tok.CardBg},
			)
		}

		for _, chk := range nonTextChecks {
			ratio := gui.ContrastRatio(chk.fg, chk.bg)
			t.Logf("theme %-10s SC1.4.11 %-26s = %.2f:1", spec.Name, chk.name, ratio)
			if ratio < minNonText {
				t.Errorf("theme %q %s failed WCAG 2.1 SC 1.4.11 non-text contrast: %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, chk.name, ratio, minNonText, chk.fg, chk.bg)
			}
		}

		// Modal border distinctness (P0-2) & zero-alpha Transparent token check.
		if spec.FocusNormal == spec.StatusInsert {
			t.Errorf("theme %q FocusNormal (%+v) collides with StatusInsert (%+v)", spec.Name, spec.FocusNormal, spec.StatusInsert)
		}
		if spec.FocusNormal == spec.StatusVisual {
			t.Errorf("theme %q FocusNormal (%+v) collides with StatusVisual (%+v)", spec.Name, spec.FocusNormal, spec.StatusVisual)
		}
		if spec.StatusInsert == spec.StatusVisual {
			t.Errorf("theme %q StatusInsert (%+v) collides with StatusVisual (%+v)", spec.Name, spec.StatusInsert, spec.StatusVisual)
		}
		if spec.Transparent != style.RGBA(0, 0, 0, 0) {
			t.Errorf("theme %q Transparent = %+v, want RGBA(0,0,0,0)", spec.Name, spec.Transparent)
		}
		// Colleague identity quartet distinctness, non-error separation, and tone-index wrap.
		colleagues := []style.Color{tok.Colleague1, tok.Colleague2, tok.Colleague3, tok.Colleague4}
		for i, c := range colleagues {
			if c.A != 255 {
				t.Errorf("theme %q Colleague%d must be opaque, got A=%d", spec.Name, i+1, c.A)
			}
			if c == spec.BadgeDeletion || c == tok.StatusFailed {
				t.Errorf("theme %q Colleague%d (%+v) collides with error hue", spec.Name, i+1, c)
			}
			for j := i + 1; j < len(colleagues); j++ {
				if c == colleagues[j] {
					t.Errorf("theme %q Colleague%d duplicates Colleague%d (%+v)", spec.Name, i+1, j+1, c)
				}
			}
			if got := gui.ColleagueToneColor(spec, i); got != c {
				t.Errorf("theme %q ColleagueToneColor(%d) = %+v, want %+v", spec.Name, i, got, c)
			}
			if got := gui.ColleagueToneColor(spec, i+4); got != c {
				t.Errorf("theme %q ColleagueToneColor(%d) = %+v, want %+v", spec.Name, i+4, got, c)
			}
		}
		if got := gui.ColleagueToneColor(spec, -1); got != tok.Colleague4 {
			t.Errorf("theme %q ColleagueToneColor(-1) = %+v, want Colleague4 (%+v)", spec.Name, got, tok.Colleague4)
		}
		emptySpec := gui.ThemeSpec{Tokens: gui.SurfaceTokens{StatusPlan: tok.StatusPlan}}
		if got := gui.ColleagueToneColor(emptySpec, 0); got != tok.StatusPlan {
			t.Errorf("empty ColleagueToneColor(0) = %+v, want fallback StatusPlan (%+v)", got, tok.StatusPlan)
		}
		// Verify MyGo PrimaryButton AccentText meets AA as well.
		if ratio := gui.ContrastRatio(u.AccentText, u.Accent); ratio < minAA {
			t.Errorf("theme %q UI.AccentText vs UI.Accent failed WCAG AA: %.2f:1 < %.1f:1 (AccentText=%+v Accent=%+v)",
				spec.Name, ratio, minAA, u.AccentText, u.Accent)
		}

		// Verify Dusk Dark & Dusk Light maintain a clear 3-step surface luminance hierarchy
		// (outer InsetFrameBg vs center UI.Background vs elevated CardBg, and SidebarBg vs Background).
		if spec.Name == "Dusk Dark" || spec.Name == "Dusk Light" {
			if tok.InsetFrameBg == u.Background {
				t.Errorf("theme %q zero-contrast regression: InsetFrameBg == UI.Background (%+v)", spec.Name, tok.InsetFrameBg)
			}
			if tok.InsetFrameBg == tok.CardBg {
				t.Errorf("theme %q zero-contrast regression: InsetFrameBg == CardBg (%+v)", spec.Name, tok.InsetFrameBg)
			}
			if u.Background == tok.CardBg {
				t.Errorf("theme %q zero-contrast regression: UI.Background == CardBg (%+v)", spec.Name, u.Background)
			}
			if spec.SidebarBg == u.Background {
				t.Errorf("theme %q zero-contrast regression: SidebarBg == UI.Background (%+v)", spec.Name, spec.SidebarBg)
			}
		}
	}

	// QR code foreground (#111318) vs background (#ffffff) must remain >= 15:1 with 4-module quiet zone.
	qrRatio := gui.ContrastRatio(gui.QRForegroundColor(), gui.QRBackgroundColor())
	if qrRatio < 15.0 {
		t.Fatalf("QR foreground/background contrast = %.2f:1, want >= 15.0:1", qrRatio)
	}
	if q := gui.QRQuietZone(); q != 4 {
		t.Fatalf("QRQuietZone() = %d, want 4 per ISO/IEC 18004", q)
	}
}

func TestCustomTOMLThemeTokensMeetWCAGAA(t *testing.T) {
	dir := t.TempDir()
	raw := `
name = "Nord Dusk"
dark = true
accent = "#5e81ac"
background = "#2e3440"
surface = "#3b4252"
surface_hover = "#434c5e"
text = "#eceff4"
`
	if err := os.WriteFile(filepath.Join(dir, "nord-dusk.toml"), []byte(raw), 0o600); err != nil {
		t.Fatalf("write custom theme: %v", err)
	}
	loaded, diags := gui.LoadCustomThemes(dir)
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if len(loaded) != 1 {
		t.Fatalf("loaded len = %d, want 1", len(loaded))
	}
	spec := loaded[0]
	u := spec.UI
	tok := spec.Tokens
	if tok.GlyphStroke != gui.GlyphStrokeDark {
		t.Fatalf("custom dark theme GlyphStroke = %v, want %v", tok.GlyphStroke, gui.GlyphStrokeDark)
	}
	for _, chk := range []struct {
		name string
		fg   style.Color
		bg   style.Color
	}{
		{"StatusWorking/TrayBg", tok.StatusWorking, tok.TrayBg},
		{"StatusNeedsInput/TrayBg", tok.StatusNeedsInput, tok.TrayBg},
		{"StatusApproval/TrayBg", tok.StatusApproval, tok.TrayBg},
		{"StatusPlan/TrayBg", tok.StatusPlan, tok.TrayBg},
		{"StatusDone/TrayBg", tok.StatusDone, tok.TrayBg},
		{"StatusFailed/TrayBg", tok.StatusFailed, tok.TrayBg},
		{"StatusMuted/TrayBg", tok.StatusMuted, tok.TrayBg},
		{"MutedFileText/CardBg", tok.MutedFileText, tok.CardBg},
		{"ApprovalBanner/Text/Working", u.Text, gui.BlendOver(tok.StatusWorking.Alpha(0.12), u.Background)},
		{"ApprovalBanner/Text/Approval", u.Text, gui.BlendOver(tok.StatusApproval.Alpha(0.12), u.Background)},
		{"ApprovalBanner/Text/Failed", u.Text, gui.BlendOver(tok.StatusFailed.Alpha(0.12), u.Background)},
		{"ApprovalBadge/CardBg/Working", tok.StatusWorking, tok.CardBg},
		{"ApprovalBadge/CardBg/Approval", tok.StatusApproval, tok.CardBg},
		{"ApprovalBadge/CardBg/Failed", tok.StatusFailed, tok.CardBg},
		{"ActivitySummary/StatusWorking/TrayPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.TrayBg)},
		{"ActivitySummary/StatusDone/TrayPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.TrayBg)},
		{"ActivitySummary/StatusFailed/TrayPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), tok.TrayBg)},
		{"ActivityDetail/StatusWorking/CardPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.CardBg)},
		{"ActivityDetail/StatusDone/CardPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.CardBg)},
		{"ActivityDetail/StatusFailed/CardPill", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), tok.CardBg)},
		{"SecondaryStop/Rest", u.TextMuted, gui.BlendOver(tok.SecondaryBtnBg, spec.ComposerBg)},
		{"SecondaryStop/DangerHover", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), spec.ComposerBg)},
		{"SecondaryStop/DangerPressed", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.22), spec.ComposerBg)},
		{"SecondaryPill/Rest", u.Text, gui.BlendOver(tok.SecondaryBtnBg, spec.ComposerBg)},
		{"SecondaryPill/Hover", u.Text, gui.BlendOver(tok.SecondaryBtnHover, spec.ComposerBg)},
		{"SecondaryPill/Active", u.Text, gui.BlendOver(tok.SecondaryBtnActive, spec.ComposerBg)},
		{"ToolCallCard/StatusWorking", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Surface)},
		{"ToolCallCard/StatusDone", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Surface)},
		{"ToolCallCard/StatusFailed", tok.StatusFailed, gui.BlendOver(tok.StatusFailed.Alpha(0.14), u.Surface)},
		{"PeerSlipKindQuestion/BackgroundPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Background)},
		{"PeerSlipKindQuestion/SurfacePill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), u.Surface)},
		{"PeerSlipKindAnswer/BackgroundPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Background)},
		{"PeerSlipKindAnswer/SurfacePill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), u.Surface)},
		{"PeerSlipKindAlert/BackgroundPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), u.Background)},
		{"PeerSlipKindAlert/SurfacePill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), u.Surface)},
		{"PeerSlipKindInfo/BackgroundPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Background)},
		{"PeerSlipKindInfo/SurfacePill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), u.Surface)},
		{"Colleague1/Background", tok.Colleague1, u.Background},
		{"Colleague1/SurfacePill", tok.Colleague1, gui.BlendOver(tok.Colleague1.Alpha(0.14), u.Surface)},
		{"Colleague2/Background", tok.Colleague2, u.Background},
		{"Colleague2/SurfacePill", tok.Colleague2, gui.BlendOver(tok.Colleague2.Alpha(0.14), u.Surface)},
		{"Colleague3/Background", tok.Colleague3, u.Background},
		{"Colleague3/SurfacePill", tok.Colleague3, gui.BlendOver(tok.Colleague3.Alpha(0.14), u.Surface)},
		{"Colleague4/Background", tok.Colleague4, u.Background},
		{"Colleague4/SurfacePill", tok.Colleague4, gui.BlendOver(tok.Colleague4.Alpha(0.14), u.Surface)},
	} {
		if r := gui.ContrastRatio(chk.fg, chk.bg); r < 4.5 {
			t.Errorf("custom theme %s failed WCAG AA: %.2f:1 < 4.5:1", chk.name, r)
		}
	}
	for _, kh := range []struct {
		name string
		col  style.Color
	}{
		{"Question", tok.StatusWorking},
		{"Answer", tok.StatusDone},
		{"Alert", tok.StatusApproval},
		{"Info", tok.StatusPlan},
		{"Claim", u.TextMuted},
	} {
		for _, chk := range []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"PeerKnot/" + kh.name + "/Background", kh.col, u.Background},
			{"PeerKnot/" + kh.name + "/Surface", kh.col, u.Surface},
			{"PeerRing/" + kh.name + "/Background", kh.col.Alpha(0.85), u.Background},
			{"PeerRelayStitch/" + kh.name + "/Background", gui.PeerRelayStitchColor(spec, kh.col), u.Background},
			{"PeerBridgeShuttle/" + kh.name + "/CardBg", kh.col, tok.CardBg},
		} {
			if r := gui.ContrastRatio(chk.fg, chk.bg); r < 3.0 {
				t.Errorf("custom theme %s failed SC 1.4.11: %.2f:1 < 3.0:1", chk.name, r)
			}
		}
	}
	if r := gui.ContrastRatio(tok.StatusApproval.Alpha(0.90), u.Background); r < 3.0 {
		t.Errorf("custom theme PeerSnag/Background failed SC 1.4.11: %.2f:1 < 3.0:1", r)
	}
}

func TestCustomThemeFocusNormalAndTokens(t *testing.T) {
	dir := t.TempDir()

	writeTheme := func(filename, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filename), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", filename, err)
		}
	}

	// 1. Omitted focus_normal & omitted status_normal -> defaults to UI.Accent.
	writeTheme("01_default_accent.toml", `
name = "Custom Accent Default"
dark = true
accent = "#ff79c6"
`)
	// 2. Omitted focus_normal & high-contrast custom status_normal (>= 3.0 vs ComposerBg) -> uses StatusNormal.
	writeTheme("02_status_normal_hi.toml", `
name = "Custom StatusNormal Hi"
dark = true
accent = "#ff79c6"
composer_bg = "#171a23"
status_normal = "#8be9fd"
`)
	// 3. Omitted focus_normal & low-contrast custom status_normal (< 3.0 vs ComposerBg) -> falls back to UI.Accent.
	writeTheme("03_status_normal_lo.toml", `
name = "Custom StatusNormal Lo"
dark = true
accent = "#ff79c6"
composer_bg = "#171a23"
status_normal = "#282a36"
`)
	// 4. Explicit focus_normal & search_highlight_bg -> uses explicit values.
	writeTheme("04_explicit_focus.toml", `
name = "Custom Explicit Focus"
dark = false
focus_normal = "#0f766e"
search_highlight_bg = "#eab3083d"
`)

	specs, diags := gui.LoadCustomThemes(dir)
	if len(diags) > 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if len(specs) != 4 {
		t.Fatalf("got %d specs, want 4", len(specs))
	}

	if got, want := specs[0].FocusNormal, style.Hex("#ff79c6"); got != want {
		t.Errorf("01 FocusNormal = %+v, want %+v", got, want)
	}
	if got, want := specs[1].FocusNormal, style.Hex("#8be9fd"); got != want {
		t.Errorf("02 FocusNormal = %+v, want %+v", got, want)
	}
	if got, want := specs[2].FocusNormal, style.Hex("#ff79c6"); got != want {
		t.Errorf("03 FocusNormal = %+v, want %+v", got, want)
	}
	if got, want := specs[3].FocusNormal, style.Hex("#0f766e"); got != want {
		t.Errorf("04 FocusNormal = %+v, want %+v", got, want)
	}
	if specs[3].SearchHighlightBg.A == 0 || specs[3].SearchHighlightBg.A == 255 {
		t.Errorf("04 SearchHighlightBg alpha = %d, expected translucent alpha from #eab3083d", specs[3].SearchHighlightBg.A)
	}
	for _, s := range specs {
		if s.Transparent != style.RGBA(0, 0, 0, 0) {
			t.Errorf("%q Transparent = %+v, want RGBA(0,0,0,0)", s.Name, s.Transparent)
		}
		tok := s.Tokens
		spawnFg, spawnBg, _ := gui.PeerKindBadgeStyle(s, protocol.PeerMsgSpawn)
		peerWakeCol := gui.ApprovalBoundaryColor(s, protocol.BoundaryPeerWake)
		peerSpawnCol := gui.ApprovalBoundaryColor(s, protocol.BoundaryPeerSpawn)
		peerChecks := []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"PeerCardKindInfo/TrayPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindQuestion/TrayPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindAnswer/TrayPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindAlert/TrayPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), tok.TrayBg)},
			{"PeerCardKindSpawn/TrayPill", spawnFg, gui.BlendOver(spawnBg, tok.TrayBg)},
			{"PeerCardKindClaim/NeutralCardBg", s.UI.TextMuted, tok.CardBg},
			{"PeerCardReplyQuote/TrayBg", s.UI.TextMuted, tok.TrayBg},
			{"PeerTurnRespondingTo/Background", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), s.UI.Background)},
			{"PeerTurnRespondingTo/Surface", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), s.UI.Surface)},
			{"SidebarOverlapPill/StatusApproval", tok.StatusApproval, tok.TrayBg},
			{"SidebarChildLineage/TrayBg", tok.StatusPlan, tok.TrayBg},
			{"ThreadParentPill/HeaderActive", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), s.HeaderBg)},
			{"ApprovalBadge/CardBg/PeerWake", peerWakeCol, tok.CardBg},
			{"ApprovalBadge/CardBg/PeerSpawn", peerSpawnCol, tok.CardBg},
			{"PeerSlipKindQuestion/BackgroundPill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), s.UI.Background)},
			{"PeerSlipKindQuestion/SurfacePill", tok.StatusWorking, gui.BlendOver(tok.StatusWorking.Alpha(0.14), s.UI.Surface)},
			{"PeerSlipKindAnswer/BackgroundPill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), s.UI.Background)},
			{"PeerSlipKindAnswer/SurfacePill", tok.StatusDone, gui.BlendOver(tok.StatusDone.Alpha(0.14), s.UI.Surface)},
			{"PeerSlipKindAlert/BackgroundPill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), s.UI.Background)},
			{"PeerSlipKindAlert/SurfacePill", tok.StatusApproval, gui.BlendOver(tok.StatusApproval.Alpha(0.14), s.UI.Surface)},
			{"PeerSlipKindInfo/BackgroundPill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), s.UI.Background)},
			{"PeerSlipKindInfo/SurfacePill", tok.StatusPlan, gui.BlendOver(tok.StatusPlan.Alpha(0.14), s.UI.Surface)},
			{"PeerDocketBranchPill/TrayBg", s.UI.TextMuted, tok.TrayBg},
			{"PeerDocketFooterMeta/CardBg", s.UI.TextMuted, tok.CardBg},
		}
		for _, chk := range peerChecks {
			if ratio := gui.ContrastRatio(chk.fg, chk.bg); ratio < 4.5 {
				t.Errorf("custom theme %q %s failed WCAG AA: %.2f:1 < 4.5:1", s.Name, chk.name, ratio)
			}
		}
		for _, kh := range []struct {
			name string
			col  style.Color
		}{
			{"Question", tok.StatusWorking},
			{"Answer", tok.StatusDone},
			{"Alert", tok.StatusApproval},
			{"Info", tok.StatusPlan},
			{"Claim", s.UI.TextMuted},
		} {
			for _, chk := range []struct {
				name string
				fg   style.Color
				bg   style.Color
			}{
				{"PeerKnot/" + kh.name + "/Background", kh.col, s.UI.Background},
				{"PeerKnot/" + kh.name + "/Surface", kh.col, s.UI.Surface},
				{"PeerRing/" + kh.name + "/Background", kh.col.Alpha(0.85), s.UI.Background},
				{"PeerRelayStitch/" + kh.name + "/Background", gui.PeerRelayStitchColor(s, kh.col), s.UI.Background},
				{"PeerBridgeShuttle/" + kh.name + "/CardBg", kh.col, tok.CardBg},
			} {
				if ratio := gui.ContrastRatio(chk.fg, chk.bg); ratio < 3.0 {
					t.Errorf("custom theme %q %s failed SC 1.4.11: %.2f:1 < 3.0:1", s.Name, chk.name, ratio)
				}
			}
		}
		if ratio := gui.ContrastRatio(tok.StatusApproval.Alpha(0.90), s.UI.Background); ratio < 3.0 {
			t.Errorf("custom theme %q PeerSnag/Background failed SC 1.4.11: %.2f:1 < 3.0:1", s.Name, ratio)
		}
	}
}

func TestBuiltinThemesHaveAchromaticBaseSurfaces(t *testing.T) {
	absDiff := func(a, b uint8) int {
		if a >= b {
			return int(a - b)
		}
		return int(b - a)
	}
	assertExactAchromatic := func(themeName, tokenName string, c style.Color) {
		t.Helper()
		srgb := c.SRGB()
		if srgb.R != srgb.G || srgb.G != srgb.B {
			t.Errorf("theme %q %s is not strictly achromatic (R==G==B): got R=%d G=%d B=%d A=%d",
				themeName, tokenName, srgb.R, srgb.G, srgb.B, srgb.A)
		}
	}
	assertRampAchromatic := func(themeName, tokenName string, c style.Color) {
		t.Helper()
		srgb := c.SRGB()
		if absDiff(srgb.R, srgb.G) > 1 || absDiff(srgb.G, srgb.B) > 1 || absDiff(srgb.R, srgb.B) > 1 {
			t.Errorf("theme %q %s exceeds achromatic ramp tolerance (|channel diff| <= 1): got R=%d G=%d B=%d A=%d",
				themeName, tokenName, srgb.R, srgb.G, srgb.B, srgb.A)
		}
	}

	genThemes := gui.GeneratedOrderedThemes()
	builtins := gui.BuiltinThemes()
	if len(genThemes) != 6 || len(builtins) != 6 {
		t.Fatalf("expected 6 generated and 6 built-in themes, got %d and %d", len(genThemes), len(builtins))
	}

	for _, gp := range genThemes {
		directGen := []struct {
			name string
			hex  string
		}{
			{"Generated.Background", gp.Background},
			{"Generated.Surface", gp.Surface},
			{"Generated.SurfaceHover", gp.SurfaceHover},
			{"Generated.SurfaceInset", gp.SurfaceInset},
			{"Generated.HeaderBg", gp.HeaderBg},
			{"Generated.ComposerBg", gp.ComposerBg},
			{"Generated.InsetFrameBg", gp.InsetFrameBg},
			{"Generated.PopoverBg", gp.PopoverBg},
			{"Generated.SliderTrackBg", gp.SliderTrackBg},
			{"Generated.BorderSubtle", gp.BorderSubtle},
			{"Generated.BorderControl", gp.BorderControl},
			{"Generated.Text", gp.Text},
			{"Generated.TextMuted", gp.TextMuted},
			{"Generated.AccentText", gp.AccentText},
		}
		for _, item := range directGen {
			assertExactAchromatic(gp.Name, item.name, style.Hex(item.hex))
		}
	}

	for _, spec := range builtins {
		u := spec.UI
		tok := spec.Tokens

		directTokens := []struct {
			name string
			col  style.Color
		}{
			{"UI.Background", u.Background},
			{"UI.Surface", u.Surface},
			{"UI.SurfaceHover", u.SurfaceHover},
			{"UI.Border", u.Border},
			{"UI.Text", u.Text},
			{"UI.TextMuted", u.TextMuted},
			{"SidebarBg", spec.SidebarBg},
			{"HeaderBg", spec.HeaderBg},
			{"ComposerBg", spec.ComposerBg},
			{"Tokens.InsetFrameBg", tok.InsetFrameBg},
			{"Tokens.CardBg", tok.CardBg},
			{"Tokens.TrayBg", tok.TrayBg},
			{"Tokens.PopoverBg", tok.PopoverBg},
			{"Tokens.SliderTrackBg", tok.SliderTrackBg},
			{"Tokens.HairlineBorder", tok.HairlineBorder},
			{"Tokens.MenuSelectedBg", tok.MenuSelectedBg},
			{"Tokens.DropScrim", tok.DropScrim},
			{"Tokens.BackdropScrim", tok.BackdropScrim},
			{"Tokens.ComposerShadow", tok.ComposerShadow},
			{"Tokens.ModalShadow", tok.ModalShadow},
			{"Tokens.PrimaryBtnBg", tok.PrimaryBtnBg},
			{"Tokens.PrimaryBtnHoverBg", tok.PrimaryBtnHoverBg},
			{"Tokens.PrimaryBtnActiveBg", tok.PrimaryBtnActiveBg},
			{"Tokens.PrimaryBtnText", tok.PrimaryBtnText},
			{"Tokens.SecondaryBtnBg", tok.SecondaryBtnBg},
			{"Tokens.SecondaryBtnHover", tok.SecondaryBtnHover},
			{"Tokens.SecondaryBtnActive", tok.SecondaryBtnActive},
		}
		for _, item := range directTokens {
			assertExactAchromatic(spec.Name, item.name, item.col)
		}

		derivedRamps := []struct {
			name string
			col  style.Color
		}{
			{"Tokens.SidebarHoverBg", tok.SidebarHoverBg},
			{"Tokens.SidebarPressedBg", tok.SidebarPressedBg},
			{"Tokens.SidebarSelectedBg", tok.SidebarSelectedBg},
			{"Tokens.InsetSidebarHoverBg", tok.InsetSidebarHoverBg},
			{"Tokens.InsetSidebarPressedBg", tok.InsetSidebarPressedBg},
			{"Tokens.InsetSidebarSelectedBg", tok.InsetSidebarSelectedBg},
			{"Tokens.MutedFileText", tok.MutedFileText},
			{"Tokens.StatusMuted", tok.StatusMuted},
		}
		for _, item := range derivedRamps {
			assertRampAchromatic(spec.Name, item.name, item.col)
		}
	}
}
