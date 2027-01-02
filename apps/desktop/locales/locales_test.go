package locales_test

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/xinghe98/skein/apps/desktop/locales"
)

func TestCatalogKeyParityAndNonEmpty(t *testing.T) {
	enKeys := readCatalogKeys(t, "en-US.json")
	zhKeys := readCatalogKeys(t, "zh-CN.json")

	for k, v := range enKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("en-US.json key %q has empty message", k)
		}
		if _, ok := zhKeys[k]; !ok {
			t.Errorf("zh-CN.json is missing key %q present in en-US.json", k)
		}
	}

	var extra []string
	for k, v := range zhKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("zh-CN.json key %q has empty message", k)
		}
		if _, ok := enKeys[k]; !ok {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Errorf("zh-CN.json contains extra keys not in en-US.json: %v", extra)
	}
}

func TestGeneratedCatalogSwitching(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	if got := en.SidebarSettings(); got != "Settings" {
		t.Fatalf("en-US SidebarSettings = %q, want %q", got, "Settings")
	}
	if got := zh.SidebarSettings(); got != "设置" {
		t.Fatalf("zh-CN SidebarSettings = %q, want %q", got, "设置")
	}
	if got := en.SettingsRowEditorCmdDesc(); !strings.Contains(got, "{file}") || !strings.Contains(got, "{line}") {
		t.Fatalf("en-US SettingsRowEditorCmdDesc = %q, want literal {file} and {line}", got)
	}
	if got := zh.SettingsRowEditorCmdDesc(); !strings.Contains(got, "{file}") || !strings.Contains(got, "{line}") {
		t.Fatalf("zh-CN SettingsRowEditorCmdDesc = %q, want literal {file} and {line}", got)
	}
	if got := en.TimelineFilesChangedChip(2, 138, 7); !strings.Contains(got, "2 files changed") {
		t.Fatalf("en-US plural formatting unexpected: %q", got)
	}
	if got := zh.TimelineFilesChangedChip(2, 138, 7); !strings.Contains(got, "2 个文件变更") {
		t.Fatalf("zh-CN plural formatting unexpected: %q", got)
	}
	if got := zh.ErrWorktreeConflict("feat/wss"); !strings.Contains(got, "feat/wss") {
		t.Fatalf("zh-CN ErrWorktreeConflict unexpected: %q", got)
	}
	if got := en.ImeCapsuleGuard(); !strings.Contains(got, "ASCII") {
		t.Fatalf("en-US ImeCapsuleGuard unexpected: %q", got)
	}
	if got := en.DiagBannerTitle("config.toml", 4, 12, "bad enum"); !strings.Contains(got, "config.toml:4:12") {
		t.Fatalf("en-US DiagBannerTitle unexpected: %q", got)
	}
	if got := zh.DiagBannerTitle("config.toml", 4, 12, "bad enum"); !strings.Contains(got, "config.toml:4:12") {
		t.Fatalf("zh-CN DiagBannerTitle unexpected: %q", got)
	}
	if got := en.SecurityModalTitle(); got == "" || zh.SecurityModalTitle() == "" {
		t.Fatalf("expected non-empty security modal titles")
	}
	if got := en.RemoteChannelRelayFallback(); !strings.Contains(got, "E2EE") {
		t.Fatalf("en-US RemoteChannelRelayFallback unexpected: %q", got)
	}
	if got := en.SyncingBadge(75); got != "↻ Syncing 75%" {
		t.Fatalf("en-US SyncingBadge(75) = %q, want %q", got, "↻ Syncing 75%")
	}
	if got := zh.SyncingBadge(75); got != "↻ 同步中 75%" {
		t.Fatalf("zh-CN SyncingBadge(75) = %q, want %q", got, "↻ 同步中 75%")
	}
	if got := zh.FlashPrompt("ssh", 0); !strings.Contains(got, "0 处匹配") {
		t.Fatalf("zh-CN FlashPrompt unexpected: %q", got)
	}
	if got := en.FlashPrompt("ssh", 1); !strings.Contains(got, "1 match") {
		t.Fatalf("en-US FlashPrompt unexpected: %q", got)
	}
	if got := zh.HeaderOpenEditor("cursor"); !strings.Contains(got, "cursor") {
		t.Fatalf("zh-CN HeaderOpenEditor unexpected: %q", got)
	}
	if got := en.TimelineToastCopiedMsg(1); got != "Copied message (1 char)" {
		t.Fatalf("en-US TimelineToastCopiedMsg(1) = %q", got)
	}
	if got := en.TimelineToastCopiedMsg(128); got != "Copied message (128 chars)" {
		t.Fatalf("en-US TimelineToastCopiedMsg(128) = %q", got)
	}
	if got := zh.TimelineToastCopiedMsg(128); got != "已复制整条消息（128 字符）" {
		t.Fatalf("zh-CN TimelineToastCopiedMsg = %q", got)
	}
	if got := en.TimelineToastCopiedCode(1); got != "Copied code block (1 line)" {
		t.Fatalf("en-US TimelineToastCopiedCode(1) = %q", got)
	}
	if got := en.TimelineToastCopiedCode(12); got != "Copied code block (12 lines)" {
		t.Fatalf("en-US TimelineToastCopiedCode(12) = %q", got)
	}
	if got := zh.TimelineToastCopiedCode(12); got != "已复制代码块（12 行）" {
		t.Fatalf("zh-CN TimelineToastCopiedCode = %q", got)
	}
	if got := en.TimelineToastCopiedSelection(1); got != "Copied selection (1 char)" {
		t.Fatalf("en-US TimelineToastCopiedSelection(1) = %q", got)
	}
	if got := en.TimelineToastCopiedSelection(42); got != "Copied selection (42 chars)" {
		t.Fatalf("en-US TimelineToastCopiedSelection(42) = %q", got)
	}
	if got := zh.TimelineToastCopiedSelection(42); got != "已复制选区内容（42 字符）" {
		t.Fatalf("zh-CN TimelineToastCopiedSelection = %q", got)
	}
	if got := en.TimelineCodeFocusedBadge(1); got != "Code #1 · yc copy" {
		t.Fatalf("en-US TimelineCodeFocusedBadge(1) = %q", got)
	}
	if got := en.TimelineCodeFocusedBadge(3); got != "Code #3 · yc copy" {
		t.Fatalf("en-US TimelineCodeFocusedBadge(3) = %q", got)
	}
	if got := zh.TimelineCodeFocusedBadge(3); got != "代码块 #3 · 按 yc 复制" {
		t.Fatalf("zh-CN TimelineCodeFocusedBadge = %q", got)
	}
	if got := en.TimelineVisualBanner(); got != "VISUAL · y copy · Esc exit" {
		t.Fatalf("en-US TimelineVisualBanner = %q", got)
	}
	if got := zh.TimelineVisualBanner(); got != "VISUAL · 按 y 复制 · Esc 退出" {
		t.Fatalf("zh-CN TimelineVisualBanner = %q", got)
	}
	if got := en.TimelineNoCodeBlock(); got != "No fenced code block found in this thread" {
		t.Fatalf("en-US TimelineNoCodeBlock = %q", got)
	}
	if got := zh.TimelineNoCodeBlock(); got != "当前对话时间线中没有代码块" {
		t.Fatalf("zh-CN TimelineNoCodeBlock = %q", got)
	}
	if got := zh.TimelineSearchPlaceholder(); got != "在对话时间线中搜索…（Enter 确认，Esc 关闭）" {
		t.Fatalf("zh-CN TimelineSearchPlaceholder = %q", got)
	}
	if got := en.TimelineSearchMatches(2, 7); got != "2/7" {
		t.Fatalf("en-US TimelineSearchMatches = %q", got)
	}
	if got := zh.TimelineSearchMatches(2, 7); got != "2/7" {
		t.Fatalf("zh-CN TimelineSearchMatches = %q", got)
	}
	if got := en.ComposerPlaceholderNormal("i", "hjkl"); got != "Click or press i to ask Agent… (NORMAL: hjkl navigate)" {
		t.Fatalf("en-US ComposerPlaceholderNormal = %q", got)
	}
	if got := zh.ComposerPlaceholderNormal("i", "hjkl"); got != "点击或按 i 向 Agent 提问…（NORMAL：hjkl 导航）" {
		t.Fatalf("zh-CN ComposerPlaceholderNormal = %q", got)
	}
	if got := en.ComposerHintModal("k", "i"); got != "NORMAL · ↵ send · k timeline · i edit" {
		t.Fatalf("en-US ComposerHintModal = %q", got)
	}
	if got := zh.ComposerHintModal("k", "i"); got != "NORMAL · ↵ 发送 · k 对话时间线 · i 编辑" {
		t.Fatalf("zh-CN ComposerHintModal = %q", got)
	}
	if got := en.DiffHunkPosition(1, 5); got != "Hunk 1/5" {
		t.Fatalf("en-US DiffHunkPosition = %q", got)
	}
	if got := zh.DiffHunkPosition(1, 5); got != "变更块 1/5" {
		t.Fatalf("zh-CN DiffHunkPosition = %q", got)
	}
	if got := en.ApprovalShortcutHint("<Space>"); got != "Shortcuts: <Space>ay once · <Space>aa session · <Space>ad deny" {
		t.Fatalf("en-US ApprovalShortcutHint = %q", got)
	}
	if got := zh.ApprovalShortcutHint("<Space>"); got != "快捷键：<Space>ay 允许一次 · <Space>aa 本会话 · <Space>ad 拒绝" {
		t.Fatalf("zh-CN ApprovalShortcutHint = %q", got)
	}
	if got := zh.SettingsRowSubmitFocusDesc(); got != "发送消息后自动回到对话时间线，或继续留在输入框内" {
		t.Fatalf("zh-CN SettingsRowSubmitFocusDesc = %q", got)
	}
	if got := zh.SettingsSubmitFocusTimeline(); got != "对话时间线" {
		t.Fatalf("zh-CN SettingsSubmitFocusTimeline = %q", got)
	}
	if got := en.SettingsSecKeymapInspector(); got != "Effective Keybindings" {
		t.Fatalf("en-US SettingsSecKeymapInspector = %q", got)
	}
	if got := zh.SettingsSecKeymapInspector(); got != "当前生效键位速查表" {
		t.Fatalf("zh-CN SettingsSecKeymapInspector = %q", got)
	}
	if got := en.SettingsKeymapSourceTOML(); got != "keymap.toml" || zh.SettingsKeymapSourceTOML() != "keymap.toml" {
		t.Fatalf("SettingsKeymapSourceTOML unexpected: en=%q zh=%q", en.SettingsKeymapSourceTOML(), zh.SettingsKeymapSourceTOML())
	}

	// Verify newly added action descriptions, which-key groups, contexts, composer hints, keymap summary, and a11y labels.
	if got := en.ActionDescNavDown(); got != "Scroll or move down" || zh.ActionDescNavDown() != "向下滚动或移动" {
		t.Fatalf("ActionDescNavDown unexpected: en=%q zh=%q", en.ActionDescNavDown(), zh.ActionDescNavDown())
	}
	if got := en.ActionDescPTYLeave(); got != "Leave terminal back to timeline" || zh.ActionDescPTYLeave() != "退出终端回到对话时间线" {
		t.Fatalf("ActionDescPTYLeave unexpected: en=%q zh=%q", en.ActionDescPTYLeave(), zh.ActionDescPTYLeave())
	}
	if got := en.ActionDescRightTabPlan(); got != "Switch to Plan tab" || zh.ActionDescRightTabPlan() != "切换到计划标签页" {
		t.Fatalf("ActionDescRightTabPlan unexpected: en=%q zh=%q", en.ActionDescRightTabPlan(), zh.ActionDescRightTabPlan())
	}
	if got := en.WhichKeyGroupApproval(); got != "+approval" || zh.WhichKeyGroupApproval() != "+审批" {
		t.Fatalf("WhichKeyGroupApproval unexpected: en=%q zh=%q", en.WhichKeyGroupApproval(), zh.WhichKeyGroupApproval())
	}
	if got := en.WhichKeyGroupFoldView(); got != "+fold/view" || zh.WhichKeyGroupFoldView() != "+折叠/视图" {
		t.Fatalf("WhichKeyGroupFoldView unexpected: en=%q zh=%q", en.WhichKeyGroupFoldView(), zh.WhichKeyGroupFoldView())
	}
	if got := en.CtxNameTimeline(); got != "Timeline" || zh.CtxNameTimeline() != "对话时间线" {
		t.Fatalf("CtxNameTimeline unexpected: en=%q zh=%q", en.CtxNameTimeline(), zh.CtxNameTimeline())
	}
	if got := en.CtxNamePTY(); got != "Terminal" || zh.CtxNamePTY() != "终端" {
		t.Fatalf("CtxNamePTY unexpected: en=%q zh=%q", en.CtxNamePTY(), zh.CtxNamePTY())
	}
	if got := en.ComposerHintVisual(); got != "VISUAL · y copy · d delete · Esc normal" || zh.ComposerHintVisual() != "VISUAL · y 复制 · d 删除 · Esc 普通" {
		t.Fatalf("ComposerHintVisual unexpected: en=%q zh=%q", en.ComposerHintVisual(), zh.ComposerHintVisual())
	}
	if got := en.ComposerHintOpPending("2d"); got != "OP-PENDING (2d) · motion or Esc" {
		t.Fatalf("en-US ComposerHintOpPending = %q", got)
	}
	if got := zh.ComposerHintOpPending("2d"); got != "待命 (2d) · 输入范围或 Esc" {
		t.Fatalf("zh-CN ComposerHintOpPending = %q", got)
	}
	if got := en.ComposerEnterInsertBtn("i"); got != "i Edit" || zh.ComposerEnterInsertBtn("i") != "i 编辑" {
		t.Fatalf("ComposerEnterInsertBtn unexpected: en=%q zh=%q", en.ComposerEnterInsertBtn("i"), zh.ComposerEnterInsertBtn("i"))
	}
	if got := en.SettingsKeymapSearchSummary(1); !strings.HasPrefix(got, "1 active keybinding —") {
		t.Fatalf("en-US SettingsKeymapSearchSummary(1) = %q", got)
	}
	if got := en.SettingsKeymapSearchSummary(94); !strings.HasPrefix(got, "94 active keybindings —") {
		t.Fatalf("en-US SettingsKeymapSearchSummary(94) = %q", got)
	}
	if got := zh.SettingsKeymapSearchSummary(94); !strings.HasPrefix(got, "共 94 条生效键位 —") {
		t.Fatalf("zh-CN SettingsKeymapSearchSummary(94) = %q", got)
	}
	if got := en.SettingsGotoKeymapBtn(); got != "Inspect Keybindings →" || zh.SettingsGotoKeymapBtn() != "查看键位速查表 →" {
		t.Fatalf("SettingsGotoKeymapBtn unexpected: en=%q zh=%q", en.SettingsGotoKeymapBtn(), zh.SettingsGotoKeymapBtn())
	}
	if got := en.TimelineSearchMatchSnippet("foo()"); got != "Match: foo()" || zh.TimelineSearchMatchSnippet("foo()") != "命中：foo()" {
		t.Fatalf("TimelineSearchMatchSnippet unexpected: en=%q zh=%q", en.TimelineSearchMatchSnippet("foo()"), zh.TimelineSearchMatchSnippet("foo()"))
	}
	if got := en.TimelineSearchCloseLabel(); got != "Close timeline search" || zh.TimelineSearchCloseLabel() != "关闭对话时间线搜索" {
		t.Fatalf("TimelineSearchCloseLabel unexpected: en=%q zh=%q", en.TimelineSearchCloseLabel(), zh.TimelineSearchCloseLabel())
	}
	if got := en.DiffHunkPrevLabel(); got != "Previous diff hunk" || zh.DiffHunkPrevLabel() != "上一个变更块" {
		t.Fatalf("DiffHunkPrevLabel unexpected: en=%q zh=%q", en.DiffHunkPrevLabel(), zh.DiffHunkPrevLabel())
	}
	if got := en.DiffHunkNextLabel(); got != "Next diff hunk" || zh.DiffHunkNextLabel() != "下一个变更块" {
		t.Fatalf("DiffHunkNextLabel unexpected: en=%q zh=%q", en.DiffHunkNextLabel(), zh.DiffHunkNextLabel())
	}

	// Verify peer collaboration labels and ERR_PEER_* bilingual mappings.
	if got := en.ErrPeerDisabled(); !strings.Contains(got, "disabled") {
		t.Fatalf("en-US ErrPeerDisabled = %q", got)
	}
	if got := zh.ErrPeerDisabled(); !strings.Contains(got, "多会话协同") {
		t.Fatalf("zh-CN ErrPeerDisabled = %q", got)
	}
	if got := en.ErrPeerHopLimitExceeded(5, 4); !strings.Contains(got, "5/4") {
		t.Fatalf("en-US ErrPeerHopLimitExceeded = %q", got)
	}
	if got := zh.ErrPeerHopLimitExceeded(5, 4); !strings.Contains(got, "5/4") {
		t.Fatalf("zh-CN ErrPeerHopLimitExceeded = %q", got)
	}
	if got := en.ErrPeerRateLimited(15); !strings.Contains(got, "15s") {
		t.Fatalf("en-US ErrPeerRateLimited = %q", got)
	}
	if got := zh.ErrPeerRateLimited(15); !strings.Contains(got, "15 秒") {
		t.Fatalf("zh-CN ErrPeerRateLimited = %q", got)
	}
	if got := en.ErrPeerScopeDenied(); !strings.Contains(got, "scope") {
		t.Fatalf("en-US ErrPeerScopeDenied = %q", got)
	}
	if got := zh.ErrPeerScopeDenied(); !strings.Contains(got, "越权") {
		t.Fatalf("zh-CN ErrPeerScopeDenied = %q", got)
	}
	if got := en.ErrPeerTargetNotWorking("idle"); got != "Target session is not working (idle); non-working sessions are read-only." {
		t.Fatalf("en-US ErrPeerTargetNotWorking = %q", got)
	}
	if got := zh.ErrPeerTargetNotWorking("idle"); got != "目标会话当前未在运行中（idle）；非运行中会话仅支持只读查阅。" {
		t.Fatalf("zh-CN ErrPeerTargetNotWorking = %q", got)
	}
	if got := en.PeerCardJumpToThread(); got != "Jump to thread" || zh.PeerCardJumpToThread() != "跳转到对话" {
		t.Fatalf("PeerCardJumpToThread unexpected: en=%q zh=%q", en.PeerCardJumpToThread(), zh.PeerCardJumpToThread())
	}
	if got := en.SidebarOverlapTooltip(1, "router.go", "feat/b"); !strings.Contains(got, "1 file overlap") || !strings.Contains(got, "router.go") {
		t.Fatalf("en-US SidebarOverlapTooltip = %q", got)
	}
	if got := zh.SidebarOverlapTooltip(2, "router.go", "feat/b"); !strings.Contains(got, "2 个文件碰撞") || !strings.Contains(got, "router.go") {
		t.Fatalf("zh-CN SidebarOverlapTooltip = %q", got)
	}

	// Verify custom worktree naming submenu bilingual strings.
	if got := en.WorktreeNewBranchPlaceholder(); strings.Contains(got, "skein/<hex>") || !strings.Contains(got, "feat/login") {
		t.Fatalf("en-US WorktreeNewBranchPlaceholder = %q", got)
	}
	if got := zh.WorktreeNewBranchPlaceholder(); strings.Contains(got, "skein/<hex>") || !strings.Contains(got, "feat/login") {
		t.Fatalf("zh-CN WorktreeNewBranchPlaceholder = %q", got)
	}
	if got := en.WhereCreateTitle(); got != "New Worktree" || zh.WhereCreateTitle() != "新建工作树" {
		t.Fatalf("WhereCreateTitle unexpected: en=%q zh=%q", en.WhereCreateTitle(), zh.WhereCreateTitle())
	}
	if got := en.WhereCreateBaseHint("main"); got != "Based on main" || zh.WhereCreateBaseHint("main") != "基于分支：main" {
		t.Fatalf("WhereCreateBaseHint unexpected: en=%q zh=%q", en.WhereCreateBaseHint("main"), zh.WhereCreateBaseHint("main"))
	}
	if got := en.WhereCreateRequiredErr(); got == "" || zh.WhereCreateRequiredErr() == "" {
		t.Fatalf("WhereCreateRequiredErr unexpectedly empty")
	}
	if got := en.WhereCreateInvalidNameErr(); got == "" || zh.WhereCreateInvalidNameErr() == "" {
		t.Fatalf("WhereCreateInvalidNameErr unexpectedly empty")
	}

	// Verify auto-steer after turn tooltips and queue tray hint bilingual strings.
	if got := en.ComposerSendAfterTurnTooltip("Enter"); got != "Send now; automatically steers after this turn (Enter)" {
		t.Fatalf("en-US ComposerSendAfterTurnTooltip = %q", got)
	}
	if got := zh.ComposerSendAfterTurnTooltip("Enter"); got != "直接发送，本轮结束后自动引导（Enter）" {
		t.Fatalf("zh-CN ComposerSendAfterTurnTooltip = %q", got)
	}
	if got := en.QueueTrayAutoSteerHint(); got != "Auto-steers after this turn" {
		t.Fatalf("en-US QueueTrayAutoSteerHint = %q", got)
	}
	if got := zh.QueueTrayAutoSteerHint(); got != "本轮结束后自动引导" {
		t.Fatalf("zh-CN QueueTrayAutoSteerHint = %q", got)
	}

	// Verify compact aggregated activity summary and detail bilingual strings.
	if got := en.TimelineActivityRanCommands(1); got != "Ran 1 command" {
		t.Fatalf("en-US TimelineActivityRanCommands(1) = %q", got)
	}
	if got := en.TimelineActivityRanCommands(3); got != "Ran 3 commands" {
		t.Fatalf("en-US TimelineActivityRanCommands(3) = %q", got)
	}
	if got := zh.TimelineActivityRanCommands(3); got != "已运行 3 条命令" {
		t.Fatalf("zh-CN TimelineActivityRanCommands(3) = %q", got)
	}
	if got := en.TimelineActivitySummaryAll(1, 2, 1); got != "Ran 1 command, used 2 tools, and edited 1 file" {
		t.Fatalf("en-US TimelineActivitySummaryAll = %q", got)
	}
	if got := zh.TimelineActivitySummaryAll(1, 2, 1); got != "已运行 1 条命令、已使用 2 个工具并已编辑 1 个文件" {
		t.Fatalf("zh-CN TimelineActivitySummaryAll = %q", got)
	}
	if got := en.TimelineActivityRunningStatus(); got != "Running" || zh.TimelineActivityRunningStatus() != "处理中" {
		t.Fatalf("TimelineActivityRunningStatus unexpected: en=%q zh=%q", en.TimelineActivityRunningStatus(), zh.TimelineActivityRunningStatus())
	}
	if got := en.TimelineActivityOutputTruncated(2400); got != "(truncated, showing first 2,400 chars)" {
		t.Fatalf("en-US TimelineActivityOutputTruncated = %q", got)
	}
	if got := zh.TimelineActivityOutputTruncated(2400); !strings.Contains(got, "输出过长") || (!strings.Contains(got, "2,400") && !strings.Contains(got, "2400")) {
		t.Fatalf("zh-CN TimelineActivityOutputTruncated = %q", got)
	}
	if got := en.TimelineActivityCopyDetail(); got != "Copy" || zh.TimelineActivityCopyDetail() != "复制" {
		t.Fatalf("TimelineActivityCopyDetail unexpected: en=%q zh=%q", en.TimelineActivityCopyDetail(), zh.TimelineActivityCopyDetail())
	}
	if got := en.TimelineActivityCopiedDetail(); got != "Copied" || zh.TimelineActivityCopiedDetail() != "已复制" {
		t.Fatalf("TimelineActivityCopiedDetail unexpected: en=%q zh=%q", en.TimelineActivityCopiedDetail(), zh.TimelineActivityCopiedDetail())
	}
	if got := en.TimelineActivityRanSubagents(1, en.TimelineActivitySubagentsNounOne()); got != "Ran 1 subagent" {
		t.Fatalf("en-US TimelineActivityRanSubagents(1) = %q", got)
	}
	if got := en.TimelineActivityRanSubagents(3, en.TimelineActivitySubagentsNounOther()); got != "Ran 3 subagents" {
		t.Fatalf("en-US TimelineActivityRanSubagents(3) = %q", got)
	}
	if got := zh.TimelineActivityRanSubagents(1, zh.TimelineActivitySubagentsNounOne()); got != "已运行 1 个子代理" {
		t.Fatalf("zh-CN TimelineActivityRanSubagents(1) = %q", got)
	}
	if got := zh.TimelineActivityRanSubagents(3, zh.TimelineActivitySubagentsNounOther()); got != "已运行 3 个子代理" {
		t.Fatalf("zh-CN TimelineActivityRanSubagents(3) = %q", got)
	}

	// Verify 6-mode sidebar classification, 2-sort order, popover, and action descriptions.
	if got := en.SettingsRowSidebarSort(); got != "Sidebar Thread Sort" || zh.SettingsRowSidebarSort() != "侧栏会话排序" {
		t.Fatalf("SettingsRowSidebarSort unexpected: en=%q zh=%q", en.SettingsRowSidebarSort(), zh.SettingsRowSidebarSort())
	}
	if got := en.SettingsRowSidebarViewDesc(); !strings.Contains(got, "harness") || !strings.Contains(zh.SettingsRowSidebarViewDesc(), "引擎") {
		t.Fatalf("SettingsRowSidebarViewDesc unexpected: en=%q zh=%q", en.SettingsRowSidebarViewDesc(), zh.SettingsRowSidebarViewDesc())
	}
	if got := en.SettingsRowSidebarSortDesc(); !strings.Contains(got, "creation time") || !strings.Contains(zh.SettingsRowSidebarSortDesc(), "创建时间") {
		t.Fatalf("SettingsRowSidebarSortDesc unexpected: en=%q zh=%q", en.SettingsRowSidebarSortDesc(), zh.SettingsRowSidebarSortDesc())
	}
	if got := en.SidebarViewStatus(); got != "Status" || zh.SidebarViewStatus() != "按状态" {
		t.Fatalf("SidebarViewStatus unexpected: en=%q zh=%q", en.SidebarViewStatus(), zh.SidebarViewStatus())
	}
	if got := en.SidebarViewHost(); got != "Host" || zh.SidebarViewHost() != "按主机" {
		t.Fatalf("SidebarViewHost unexpected: en=%q zh=%q", en.SidebarViewHost(), zh.SidebarViewHost())
	}
	if got := en.SidebarViewHarness(); got != "Harness" || zh.SidebarViewHarness() != "按引擎" {
		t.Fatalf("SidebarViewHarness unexpected: en=%q zh=%q", en.SidebarViewHarness(), zh.SidebarViewHarness())
	}
	if got := en.SidebarViewRecent(); got != "Recent" || zh.SidebarViewRecent() != "最近" {
		t.Fatalf("SidebarViewRecent unexpected: en=%q zh=%q", en.SidebarViewRecent(), zh.SidebarViewRecent())
	}
	if got := en.SidebarSortUpdated(); got != "Last updated" || zh.SidebarSortUpdated() != "最近更新" {
		t.Fatalf("SidebarSortUpdated unexpected: en=%q zh=%q", en.SidebarSortUpdated(), zh.SidebarSortUpdated())
	}
	if got := en.SidebarSortCreated(); got != "Created" || zh.SidebarSortCreated() != "创建时间" {
		t.Fatalf("SidebarSortCreated unexpected: en=%q zh=%q", en.SidebarSortCreated(), zh.SidebarSortCreated())
	}
	if got := en.SidebarSortManual(); got != "Manual" || zh.SidebarSortManual() != "手动排序" {
		t.Fatalf("SidebarSortManual unexpected: en=%q zh=%q", en.SidebarSortManual(), zh.SidebarSortManual())
	}
	if got := en.SidebarGroupMenuLabel(); got != "Group & sort sessions" || zh.SidebarGroupMenuLabel() != "会话分组与排序" {
		t.Fatalf("SidebarGroupMenuLabel unexpected: en=%q zh=%q", en.SidebarGroupMenuLabel(), zh.SidebarGroupMenuLabel())
	}
	if got := en.SidebarGroupMenuTooltip("Projects", "Last updated"); got != "Group: Projects · Sort: Last updated" {
		t.Fatalf("en-US SidebarGroupMenuTooltip = %q", got)
	}
	if got := zh.SidebarGroupMenuTooltip("按项目", "最近更新"); got != "分组：按项目 · 排序：最近更新" {
		t.Fatalf("zh-CN SidebarGroupMenuTooltip = %q", got)
	}
	if got := en.SidebarGroupByLabel(); got != "Group by" || zh.SidebarGroupByLabel() != "分组方式" {
		t.Fatalf("SidebarGroupByLabel unexpected: en=%q zh=%q", en.SidebarGroupByLabel(), zh.SidebarGroupByLabel())
	}
	if got := en.SidebarSortByLabel(); got != "Sort by" || zh.SidebarSortByLabel() != "排序方式" {
		t.Fatalf("SidebarSortByLabel unexpected: en=%q zh=%q", en.SidebarSortByLabel(), zh.SidebarSortByLabel())
	}
	if got := en.SidebarSectionNeedsYou(); got != "Needs You" || zh.SidebarSectionNeedsYou() != "待你处理" {
		t.Fatalf("SidebarSectionNeedsYou unexpected: en=%q zh=%q", en.SidebarSectionNeedsYou(), zh.SidebarSectionNeedsYou())
	}
	if got := en.SidebarHostLocal(); got != "Local" || zh.SidebarHostLocal() != "本机" {
		t.Fatalf("SidebarHostLocal unexpected: en=%q zh=%q", en.SidebarHostLocal(), zh.SidebarHostLocal())
	}
	for _, pair := range [][2]string{
		{en.ActionDescSidebarViewProjects(), zh.ActionDescSidebarViewProjects()},
		{en.ActionDescSidebarViewAttention(), zh.ActionDescSidebarViewAttention()},
		{en.ActionDescSidebarViewStatus(), zh.ActionDescSidebarViewStatus()},
		{en.ActionDescSidebarViewHost(), zh.ActionDescSidebarViewHost()},
		{en.ActionDescSidebarViewHarness(), zh.ActionDescSidebarViewHarness()},
		{en.ActionDescSidebarViewRecent(), zh.ActionDescSidebarViewRecent()},
		{en.ActionDescSidebarSortUpdated(), zh.ActionDescSidebarSortUpdated()},
		{en.ActionDescSidebarSortCreated(), zh.ActionDescSidebarSortCreated()},
		{en.ActionDescSidebarSortManual(), zh.ActionDescSidebarSortManual()},
		{en.ActionDescSidebarToggleGroupMenu(), zh.ActionDescSidebarToggleGroupMenu()},
		{en.ActionDescSidebarCycleView(), zh.ActionDescSidebarCycleView()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("ActionDescSidebar* unexpectedly empty: %q / %q", pair[0], pair[1])
		}
	}

	// Verify which-key / shortcuts actions, plugins & extensions section, and VS Code-style Keyboard Shortcuts editor strings.
	if got := en.ActionDescWhichKeyShow(); got != "Show which-key popup" || zh.ActionDescWhichKeyShow() != "显示 Which-Key 键位提示" {
		t.Fatalf("ActionDescWhichKeyShow unexpected: en=%q zh=%q", en.ActionDescWhichKeyShow(), zh.ActionDescWhichKeyShow())
	}
	if got := en.ActionDescShortcutsOpen(); got != "Open Keyboard Shortcuts" || zh.ActionDescShortcutsOpen() != "打开快捷键设置" {
		t.Fatalf("ActionDescShortcutsOpen unexpected: en=%q zh=%q", en.ActionDescShortcutsOpen(), zh.ActionDescShortcutsOpen())
	}
	if got := en.SettingsSecPlugins(); got != "Plugins & Extensions" || zh.SettingsSecPlugins() != "插件与扩展" {
		t.Fatalf("SettingsSecPlugins unexpected: en=%q zh=%q", en.SettingsSecPlugins(), zh.SettingsSecPlugins())
	}
	if got := en.SettingsSecPluginsDesc(); !strings.Contains(got, "~/.skein/plugins/") || strings.Contains(strings.ToLower(got), "ported") || !strings.Contains(zh.SettingsSecPluginsDesc(), "~/.skein/plugins/") || strings.Contains(zh.SettingsSecPluginsDesc(), "移植") {
		t.Fatalf("SettingsSecPluginsDesc unexpected: en=%q zh=%q", en.SettingsSecPluginsDesc(), zh.SettingsSecPluginsDesc())
	}
	if got := en.TerminalTitle(); got != "Terminal Drawer" || zh.TerminalTitle() != "PTY 终端抽屉" {
		t.Fatalf("TerminalTitle unexpected: en=%q zh=%q", en.TerminalTitle(), zh.TerminalTitle())
	}
	if got := en.ActionDescModeTerminal(); got != "Focus PTY terminal drawer" || zh.ActionDescModeTerminal() != "聚焦 PTY 终端抽屉" {
		t.Fatalf("ActionDescModeTerminal unexpected: en=%q zh=%q", en.ActionDescModeTerminal(), zh.ActionDescModeTerminal())
	}
	if got := en.SettingsStatusbarLualine(); got != "Multi-segment" || zh.SettingsStatusbarLualine() != "多段" {
		t.Fatalf("SettingsStatusbarLualine unexpected: en=%q zh=%q", en.SettingsStatusbarLualine(), zh.SettingsStatusbarLualine())
	}
	if got := en.SettingsRowStatusbarDesc(); strings.Contains(strings.ToLower(got), "lualine") || strings.Contains(strings.ToLower(zh.SettingsRowStatusbarDesc()), "lualine") {
		t.Fatalf("SettingsRowStatusbarDesc unexpected: en=%q zh=%q", en.SettingsRowStatusbarDesc(), zh.SettingsRowStatusbarDesc())
	}
	if got := en.SettingsSecAboutRuntime(); got != "Version & Protocol" || zh.SettingsSecAboutRuntime() != "版本与协议" {
		t.Fatalf("SettingsSecAboutRuntime unexpected: en=%q zh=%q", en.SettingsSecAboutRuntime(), zh.SettingsSecAboutRuntime())
	}
	if got := en.SettingsPageAboutDesc(); strings.Contains(strings.ToLower(got), "runtime") || strings.Contains(zh.SettingsPageAboutDesc(), "运行环境") {
		t.Fatalf("SettingsPageAboutDesc unexpected: en=%q zh=%q", en.SettingsPageAboutDesc(), zh.SettingsPageAboutDesc())
	}
	if got := en.SettingsPluginStatusBuiltin(); got != "Built-in" || zh.SettingsPluginStatusBuiltin() != "内置已启用" {
		t.Fatalf("SettingsPluginStatusBuiltin unexpected: en=%q zh=%q", en.SettingsPluginStatusBuiltin(), zh.SettingsPluginStatusBuiltin())
	}
	if got := en.SettingsPluginStatusDisabled(); got != "Disabled" || zh.SettingsPluginStatusDisabled() != "已禁用" {
		t.Fatalf("SettingsPluginStatusDisabled unexpected: en=%q zh=%q", en.SettingsPluginStatusDisabled(), zh.SettingsPluginStatusDisabled())
	}
	if got := en.SettingsPluginStatusOverridden(); got != "Overridden" || zh.SettingsPluginStatusOverridden() != "用户覆盖" {
		t.Fatalf("SettingsPluginStatusOverridden unexpected: en=%q zh=%q", en.SettingsPluginStatusOverridden(), zh.SettingsPluginStatusOverridden())
	}
	if got := en.SettingsPluginStatusUser(); got != "User Plugin" || zh.SettingsPluginStatusUser() != "用户插件" {
		t.Fatalf("SettingsPluginStatusUser unexpected: en=%q zh=%q", en.SettingsPluginStatusUser(), zh.SettingsPluginStatusUser())
	}
	if got := en.SettingsPluginCustomizeBtn(); got != "Customize" || zh.SettingsPluginCustomizeBtn() != "自定义脚本" {
		t.Fatalf("SettingsPluginCustomizeBtn unexpected: en=%q zh=%q", en.SettingsPluginCustomizeBtn(), zh.SettingsPluginCustomizeBtn())
	}
	if got := en.SettingsPluginOpenScriptBtn(); got != "Open Script" || zh.SettingsPluginOpenScriptBtn() != "打开脚本" {
		t.Fatalf("SettingsPluginOpenScriptBtn unexpected: en=%q zh=%q", en.SettingsPluginOpenScriptBtn(), zh.SettingsPluginOpenScriptBtn())
	}
	if got := en.SettingsPluginUserPathLabel("~/.skein/plugins/custom.lua"); got != "Loaded from ~/.skein/plugins/custom.lua" {
		t.Fatalf("en-US SettingsPluginUserPathLabel = %q", got)
	}
	if got := zh.SettingsPluginUserPathLabel("~/.skein/plugins/custom.lua"); got != "加载自 ~/.skein/plugins/custom.lua" {
		t.Fatalf("zh-CN SettingsPluginUserPathLabel = %q", got)
	}
	if got := en.SettingsPluginActionsCount(1); got != "1 action" {
		t.Fatalf("en-US SettingsPluginActionsCount(1) = %q", got)
	}
	if got := en.SettingsPluginActionsCount(5); got != "5 actions" {
		t.Fatalf("en-US SettingsPluginActionsCount(5) = %q", got)
	}
	if got := zh.SettingsPluginActionsCount(5); got != "5 个动作" {
		t.Fatalf("zh-CN SettingsPluginActionsCount(5) = %q", got)
	}
	if got := en.SettingsPluginEmpty(); got != "No plugins discovered." || zh.SettingsPluginEmpty() != "未发现已加载插件。" {
		t.Fatalf("SettingsPluginEmpty unexpected: en=%q zh=%q", en.SettingsPluginEmpty(), zh.SettingsPluginEmpty())
	}

	if got := en.SettingsSecKeymapEditor(); got != "Keyboard Shortcuts" || zh.SettingsSecKeymapEditor() != "快捷键配置" {
		t.Fatalf("SettingsSecKeymapEditor unexpected: en=%q zh=%q", en.SettingsSecKeymapEditor(), zh.SettingsSecKeymapEditor())
	}
	if got := en.SettingsKeymapEditorDesc(); !strings.Contains(got, "keymap.toml") || !strings.Contains(zh.SettingsKeymapEditorDesc(), "keymap.toml") {
		t.Fatalf("SettingsKeymapEditorDesc unexpected: en=%q zh=%q", en.SettingsKeymapEditorDesc(), zh.SettingsKeymapEditorDesc())
	}
	if got := en.SettingsKeymapFilterAll(42); got != "All (42)" || zh.SettingsKeymapFilterAll(42) != "全部 (42)" {
		t.Fatalf("SettingsKeymapFilterAll unexpected: en=%q zh=%q", en.SettingsKeymapFilterAll(42), zh.SettingsKeymapFilterAll(42))
	}
	if got := en.SettingsKeymapFilterBound(30); got != "Bound (30)" || zh.SettingsKeymapFilterBound(30) != "已绑定 (30)" {
		t.Fatalf("SettingsKeymapFilterBound unexpected: en=%q zh=%q", en.SettingsKeymapFilterBound(30), zh.SettingsKeymapFilterBound(30))
	}
	if got := en.SettingsKeymapFilterUnbound(12); got != "Unbound (12)" || zh.SettingsKeymapFilterUnbound(12) != "未绑定 (12)" {
		t.Fatalf("SettingsKeymapFilterUnbound unexpected: en=%q zh=%q", en.SettingsKeymapFilterUnbound(12), zh.SettingsKeymapFilterUnbound(12))
	}
	if got := en.SettingsKeymapFilterCustom(3); got != "Custom (3)" || zh.SettingsKeymapFilterCustom(3) != "已自定义 (3)" {
		t.Fatalf("SettingsKeymapFilterCustom unexpected: en=%q zh=%q", en.SettingsKeymapFilterCustom(3), zh.SettingsKeymapFilterCustom(3))
	}
	if got := en.SettingsKeymapFilterConflict(2); got != "Conflicts (2)" || zh.SettingsKeymapFilterConflict(2) != "冲突 (2)" {
		t.Fatalf("SettingsKeymapFilterConflict unexpected: en=%q zh=%q", en.SettingsKeymapFilterConflict(2), zh.SettingsKeymapFilterConflict(2))
	}
	if got := en.SettingsKeymapSourceBuiltinPlugin(); got != "Built-in Plugin" || zh.SettingsKeymapSourceBuiltinPlugin() != "内置插件" {
		t.Fatalf("SettingsKeymapSourceBuiltinPlugin unexpected: en=%q zh=%q", en.SettingsKeymapSourceBuiltinPlugin(), zh.SettingsKeymapSourceBuiltinPlugin())
	}
	if got := en.SettingsKeymapSourceUnbound(); got != "Unbound" || zh.SettingsKeymapSourceUnbound() != "未绑定" {
		t.Fatalf("SettingsKeymapSourceUnbound unexpected: en=%q zh=%q", en.SettingsKeymapSourceUnbound(), zh.SettingsKeymapSourceUnbound())
	}
	if got := en.SettingsKeymapUnboundDash(); got != "Not set" || zh.SettingsKeymapUnboundDash() != "未设置" {
		t.Fatalf("SettingsKeymapUnboundDash unexpected: en=%q zh=%q", en.SettingsKeymapUnboundDash(), zh.SettingsKeymapUnboundDash())
	}
	if got := en.SettingsKeymapColActions(); got != "Edit" || zh.SettingsKeymapColActions() != "操作" {
		t.Fatalf("SettingsKeymapColActions unexpected: en=%q zh=%q", en.SettingsKeymapColActions(), zh.SettingsKeymapColActions())
	}
	if got := en.SettingsKeymapBtnSet(); got != "Set" || zh.SettingsKeymapBtnSet() != "设置" {
		t.Fatalf("SettingsKeymapBtnSet unexpected: en=%q zh=%q", en.SettingsKeymapBtnSet(), zh.SettingsKeymapBtnSet())
	}
	if got := en.SettingsKeymapBtnEdit(); got != "Edit" || zh.SettingsKeymapBtnEdit() != "修改" {
		t.Fatalf("SettingsKeymapBtnEdit unexpected: en=%q zh=%q", en.SettingsKeymapBtnEdit(), zh.SettingsKeymapBtnEdit())
	}
	if got := en.SettingsKeymapBtnAdd(); got != "+ Add" || zh.SettingsKeymapBtnAdd() != "+ 新增" {
		t.Fatalf("SettingsKeymapBtnAdd unexpected: en=%q zh=%q", en.SettingsKeymapBtnAdd(), zh.SettingsKeymapBtnAdd())
	}
	if got := en.SettingsKeymapBtnRemove(); got != "Unbind" || zh.SettingsKeymapBtnRemove() != "解绑" {
		t.Fatalf("SettingsKeymapBtnRemove unexpected: en=%q zh=%q", en.SettingsKeymapBtnRemove(), zh.SettingsKeymapBtnRemove())
	}
	if got := en.SettingsKeymapBtnReset(); got != "Reset" || zh.SettingsKeymapBtnReset() != "重置" {
		t.Fatalf("SettingsKeymapBtnReset unexpected: en=%q zh=%q", en.SettingsKeymapBtnReset(), zh.SettingsKeymapBtnReset())
	}
	if got := en.SettingsKeymapBtnResetAll(); got != "Reset All" || zh.SettingsKeymapBtnResetAll() != "恢复全部默认" {
		t.Fatalf("SettingsKeymapBtnResetAll unexpected: en=%q zh=%q", en.SettingsKeymapBtnResetAll(), zh.SettingsKeymapBtnResetAll())
	}
	if got := en.SettingsKeymapBtnOpenTOML(); got != "Open keymap.toml" || zh.SettingsKeymapBtnOpenTOML() != "打开 keymap.toml" {
		t.Fatalf("SettingsKeymapBtnOpenTOML unexpected: en=%q zh=%q", en.SettingsKeymapBtnOpenTOML(), zh.SettingsKeymapBtnOpenTOML())
	}
	if got := en.SettingsKeymapRecorderTitle("picker.open"); got != "Edit Shortcut · picker.open" {
		t.Fatalf("en-US SettingsKeymapRecorderTitle = %q", got)
	}
	if got := zh.SettingsKeymapRecorderTitle("picker.open"); got != "设置快捷键 · picker.open" {
		t.Fatalf("zh-CN SettingsKeymapRecorderTitle = %q", got)
	}
	if got := en.SettingsKeymapRecorderAddTitle("picker.open"); got != "Add Shortcut · picker.open" {
		t.Fatalf("en-US SettingsKeymapRecorderAddTitle = %q", got)
	}
	if got := zh.SettingsKeymapRecorderAddTitle("picker.open"); got != "新增快捷键 · picker.open" {
		t.Fatalf("zh-CN SettingsKeymapRecorderAddTitle = %q", got)
	}
	for _, pair := range [][2]string{
		{en.SettingsKeymapRecorderHint(), zh.SettingsKeymapRecorderHint()},
		{en.SettingsKeymapRecorderListening(), zh.SettingsKeymapRecorderListening()},
		{en.SettingsKeymapRecorderStartBtn(), zh.SettingsKeymapRecorderStartBtn()},
		{en.SettingsKeymapRecorderStopBtn(), zh.SettingsKeymapRecorderStopBtn()},
		{en.SettingsKeymapRecorderClearBtn(), zh.SettingsKeymapRecorderClearBtn()},
		{en.SettingsKeymapRecorderSeqLabel(), zh.SettingsKeymapRecorderSeqLabel()},
		{en.SettingsKeymapRecorderSeqPlaceholder(), zh.SettingsKeymapRecorderSeqPlaceholder()},
		{en.SettingsKeymapRecorderModeLabel(), zh.SettingsKeymapRecorderModeLabel()},
		{en.SettingsKeymapRecorderContextLabel(), zh.SettingsKeymapRecorderContextLabel()},
		{en.SettingsKeymapRecorderBothModes(), zh.SettingsKeymapRecorderBothModes()},
		{en.SettingsKeymapRecorderSaveBtn(), zh.SettingsKeymapRecorderSaveBtn()},
		{en.SettingsKeymapResetAllToast(), zh.SettingsKeymapResetAllToast()},
		{en.SettingsKeymapBrokenTOMLHint(), zh.SettingsKeymapBrokenTOMLHint()},
		{en.SettingsKeymapErrEmptySeq(), zh.SettingsKeymapErrEmptySeq()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("SettingsKeymap* unexpectedly empty: %q / %q", pair[0], pair[1])
		}
	}
	if got := en.SettingsKeymapConflictWarning(1, "picker.open"); got != "Conflicts with 1 existing binding: picker.open" {
		t.Fatalf("en-US SettingsKeymapConflictWarning(1) = %q", got)
	}
	if got := en.SettingsKeymapConflictWarning(2, "picker.open, command.open"); got != "Conflicts with 2 existing bindings: picker.open, command.open" {
		t.Fatalf("en-US SettingsKeymapConflictWarning(2) = %q", got)
	}
	if got := zh.SettingsKeymapConflictWarning(2, "picker.open, command.open"); got != "与 2 个现有键位冲突：picker.open, command.open" {
		t.Fatalf("zh-CN SettingsKeymapConflictWarning(2) = %q", got)
	}
	if got := en.SettingsKeymapSavedToast("<Leader>sm", "picker.open"); got != "Saved shortcut <Leader>sm → picker.open to keymap.toml." {
		t.Fatalf("en-US SettingsKeymapSavedToast = %q", got)
	}
	if got := zh.SettingsKeymapSavedToast("<Leader>sm", "picker.open"); got != "已保存快捷键 <Leader>sm → picker.open 至 keymap.toml。" {
		t.Fatalf("zh-CN SettingsKeymapSavedToast = %q", got)
	}
	if got := en.SettingsKeymapRemovedToast("<Leader>sm", "picker.open"); got != "Removed shortcut <Leader>sm for picker.open." {
		t.Fatalf("en-US SettingsKeymapRemovedToast = %q", got)
	}
	if got := zh.SettingsKeymapRemovedToast("<Leader>sm", "picker.open"); got != "已解绑 picker.open 的快捷键 <Leader>sm。" {
		t.Fatalf("zh-CN SettingsKeymapRemovedToast = %q", got)
	}
	if got := en.SettingsKeymapResetToast("picker.open"); got != "Reset shortcuts for picker.open to default." {
		t.Fatalf("en-US SettingsKeymapResetToast = %q", got)
	}
	if got := zh.SettingsKeymapResetToast("picker.open"); got != "已将 picker.open 的快捷键恢复默认。" {
		t.Fatalf("zh-CN SettingsKeymapResetToast = %q", got)
	}
	if got := en.SettingsKeymapAllActionsSummary(1, 1, 0); got != "1 action · 1 bound · 0 unbound" {
		t.Fatalf("en-US SettingsKeymapAllActionsSummary(1,1,0) = %q", got)
	}
	if got := en.SettingsKeymapAllActionsSummary(42, 30, 12); got != "42 actions · 30 bound · 12 unbound" {
		t.Fatalf("en-US SettingsKeymapAllActionsSummary(42,30,12) = %q", got)
	}
	if got := zh.SettingsKeymapAllActionsSummary(42, 30, 12); got != "共 42 个动作 · 30 已绑定 · 12 未绑定" {
		t.Fatalf("zh-CN SettingsKeymapAllActionsSummary(42,30,12) = %q", got)
	}
	if got := en.SessionDeleteConfirmTitle(); got != "Delete session?" {
		t.Fatalf("en-US SessionDeleteConfirmTitle = %q", got)
	}
	if got := zh.SessionDeleteConfirmTitle(); got != "确认删除会话？" {
		t.Fatalf("zh-CN SessionDeleteConfirmTitle = %q", got)
	}
	if got := en.SessionDeleteConfirmBody("Fix context menu"); !strings.Contains(got, "Fix context menu") {
		t.Fatalf("en-US SessionDeleteConfirmBody = %q", got)
	}
	if got := zh.SessionDeleteConfirmBody("修复右键菜单"); !strings.Contains(got, "修复右键菜单") {
		t.Fatalf("zh-CN SessionDeleteConfirmBody = %q", got)
	}
	if got := en.SessionDeleteConfirmCancel(); got != "Cancel" {
		t.Fatalf("en-US SessionDeleteConfirmCancel = %q", got)
	}
	if got := zh.SessionDeleteConfirmCancel(); got != "取消" {
		t.Fatalf("zh-CN SessionDeleteConfirmCancel = %q", got)
	}
	if got := en.SessionDeleteConfirmAction(); got != "Delete" {
		t.Fatalf("en-US SessionDeleteConfirmAction = %q", got)
	}
	if got := zh.SessionDeleteConfirmAction(); got != "确认删除" {
		t.Fatalf("zh-CN SessionDeleteConfirmAction = %q", got)
	}

	// Verify local Usage Statistics bilingual entries.
	if got := en.SidebarUsage(); got != "Usage" || zh.SidebarUsage() != "用量统计" {
		t.Fatalf("SidebarUsage unexpected: en=%q zh=%q", en.SidebarUsage(), zh.SidebarUsage())
	}
	if got := en.SettingsPageUsage(); got != "Usage" || zh.SettingsPageUsage() != "用量统计" {
		t.Fatalf("SettingsPageUsage unexpected: en=%q zh=%q", en.SettingsPageUsage(), zh.SettingsPageUsage())
	}
	if got := en.SettingsPageUsageDesc(); !strings.Contains(got, "Local usage recorded by Skein") {
		t.Fatalf("en-US SettingsPageUsageDesc = %q", got)
	}
	if got := zh.SettingsPageUsageDesc(); !strings.Contains(got, "仅统计本地通过 Skein 使用的记录") {
		t.Fatalf("zh-CN SettingsPageUsageDesc = %q", got)
	}
	if got := en.UsageKpiSpend(); got != "Spend" || zh.UsageKpiSpend() != "花费" {
		t.Fatalf("UsageKpiSpend unexpected: en=%q zh=%q", en.UsageKpiSpend(), zh.UsageKpiSpend())
	}
	if got := en.UsageKpiTokens(); got != "Total Tokens" || zh.UsageKpiTokens() != "Token 总量" {
		t.Fatalf("UsageKpiTokens unexpected: en=%q zh=%q", en.UsageKpiTokens(), zh.UsageKpiTokens())
	}
	if got := en.UsageKpiActivity(); got != "Activity" || zh.UsageKpiActivity() != "使用情况" {
		t.Fatalf("UsageKpiActivity unexpected: en=%q zh=%q", en.UsageKpiActivity(), zh.UsageKpiActivity())
	}
	if got := en.UsageKpiCacheRate(72); got != "Cache 72%" || zh.UsageKpiCacheRate(72) != "缓存 72%" {
		t.Fatalf("UsageKpiCacheRate unexpected: en=%q zh=%q", en.UsageKpiCacheRate(72), zh.UsageKpiCacheRate(72))
	}
	if got := en.UsageKpiTurnsCount(1); got != "1 turn" {
		t.Fatalf("en-US UsageKpiTurnsCount(1) = %q", got)
	}
	if got := en.UsageKpiTurnsCount(12); got != "12 turns" || zh.UsageKpiTurnsCount(12) != "12 轮" {
		t.Fatalf("UsageKpiTurnsCount(12) unexpected: en=%q zh=%q", en.UsageKpiTurnsCount(12), zh.UsageKpiTurnsCount(12))
	}
	if got := en.UsageKpiSessionsModels(3, 2); got != "3 sessions · 2 models" {
		t.Fatalf("en-US UsageKpiSessionsModels = %q", got)
	}
	if got := zh.UsageKpiSessionsModels(3, 2); got != "3 个会话 · 2 个模型" {
		t.Fatalf("zh-CN UsageKpiSessionsModels = %q", got)
	}
	if got := en.UsageSecDaily(); got != "Daily Activity" || zh.UsageSecDaily() != "每日趋势" {
		t.Fatalf("UsageSecDaily unexpected: en=%q zh=%q", en.UsageSecDaily(), zh.UsageSecDaily())
	}
	if got := en.UsageChartPeak("1.25M"); got != "Peak 1.25M" || zh.UsageChartPeak("1.25M") != "峰值 1.25M" {
		t.Fatalf("UsageChartPeak unexpected: en=%q zh=%q", en.UsageChartPeak("1.25M"), zh.UsageChartPeak("1.25M"))
	}
	if got := en.UsageModelTokenDetail(4, "12K", "3.4K", "8.1K"); !strings.Contains(got, "4 turns") || !strings.Contains(got, "In 12K") {
		t.Fatalf("en-US UsageModelTokenDetail = %q", got)
	}
	if got := zh.UsageModelTokenDetail(4, "12K", "3.4K", "8.1K"); !strings.Contains(got, "4 轮") || !strings.Contains(got, "输入 12K") {
		t.Fatalf("zh-CN UsageModelTokenDetail = %q", got)
	}
	if got := en.UsageCostSourceEstimated(); got != "est." || zh.UsageCostSourceEstimated() != "估算" {
		t.Fatalf("UsageCostSourceEstimated unexpected: en=%q zh=%q", en.UsageCostSourceEstimated(), zh.UsageCostSourceEstimated())
	}
	if got := en.UsageFootnote(); got == "" || zh.UsageFootnote() == "" {
		t.Fatalf("UsageFootnote unexpectedly empty")
	}

	// Verify Subscription Quotas bilingual entries.
	if got := en.UsageQuotasTitle(); got != "Subscription Quotas" || zh.UsageQuotasTitle() != "订阅剩余额度" {
		t.Fatalf("UsageQuotasTitle unexpected: en=%q zh=%q", en.UsageQuotasTitle(), zh.UsageQuotasTitle())
	}
	if got := en.UsageQuotasRefreshLabel(); got != "Refresh quotas" || zh.UsageQuotasRefreshLabel() != "刷新额度" {
		t.Fatalf("UsageQuotasRefreshLabel unexpected: en=%q zh=%q", en.UsageQuotasRefreshLabel(), zh.UsageQuotasRefreshLabel())
	}
	if got := en.UsageQuotasRemainingPercent("64"); got != "64% left" || zh.UsageQuotasRemainingPercent("64") != "64% 剩余" {
		t.Fatalf("UsageQuotasRemainingPercent unexpected: en=%q zh=%q", en.UsageQuotasRemainingPercent("64"), zh.UsageQuotasRemainingPercent("64"))
	}
	if got := en.UsageQuotasResetPending(); got != "Reset passed · refresh" || zh.UsageQuotasResetPending() != "已过重置时间 · 待刷新" {
		t.Fatalf("UsageQuotasResetPending unexpected: en=%q zh=%q", en.UsageQuotasResetPending(), zh.UsageQuotasResetPending())
	}
	if got := en.UsageQuotasResetsIn("3d 17h"); got != "Resets in 3d 17h" {
		t.Fatalf("en-US UsageQuotasResetsIn = %q", got)
	}
	if got := zh.UsageQuotasResetsIn("3天 17小时"); got != "3天 17小时后重置" {
		t.Fatalf("zh-CN UsageQuotasResetsIn = %q", got)
	}
	if got := en.UsageQuotasResetCreditsAvail(1); got != "1 reset credit" {
		t.Fatalf("en-US UsageQuotasResetCreditsAvail(1) = %q", got)
	}
	if got := en.UsageQuotasResetCreditsAvail(3); got != "3 reset credits" || zh.UsageQuotasResetCreditsAvail(3) != "3 次重置额度" {
		t.Fatalf("UsageQuotasResetCreditsAvail(3) unexpected: en=%q zh=%q", en.UsageQuotasResetCreditsAvail(3), zh.UsageQuotasResetCreditsAvail(3))
	}
	if got := en.UsageQuotasUnsupportedDroid(); !strings.Contains(got, "/limits") || !strings.Contains(zh.UsageQuotasUnsupportedDroid(), "/limits") {
		t.Fatalf("UsageQuotasUnsupportedDroid should mention /limits: en=%q zh=%q", en.UsageQuotasUnsupportedDroid(), zh.UsageQuotasUnsupportedDroid())
	}
	if got := en.UsageQuotasUnsupportedFootnote("Droid, OpenCode"); !strings.Contains(got, "Droid, OpenCode") || !strings.Contains(zh.UsageQuotasUnsupportedFootnote("Droid, OpenCode"), "Droid, OpenCode") {
		t.Fatalf("UsageQuotasUnsupportedFootnote unexpected: en=%q zh=%q", en.UsageQuotasUnsupportedFootnote("Droid, OpenCode"), zh.UsageQuotasUnsupportedFootnote("Droid, OpenCode"))
	}
	for _, pair := range [][2]string{
		{en.UsageQuotasSubtitle(), zh.UsageQuotasSubtitle()},
		{en.UsageQuotasLoading(), zh.UsageQuotasLoading()},
		{en.UsageQuotasEntryLoading(), zh.UsageQuotasEntryLoading()},
		{en.UsageQuotasErrorPrefix("timeout"), zh.UsageQuotasErrorPrefix("timeout")},
		{en.UsageQuotasEmpty(), zh.UsageQuotasEmpty()},
		{en.UsageQuotasStatusCached(), zh.UsageQuotasStatusCached()},
		{en.UsageQuotasStaleWarning("offline"), zh.UsageQuotasStaleWarning("offline")},
		{en.UsageQuotasUnlimited(), zh.UsageQuotasUnlimited()},
		{en.UsageQuotasWindow5h(), zh.UsageQuotasWindow5h()},
		{en.UsageQuotasWindow7d(), zh.UsageQuotasWindow7d()},
		{en.UsageQuotasWindowWeekly(), zh.UsageQuotasWindowWeekly()},
		{en.UsageQuotasWindowMonthly(), zh.UsageQuotasWindowMonthly()},
		{en.UsageQuotasWindowSpend(), zh.UsageQuotasWindowSpend()},
		{en.UsageQuotasWindowGeneric(), zh.UsageQuotasWindowGeneric()},
		{en.UsageQuotasNoWindows(), zh.UsageQuotasNoWindows()},
		{en.UsageQuotasCreditsUnlimited(), zh.UsageQuotasCreditsUnlimited()},
		{en.UsageQuotasCreditsBalance("120"), zh.UsageQuotasCreditsBalance("120")},
		{en.UsageQuotasAuthRequiredDesc("Codex"), zh.UsageQuotasAuthRequiredDesc("Codex")},
		{en.UsageQuotasAuthLoginHint("codex login"), zh.UsageQuotasAuthLoginHint("codex login")},
		{en.UsageQuotasUnsupportedOpenCode(), zh.UsageQuotasUnsupportedOpenCode()},
		{en.UsageQuotasUnsupportedGeneric(), zh.UsageQuotasUnsupportedGeneric()},
		{en.UsageQuotasUnavailableDesc("Codex"), zh.UsageQuotasUnavailableDesc("Codex")},
		{en.UsageQuotasEntryErrorFallback(), zh.UsageQuotasEntryErrorFallback()},
		{en.UsageQuotasAgeJustNow(), zh.UsageQuotasAgeJustNow()},
		{en.UsageQuotasAgeMinutes(3), zh.UsageQuotasAgeMinutes(3)},
		{en.UsageQuotasAgeHours(2), zh.UsageQuotasAgeHours(2)},
		{en.UsageQuotasAgeDays(1), zh.UsageQuotasAgeDays(1)},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("usage quotas locale entry unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
	}

	// Verify @session mention autocomplete bilingual entries.
	if got := en.AutocompleteMentionsTitle(); got != "Mentions" || zh.AutocompleteMentionsTitle() != "引用" {
		t.Fatalf("AutocompleteMentionsTitle unexpected: en=%q zh=%q", en.AutocompleteMentionsTitle(), zh.AutocompleteMentionsTitle())
	}
	if got := en.AutocompleteHintKeys(); got != "Tab/⇧Tab · ↵ · Esc" || zh.AutocompleteHintKeys() != "Tab/⇧Tab · ↵ · Esc" {
		t.Fatalf("AutocompleteHintKeys unexpected: en=%q zh=%q", en.AutocompleteHintKeys(), zh.AutocompleteHintKeys())
	}
	if got := en.CtxNameCompletion(); got != "Completion" || zh.CtxNameCompletion() != "补全" {
		t.Fatalf("CtxNameCompletion unexpected: en=%q zh=%q", en.CtxNameCompletion(), zh.CtxNameCompletion())
	}
	for _, pair := range [][2]string{
		{en.ActionDescCompletionNext(), zh.ActionDescCompletionNext()},
		{en.ActionDescCompletionPrev(), zh.ActionDescCompletionPrev()},
		{en.ActionDescCompletionAccept(), zh.ActionDescCompletionAccept()},
		{en.ActionDescCompletionDismiss(), zh.ActionDescCompletionDismiss()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("completion action description unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
	}
	if got := en.AutocompleteSessionsSection(); got != "Sessions" || zh.AutocompleteSessionsSection() != "同项目会话" {
		t.Fatalf("AutocompleteSessionsSection unexpected: en=%q zh=%q", en.AutocompleteSessionsSection(), zh.AutocompleteSessionsSection())
	}
	if got := en.AutocompleteFilesSection(); got != "Files" || zh.AutocompleteFilesSection() != "文件引用" {
		t.Fatalf("AutocompleteFilesSection unexpected: en=%q zh=%q", en.AutocompleteFilesSection(), zh.AutocompleteFilesSection())
	}
	if got := en.AutocompleteNoMentions(); got != "No matching sessions or files" || zh.AutocompleteNoMentions() != "未找到匹配的会话或文件" {
		t.Fatalf("AutocompleteNoMentions unexpected: en=%q zh=%q", en.AutocompleteNoMentions(), zh.AutocompleteNoMentions())
	}
	if got := en.AutocompleteSessionFilesCount(1); got != "1 file" {
		t.Fatalf("en-US AutocompleteSessionFilesCount(1) = %q", got)
	}
	if got := en.AutocompleteSessionFilesCount(3); got != "3 files" {
		t.Fatalf("en-US AutocompleteSessionFilesCount(3) = %q", got)
	}
	if got := zh.AutocompleteSessionFilesCount(1); got != "1 个文件" {
		t.Fatalf("zh-CN AutocompleteSessionFilesCount(1) = %q", got)
	}
	if got := zh.AutocompleteSessionFilesCount(3); got != "3 个文件" {
		t.Fatalf("zh-CN AutocompleteSessionFilesCount(3) = %q", got)
	}

	// Verify peer wake/spawn approval boundaries, spawn card kind, and parent lineage strings.
	if got := en.ApprovalBoundaryPeerWake(); got != "Peer Wake" || zh.ApprovalBoundaryPeerWake() != "同伴唤醒" {
		t.Fatalf("ApprovalBoundaryPeerWake unexpected: en=%q zh=%q", en.ApprovalBoundaryPeerWake(), zh.ApprovalBoundaryPeerWake())
	}
	if got := en.ApprovalBoundaryPeerSpawn(); got != "Peer Spawn" || zh.ApprovalBoundaryPeerSpawn() != "拉起子会话" {
		t.Fatalf("ApprovalBoundaryPeerSpawn unexpected: en=%q zh=%q", en.ApprovalBoundaryPeerSpawn(), zh.ApprovalBoundaryPeerSpawn())
	}
	if got := en.PeerCardKindSpawn(); got != "Spawned" || zh.PeerCardKindSpawn() != "已拉起" {
		t.Fatalf("PeerCardKindSpawn unexpected: en=%q zh=%q", en.PeerCardKindSpawn(), zh.PeerCardKindSpawn())
	}
	if got := en.ThreadParentBadge("Alpha"); got != "From Alpha" || zh.ThreadParentBadge("Alpha") != "派生自 Alpha" {
		t.Fatalf("ThreadParentBadge unexpected: en=%q zh=%q", en.ThreadParentBadge("Alpha"), zh.ThreadParentBadge("Alpha"))
	}
	if got := en.ThreadParentTooltip("Alpha"); got != "Jump to parent thread: Alpha" || zh.ThreadParentTooltip("Alpha") != "跳转到父会话：Alpha" {
		t.Fatalf("ThreadParentTooltip unexpected: en=%q zh=%q", en.ThreadParentTooltip("Alpha"), zh.ThreadParentTooltip("Alpha"))
	}
	if got := en.SidebarChildBadge(); got != "Child" || zh.SidebarChildBadge() != "子会话" {
		t.Fatalf("SidebarChildBadge unexpected: en=%q zh=%q", en.SidebarChildBadge(), zh.SidebarChildBadge())
	}

	// Verify OMP-style assistant reply turn metrics bilingual entries.
	if got := en.TimelineTurnMetricsLive(); got != "Generating" || zh.TimelineTurnMetricsLive() != "生成中" {
		t.Fatalf("TimelineTurnMetricsLive unexpected: en=%q zh=%q", en.TimelineTurnMetricsLive(), zh.TimelineTurnMetricsLive())
	}
	if got := en.TimelineTurnMetricsEstimated(); got != "Est." || zh.TimelineTurnMetricsEstimated() != "估算" {
		t.Fatalf("TimelineTurnMetricsEstimated unexpected: en=%q zh=%q", en.TimelineTurnMetricsEstimated(), zh.TimelineTurnMetricsEstimated())
	}
	if got := en.TimelineTurnMetricsDetailSpeed("78.4 tok/s"); got != "Speed 78.4 tok/s" || zh.TimelineTurnMetricsDetailSpeed("78.4 tok/s") != "吞吐 78.4 tok/s" {
		t.Fatalf("TimelineTurnMetricsDetailSpeed unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailSpeed("78.4 tok/s"), zh.TimelineTurnMetricsDetailSpeed("78.4 tok/s"))
	}
	if got := en.TimelineTurnMetricsDetailTotal("12.8K tok"); got != "Total 12.8K tok" || zh.TimelineTurnMetricsDetailTotal("1.28万 tok") != "总计 1.28万 tok" {
		t.Fatalf("TimelineTurnMetricsDetailTotal unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailTotal("12.8K tok"), zh.TimelineTurnMetricsDetailTotal("1.28万 tok"))
	}
	if got := en.TimelineTurnMetricsDetailInput("9.6K"); got != "In 9.6K" || zh.TimelineTurnMetricsDetailInput("9620") != "输入 9620" {
		t.Fatalf("TimelineTurnMetricsDetailInput unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailInput("9.6K"), zh.TimelineTurnMetricsDetailInput("9620"))
	}
	if got := en.TimelineTurnMetricsDetailOutput("2.2K"); got != "Out 2.2K" || zh.TimelineTurnMetricsDetailOutput("2180") != "输出 2180" {
		t.Fatalf("TimelineTurnMetricsDetailOutput unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailOutput("2.2K"), zh.TimelineTurnMetricsDetailOutput("2180"))
	}
	if got := en.TimelineTurnMetricsDetailReasoning("440"); got != "Reason 440" || zh.TimelineTurnMetricsDetailReasoning("440") != "推理 440" {
		t.Fatalf("TimelineTurnMetricsDetailReasoning unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailReasoning("440"), zh.TimelineTurnMetricsDetailReasoning("440"))
	}
	if got := en.TimelineTurnMetricsDetailCached("600"); got != "Cache 600" || zh.TimelineTurnMetricsDetailCached("600") != "缓存 600" {
		t.Fatalf("TimelineTurnMetricsDetailCached unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailCached("600"), zh.TimelineTurnMetricsDetailCached("600"))
	}
	if got := en.TimelineTurnMetricsDetailDuration("4.8s"); got != "Time 4.8s" || zh.TimelineTurnMetricsDetailDuration("4.8s") != "耗时 4.8s" {
		t.Fatalf("TimelineTurnMetricsDetailDuration unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailDuration("4.8s"), zh.TimelineTurnMetricsDetailDuration("4.8s"))
	}
	if got := en.TimelineTurnMetricsDetailTtft("410ms"); got != "TTFT 410ms" || zh.TimelineTurnMetricsDetailTtft("410ms") != "首字 410ms" {
		t.Fatalf("TimelineTurnMetricsDetailTtft unexpected: en=%q zh=%q", en.TimelineTurnMetricsDetailTtft("410ms"), zh.TimelineTurnMetricsDetailTtft("410ms"))
	}

	// Verify OMP-style composer context window top-edge bar bilingual entries.
	if got := en.ComposerContextWindowTitle(); got != "Context window" || zh.ComposerContextWindowTitle() != "上下文窗口" {
		t.Fatalf("ComposerContextWindowTitle unexpected: en=%q zh=%q", en.ComposerContextWindowTitle(), zh.ComposerContextWindowTitle())
	}
	if got := en.ComposerContextWindowTooltip("24%", "48.2K", "200K", "152K"); got != "Context window 24% · Used 48.2K / 200K · Free 152K" {
		t.Fatalf("en-US ComposerContextWindowTooltip = %q", got)
	}
	if got := zh.ComposerContextWindowTooltip("24%", "4.82万", "20万", "15.2万"); got != "上下文窗口 24% · 已用 4.82万 / 20万 · 剩余 15.2万" {
		t.Fatalf("zh-CN ComposerContextWindowTooltip = %q", got)
	}
	if got := en.ComposerContextWindowTooltipWithModel("24%", "48.2K", "200K", "152K", "claude-opus-4-6"); got != "Context window 24% · Used 48.2K / 200K · Free 152K · claude-opus-4-6" {
		t.Fatalf("en-US ComposerContextWindowTooltipWithModel = %q", got)
	}
	if got := zh.ComposerContextWindowTooltipWithModel("24%", "4.82万", "20万", "15.2万", "claude-opus-4-6"); got != "上下文窗口 24% · 已用 4.82万 / 20万 · 剩余 15.2万 · claude-opus-4-6" {
		t.Fatalf("zh-CN ComposerContextWindowTooltipWithModel = %q", got)
	}
	if got := en.ComposerContextWindowUsed("48.2K"); got != "Used 48.2K" || zh.ComposerContextWindowUsed("4.82万") != "已用 4.82万" {
		t.Fatalf("ComposerContextWindowUsed unexpected: en=%q zh=%q", en.ComposerContextWindowUsed("48.2K"), zh.ComposerContextWindowUsed("4.82万"))
	}
	if got := en.ComposerContextWindowLimit("200K"); got != "Limit 200K" || zh.ComposerContextWindowLimit("20万") != "上限 20万" {
		t.Fatalf("ComposerContextWindowLimit unexpected: en=%q zh=%q", en.ComposerContextWindowLimit("200K"), zh.ComposerContextWindowLimit("20万"))
	}
	if got := en.ComposerContextWindowRemaining("152K"); got != "Free 152K" || zh.ComposerContextWindowRemaining("15.2万") != "剩余 15.2万" {
		t.Fatalf("ComposerContextWindowRemaining unexpected: en=%q zh=%q", en.ComposerContextWindowRemaining("152K"), zh.ComposerContextWindowRemaining("15.2万"))
	}

	// Verify archived sessions viewer & expanded turn metrics explanations.
	if got := en.SessionActionArchive(); got != "Archive" || zh.SessionActionArchive() != "归档" {
		t.Fatalf("SessionActionArchive unexpected: en=%q zh=%q", en.SessionActionArchive(), zh.SessionActionArchive())
	}
	// Verify Session Pinning bilingual entries.
	if got := en.SessionActionPin(); got != "Pin" || zh.SessionActionPin() != "置顶" {
		t.Fatalf("SessionActionPin unexpected: en=%q zh=%q", en.SessionActionPin(), zh.SessionActionPin())
	}
	if got := en.SessionActionUnpin(); got != "Unpin" || zh.SessionActionUnpin() != "取消置顶" {
		t.Fatalf("SessionActionUnpin unexpected: en=%q zh=%q", en.SessionActionUnpin(), zh.SessionActionUnpin())
	}
	if got := en.SidebarBadgePinned(); got != "Pinned" || zh.SidebarBadgePinned() != "已置顶" {
		t.Fatalf("SidebarBadgePinned unexpected: en=%q zh=%q", en.SidebarBadgePinned(), zh.SidebarBadgePinned())
	}
	if got := en.SidebarSectionPinned(); got != "Pinned" || zh.SidebarSectionPinned() != "置顶" {
		t.Fatalf("SidebarSectionPinned unexpected: en=%q zh=%q", en.SidebarSectionPinned(), zh.SidebarSectionPinned())
	}
	if got := en.ActionDescSessionTogglePin(); got != "Pin or unpin active thread" || zh.ActionDescSessionTogglePin() != "置顶或取消置顶当前会话" {
		t.Fatalf("ActionDescSessionTogglePin unexpected: en=%q zh=%q", en.ActionDescSessionTogglePin(), zh.ActionDescSessionTogglePin())
	}
	if got := en.SessionActionReactivate(); got != "Reactivate" || zh.SessionActionReactivate() != "重新激活" {
		t.Fatalf("SessionActionReactivate unexpected: en=%q zh=%q", en.SessionActionReactivate(), zh.SessionActionReactivate())
	}
	if got := en.ArchivedSessionsTitle(); got != "Archived Sessions" || zh.ArchivedSessionsTitle() != "已归档会话" {
		t.Fatalf("ArchivedSessionsTitle unexpected: en=%q zh=%q", en.ArchivedSessionsTitle(), zh.ArchivedSessionsTitle())
	}
	if got := en.TimelineTurnMetricsLabelInput(); got != "Input" || zh.TimelineTurnMetricsLabelInput() != "新增输入" {
		t.Fatalf("TimelineTurnMetricsLabelInput unexpected: en=%q zh=%q", en.TimelineTurnMetricsLabelInput(), zh.TimelineTurnMetricsLabelInput())
	}
	if got := en.TimelineTurnMetricsHintInput(); got == "" || zh.TimelineTurnMetricsHintInput() == "" {
		t.Fatalf("TimelineTurnMetricsHintInput must not be empty")
	}
	if got := en.TimelineTurnMetricsHintCached(); got == "" || zh.TimelineTurnMetricsHintCached() == "" {
		t.Fatalf("TimelineTurnMetricsHintCached must not be empty")
	}
	if got := en.TimelineTurnMetricsHintEstimated(); got == "" || zh.TimelineTurnMetricsHintEstimated() == "" {
		t.Fatalf("TimelineTurnMetricsHintEstimated must not be empty")
	}

	// Verify Office / Document / Spreadsheet workspace bilingual strings.
	if got := en.WorkspaceKindGit(); got != "Git" || zh.WorkspaceKindGit() != "Git" {
		t.Fatalf("WorkspaceKindGit unexpected: en=%q zh=%q", en.WorkspaceKindGit(), zh.WorkspaceKindGit())
	}
	if got := en.WorkspaceKindFolder(); got != "Folder" || zh.WorkspaceKindFolder() != "文件夹" {
		t.Fatalf("WorkspaceKindFolder unexpected: en=%q zh=%q", en.WorkspaceKindFolder(), zh.WorkspaceKindFolder())
	}
	if got := en.ProjectModalTitle(); got != "Open Project or Folder" || zh.ProjectModalTitle() != "打开项目或文件夹" {
		t.Fatalf("ProjectModalTitle unexpected: en=%q zh=%q", en.ProjectModalTitle(), zh.ProjectModalTitle())
	}
	if got := en.ProjectCloningBtn(); got != "Cloning…" || zh.ProjectCloningBtn() != "正在克隆…" {
		t.Fatalf("ProjectCloningBtn unexpected: en=%q zh=%q", en.ProjectCloningBtn(), zh.ProjectCloningBtn())
	}
	if got := en.ErrGitCloneFailed("https://github.com/org/repo.git", "auth failed"); !strings.Contains(got, "https://github.com/org/repo.git") || !strings.Contains(got, "auth failed") {
		t.Fatalf("en ErrGitCloneFailed unexpected: %q", got)
	}
	if got := zh.ErrGitCloneFailed("https://github.com/org/repo.git", "auth failed"); !strings.Contains(got, "克隆 Git 仓库失败") || !strings.Contains(got, "auth failed") {
		t.Fatalf("zh ErrGitCloneFailed unexpected: %q", got)
	}
	if got := en.RightTabArtifacts(); got != "Artifacts" || zh.RightTabArtifacts() != "产物" {
		t.Fatalf("RightTabArtifacts unexpected: en=%q zh=%q", en.RightTabArtifacts(), zh.RightTabArtifacts())
	}
	if got := en.RightTabOutline(); got != "Outline" || zh.RightTabOutline() != "大纲" {
		t.Fatalf("RightTabOutline unexpected: en=%q zh=%q", en.RightTabOutline(), zh.RightTabOutline())
	}
	if got := en.PreviewCopyExcel(); got != "Copy Excel" || zh.PreviewCopyExcel() != "复制 Excel" {
		t.Fatalf("PreviewCopyExcel unexpected: en=%q zh=%q", en.PreviewCopyExcel(), zh.PreviewCopyExcel())
	}
	if got := en.SettingsSecOfficeToolchain(); got != "Office Toolchain Diagnostics" || zh.SettingsSecOfficeToolchain() != "办公工具链诊断" {
		t.Fatalf("SettingsSecOfficeToolchain unexpected: en=%q zh=%q", en.SettingsSecOfficeToolchain(), zh.SettingsSecOfficeToolchain())
	}

	// Verify App Updates & Mobile Distribution bilingual strings and error codes.
	for _, pair := range [][2]string{
		{en.ErrUpdateNotAvailable(), zh.ErrUpdateNotAvailable()},
		{en.ErrUpdateChecksumMismatch(), zh.ErrUpdateChecksumMismatch()},
		{en.ErrUpdateInvalidManifest(), zh.ErrUpdateInvalidManifest()},
		{en.SettingsSecUpdates(), zh.SettingsSecUpdates()},
		{en.SettingsSecUpdatesHint(), zh.SettingsSecUpdatesHint()},
		{en.SettingsUpdatesStatusLabel(), zh.SettingsUpdatesStatusLabel()},
		{en.SettingsUpdatesStatusNone(), zh.SettingsUpdatesStatusNone()},
		{en.SettingsUpdatesStatusOffline(), zh.SettingsUpdatesStatusOffline()},
		{en.SettingsUpdatesDirLabel(), zh.SettingsUpdatesDirLabel()},
		{en.SettingsUpdatesCheck(), zh.SettingsUpdatesCheck()},
		{en.SettingsUpdatesChecking(), zh.SettingsUpdatesChecking()},
		{en.SettingsUpdatesRescan(), zh.SettingsUpdatesRescan()},
		{en.SettingsUpdatesRescanning(), zh.SettingsUpdatesRescanning()},
		{en.SettingsUpdatesTargetAndroid(), zh.SettingsUpdatesTargetAndroid()},
		{en.SettingsUpdatesTargetIos(), zh.SettingsUpdatesTargetIos()},
		{en.SettingsUpdatesEmptyHint(), zh.SettingsUpdatesEmptyHint()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("update locale entry unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
	}
	if got := en.SettingsUpdatesStatusHosted(1); got != "1 package ready" {
		t.Fatalf("en-US SettingsUpdatesStatusHosted(1) = %q", got)
	}
	if got := en.SettingsUpdatesStatusHosted(2); got != "2 packages ready" {
		t.Fatalf("en-US SettingsUpdatesStatusHosted(2) = %q", got)
	}
	if got := zh.SettingsUpdatesStatusHosted(2); got != "已就绪 2 个更新包" {
		t.Fatalf("zh-CN SettingsUpdatesStatusHosted(2) = %q", got)
	}
	if got := en.SettingsUpdatesCheckedOk(1); !strings.Contains(got, "1 hosted package ready") {
		t.Fatalf("en-US SettingsUpdatesCheckedOk(1) = %q", got)
	}
	if got := zh.SettingsUpdatesCheckedOk(1); !strings.Contains(got, "1 个托管更新包") {
		t.Fatalf("zh-CN SettingsUpdatesCheckedOk(1) = %q", got)
	}
	if got := en.SettingsUpdatesPushedOk(1); !strings.Contains(got, "pushed 1 package") {
		t.Fatalf("en-US SettingsUpdatesPushedOk(1) = %q", got)
	}
	if got := zh.SettingsUpdatesPushedOk(1); !strings.Contains(got, "推送 1 个更新包") {
		t.Fatalf("zh-CN SettingsUpdatesPushedOk(1) = %q", got)
	}
	if got := en.SettingsUpdatesMetaSummary("24.6 MB", "a1b2c3d4", "deadbeef1234…"); !strings.Contains(got, "24.6 MB") || !strings.Contains(got, "a1b2c3d4") {
		t.Fatalf("en-US SettingsUpdatesMetaSummary = %q", got)
	}
	if got := zh.SettingsUpdatesMetaSummary("24.6 MB", "a1b2c3d4", "deadbeef1234…"); !strings.Contains(got, "24.6 MB") || !strings.Contains(got, "a1b2c3d4") {
		t.Fatalf("zh-CN SettingsUpdatesMetaSummary = %q", got)
	}
	if got := en.SettingsUpdatesEmptyHint(); !strings.Contains(got, "scripts/publish-mobile-update.ps1") {
		t.Fatalf("en-US SettingsUpdatesEmptyHint missing script hint: %q", got)
	}
	if got := zh.SettingsUpdatesEmptyHint(); !strings.Contains(got, "scripts/publish-mobile-update.ps1") {
		t.Fatalf("zh-CN SettingsUpdatesEmptyHint missing script hint: %q", got)
	}
	for _, pair := range [][2]string{
		{en.ActionAppCheckUpdates(), zh.ActionAppCheckUpdates()},
		{en.SettingsUpdatesTargetWindowsAmd64(), zh.SettingsUpdatesTargetWindowsAmd64()},
		{en.SettingsUpdatesTargetDarwinArm64(), zh.SettingsUpdatesTargetDarwinArm64()},
		{en.SettingsUpdatesTargetDarwinAmd64(), zh.SettingsUpdatesTargetDarwinAmd64()},
		{en.SettingsUpdatesTargetLinuxAmd64(), zh.SettingsUpdatesTargetLinuxAmd64()},
		{en.DesktopUpdateCardTitle(), zh.DesktopUpdateCardTitle()},
		{en.DesktopUpdateCurrentBuild(), zh.DesktopUpdateCurrentBuild()},
		{en.DesktopUpdateLatestBuild(), zh.DesktopUpdateLatestBuild()},
		{en.DesktopUpdateSourceHost(), zh.DesktopUpdateSourceHost()},
		{en.DesktopUpdateUpToDate(), zh.DesktopUpdateUpToDate()},
		{en.DesktopUpdateAvailablePill(), zh.DesktopUpdateAvailablePill()},
		{en.DesktopUpdateActionDownload(), zh.DesktopUpdateActionDownload()},
		{en.DesktopUpdateActionCancel(), zh.DesktopUpdateActionCancel()},
		{en.DesktopUpdateActionInstallRestart(), zh.DesktopUpdateActionInstallRestart()},
		{en.DesktopUpdateActionRetry(), zh.DesktopUpdateActionRetry()},
		{en.DesktopUpdateActionDismiss(), zh.DesktopUpdateActionDismiss()},
		{en.DesktopUpdateActionCheckAll(), zh.DesktopUpdateActionCheckAll()},
		{en.DesktopUpdatePhaseVerifying(), zh.DesktopUpdatePhaseVerifying()},
		{en.DesktopUpdatePhaseInstalling(), zh.DesktopUpdatePhaseInstalling()},
		{en.DesktopUpdateDevBuildHint(), zh.DesktopUpdateDevBuildHint()},
		{en.DesktopUpdateNotWritableHint(), zh.DesktopUpdateNotWritableHint()},
		{en.DesktopUpdateAllHostsUpToDate(), zh.DesktopUpdateAllHostsUpToDate()},
		{en.DesktopUpdateNoHostsConnected(), zh.DesktopUpdateNoHostsConnected()},
		{en.DesktopUpdateRestartNote(), zh.DesktopUpdateRestartNote()},
		{en.DesktopUpdateCardHeadingAvailable(), zh.DesktopUpdateCardHeadingAvailable()},
		{en.DesktopUpdateCardHeadingDownloading(), zh.DesktopUpdateCardHeadingDownloading()},
		{en.DesktopUpdateCardHeadingReady(), zh.DesktopUpdateCardHeadingReady()},
		{en.DesktopUpdateActionDetails(), zh.DesktopUpdateActionDetails()},
		{en.DesktopUpdateActionLater(), zh.DesktopUpdateActionLater()},
		{en.DesktopUpdateCardVerifiedSubtitle(), zh.DesktopUpdateCardVerifiedSubtitle()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("desktop self-update locale entry unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
	}
	if got := en.DesktopUpdateBannerTitle("0.2.0", "home-server"); !strings.Contains(got, "0.2.0") || !strings.Contains(got, "home-server") {
		t.Fatalf("en-US DesktopUpdateBannerTitle = %q", got)
	}
	if got := zh.DesktopUpdateBannerTitle("0.2.0", "home-server"); !strings.Contains(got, "0.2.0") || !strings.Contains(got, "home-server") {
		t.Fatalf("zh-CN DesktopUpdateBannerTitle = %q", got)
	}
	if got := en.DesktopUpdatePhaseDownloading(42, "10.0 MB", "24.0 MB"); !strings.Contains(got, "42%") || !strings.Contains(got, "10.0 MB") {
		t.Fatalf("en-US DesktopUpdatePhaseDownloading = %q", got)
	}
	if got := zh.DesktopUpdatePhaseDownloading(42, "10.0 MB", "24.0 MB"); !strings.Contains(got, "42%") || !strings.Contains(got, "10.0 MB") {
		t.Fatalf("zh-CN DesktopUpdatePhaseDownloading = %q", got)
	}

	// Verify Colleague Collaboration bilingual strings, plurals, and placeholders.
	if got := en.CollabSectionCount(1); got != "1 colleague" {
		t.Fatalf("en-US CollabSectionCount(1) = %q", got)
	}
	if got := en.CollabSectionCount(3); got != "3 colleagues" {
		t.Fatalf("en-US CollabSectionCount(3) = %q", got)
	}
	if got := zh.CollabSectionCount(3); got != "3 位协作者" {
		t.Fatalf("zh-CN CollabSectionCount(3) = %q", got)
	}
	if got := en.CollabLeadName(); got != "Lead" || zh.CollabLeadName() != "主控" {
		t.Fatalf("CollabLeadName unexpected: en=%q zh=%q", en.CollabLeadName(), zh.CollabLeadName())
	}
	if got := en.CollabLeadMonogram(); got != "L" || zh.CollabLeadMonogram() != "主" {
		t.Fatalf("CollabLeadMonogram unexpected: en=%q zh=%q", en.CollabLeadMonogram(), zh.CollabLeadMonogram())
	}
	if got := en.CollabUnnamed(2); got != "Colleague 2" || zh.CollabUnnamed(2) != "协作者 2" {
		t.Fatalf("CollabUnnamed unexpected: en=%q zh=%q", en.CollabUnnamed(2), zh.CollabUnnamed(2))
	}
	if got := en.CollabVerbAssigned("Reviewer"); got != "assigned to Reviewer" || zh.CollabVerbAssigned("Reviewer") != "交办给 Reviewer" {
		t.Fatalf("CollabVerbAssigned unexpected: en=%q zh=%q", en.CollabVerbAssigned("Reviewer"), zh.CollabVerbAssigned("Reviewer"))
	}
	if got := en.CollabPhaseFailed(); got != "Didn't finish" || zh.CollabPhaseFailed() != "未完成" {
		t.Fatalf("CollabPhaseFailed unexpected: en=%q zh=%q", en.CollabPhaseFailed(), zh.CollabPhaseFailed())
	}
	if got := en.CollabRulesFold(4); got != "Ground rules (4)" || zh.CollabRulesFold(4) != "工作约定（4 条）" {
		t.Fatalf("CollabRulesFold unexpected: en=%q zh=%q", en.CollabRulesFold(4), zh.CollabRulesFold(4))
	}
	if got := en.CollabBriefTruncated("12 KB"); got != "This brief was truncated when recorded (original 12 KB)" || zh.CollabBriefTruncated("12 KB") != "分工说明在记录时被截断（原文 12 KB）" {
		t.Fatalf("CollabBriefTruncated unexpected: en=%q zh=%q", en.CollabBriefTruncated("12 KB"), zh.CollabBriefTruncated("12 KB"))
	}
	if got := en.CollabMore(1); got != "1 more colleague" {
		t.Fatalf("en-US CollabMore(1) = %q", got)
	}
	if got := en.CollabMore(4); got != "4 more colleagues" || zh.CollabMore(4) != "另有 4 位协作者" {
		t.Fatalf("CollabMore(4) unexpected: en=%q zh=%q", en.CollabMore(4), zh.CollabMore(4))
	}
	if got := en.CollabSubtasksHeader(3); got != "Parallel tasks (3)" || zh.CollabSubtasksHeader(3) != "并行分工（3 项）" {
		t.Fatalf("CollabSubtasksHeader unexpected: en=%q zh=%q", en.CollabSubtasksHeader(3), zh.CollabSubtasksHeader(3))
	}
	for _, pair := range [][2]string{
		{en.CollabVerbFollowup(), zh.CollabVerbFollowup()},
		{en.CollabVerbWorking(), zh.CollabVerbWorking()},
		{en.CollabVerbDispatched(), zh.CollabVerbDispatched()},
		{en.CollabVerbHandoff(), zh.CollabVerbHandoff()},
		{en.CollabVerbBlocked(), zh.CollabVerbBlocked()},
		{en.CollabPhasePending(), zh.CollabPhasePending()},
		{en.CollabPhaseDispatched(), zh.CollabPhaseDispatched()},
		{en.CollabPhaseWorking(), zh.CollabPhaseWorking()},
		{en.CollabPhaseReported(), zh.CollabPhaseReported()},
		{en.CollabWorkingPresence(), zh.CollabWorkingPresence()},
		{en.CollabDispatchedPresence(), zh.CollabDispatchedPresence()},
		{en.CollabRawToggle(), zh.CollabRawToggle()},
		{en.CollabRawHide(), zh.CollabRawHide()},
		{en.CollabLess(), zh.CollabLess()},
		{en.CollabTypeGeneralist(), zh.CollabTypeGeneralist()},
		{en.CollabTypeResearch(), zh.CollabTypeResearch()},
		{en.CollabTypeImage(), zh.CollabTypeImage()},
		{en.CollabTypeReviewer(), zh.CollabTypeReviewer()},
		{en.CollabModelSame(), zh.CollabModelSame()},
		{en.CollabWsShared(), zh.CollabWsShared()},
		{en.CollabWsBranch(), zh.CollabWsBranch()},
		{en.CollabWsCopy(), zh.CollabWsCopy()},
		{en.CollabSectionContext(), zh.CollabSectionContext()},
		{en.CollabSectionDeliverable(), zh.CollabSectionDeliverable()},
		{en.CollabCopyTranscript(), zh.CollabCopyTranscript()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("collab locale entry unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
		if strings.Contains(pair[0], "—") || strings.Contains(pair[1], "—") {
			t.Fatalf("collab locale entry contains forbidden em-dash: en=%q zh=%q", pair[0], pair[1])
		}
	}

	// Verify collapsible connected-hosts status panel bilingual entries.
	if got := en.SidebarHostConnecting(); got != "Connecting…" || zh.SidebarHostConnecting() != "正在连接…" {
		t.Fatalf("SidebarHostConnecting unexpected: en=%q zh=%q", en.SidebarHostConnecting(), zh.SidebarHostConnecting())
	}
	if got := en.SidebarHostConnectingNamed("devbox"); got != "Connecting · devbox" || zh.SidebarHostConnectingNamed("devbox") != "正在连接 · devbox" {
		t.Fatalf("SidebarHostConnectingNamed unexpected: en=%q zh=%q", en.SidebarHostConnectingNamed("devbox"), zh.SidebarHostConnectingNamed("devbox"))
	}
	if got := en.SidebarHostOnlineNamed("Local"); got != "Connected · Local" || zh.SidebarHostOnlineNamed("本机") != "已连接 · 本机" {
		t.Fatalf("SidebarHostOnlineNamed unexpected: en=%q zh=%q", en.SidebarHostOnlineNamed("Local"), zh.SidebarHostOnlineNamed("本机"))
	}
	if got := en.SidebarHostOnlineCount(2, 3); got != "2/3 hosts connected" || zh.SidebarHostOnlineCount(2, 3) != "2/3 台主机已连接" {
		t.Fatalf("SidebarHostOnlineCount unexpected: en=%q zh=%q", en.SidebarHostOnlineCount(2, 3), zh.SidebarHostOnlineCount(2, 3))
	}
	if got := en.SidebarHostOfflineNamed("lab"); got != "Disconnected · lab" || zh.SidebarHostOfflineNamed("lab") != "未连接 · lab" {
		t.Fatalf("SidebarHostOfflineNamed unexpected: en=%q zh=%q", en.SidebarHostOfflineNamed("lab"), zh.SidebarHostOfflineNamed("lab"))
	}
	if got := en.SidebarHostDetailsManage(); got != "Manage hosts & pairing" || zh.SidebarHostDetailsManage() != "管理主机与配对" {
		t.Fatalf("SidebarHostDetailsManage unexpected: en=%q zh=%q", en.SidebarHostDetailsManage(), zh.SidebarHostDetailsManage())
	}
	if got := en.SidebarHostToggleDetails(); got != "Connected hosts details and filter" || zh.SidebarHostToggleDetails() != "已连接主机详情与筛选" {
		t.Fatalf("SidebarHostToggleDetails unexpected: en=%q zh=%q", en.SidebarHostToggleDetails(), zh.SidebarHostToggleDetails())
	}
	if got := en.SidebarHostCountsSummary(1, 1); got != "1 project · 1 thread" {
		t.Fatalf("en-US SidebarHostCountsSummary(1, 1) = %q", got)
	}
	if got := en.SidebarHostCountsSummary(3, 5); got != "3 projects · 5 threads" {
		t.Fatalf("en-US SidebarHostCountsSummary(3, 5) = %q", got)
	}
	if got := zh.SidebarHostCountsSummary(3, 5); got != "3 个项目 · 5 个会话" {
		t.Fatalf("zh-CN SidebarHostCountsSummary(3, 5) = %q", got)
	}

	// Verify Peek / Stacked Approval Overlay, Active Elapsed Duration, Tool Activity Access,
	// Resolved Approval Chips, Escalation & Chatty Mute, Jump to Latest, and new Settings toggles.
	if got := en.ApprovalPeekTitle(); got != "Peek approvals" || zh.ApprovalPeekTitle() != "原地查看审批" {
		t.Fatalf("ApprovalPeekTitle unexpected: en=%q zh=%q", en.ApprovalPeekTitle(), zh.ApprovalPeekTitle())
	}
	if got := en.ApprovalPeekCounter(2, 5); got != "2 / 5" || zh.ApprovalPeekCounter(2, 5) != "2 / 5" {
		t.Fatalf("ApprovalPeekCounter unexpected: en=%q zh=%q", en.ApprovalPeekCounter(2, 5), zh.ApprovalPeekCounter(2, 5))
	}
	if got := en.ApprovalPeekBadgeLabel(3); got != "Peek pending approvals (3)" || zh.ApprovalPeekBadgeLabel(3) != "原地查看待审批（3）" {
		t.Fatalf("ApprovalPeekBadgeLabel unexpected: en=%q zh=%q", en.ApprovalPeekBadgeLabel(3), zh.ApprovalPeekBadgeLabel(3))
	}
	if got := en.ElapsedUnderMinute(); got != "<1m" || zh.ElapsedUnderMinute() != "<1m" {
		t.Fatalf("ElapsedUnderMinute unexpected: en=%q zh=%q", en.ElapsedUnderMinute(), zh.ElapsedUnderMinute())
	}
	if got := en.ElapsedSeconds(42); got != "42s" || zh.ElapsedSeconds(42) != "42s" {
		t.Fatalf("ElapsedSeconds unexpected: en=%q zh=%q", en.ElapsedSeconds(42), zh.ElapsedSeconds(42))
	}
	if got := en.ElapsedMinutes(7); got != "7m" || zh.ElapsedMinutes(7) != "7m" {
		t.Fatalf("ElapsedMinutes unexpected: en=%q zh=%q", en.ElapsedMinutes(7), zh.ElapsedMinutes(7))
	}
	if got := en.ElapsedHours(2); got != "2h" || zh.ElapsedHours(2) != "2h" {
		t.Fatalf("ElapsedHours unexpected: en=%q zh=%q", en.ElapsedHours(2), zh.ElapsedHours(2))
	}
	if got := en.ElapsedDays(3); got != "3d" || zh.ElapsedDays(3) != "3d" {
		t.Fatalf("ElapsedDays unexpected: en=%q zh=%q", en.ElapsedDays(3), zh.ElapsedDays(3))
	}
	if got := en.ApprovalWaitingElapsed("2m"); got != "Waiting 2m" || zh.ApprovalWaitingElapsed("2m") != "已等待 2m" {
		t.Fatalf("ApprovalWaitingElapsed unexpected: en=%q zh=%q", en.ApprovalWaitingElapsed("2m"), zh.ApprovalWaitingElapsed("2m"))
	}
	if got := en.NotifyChattyTitle("feat/auth"); got != "Frequent alerts from feat/auth" || zh.NotifyChattyTitle("feat/auth") != "「feat/auth」提醒较频繁" {
		t.Fatalf("NotifyChattyTitle unexpected: en=%q zh=%q", en.NotifyChattyTitle("feat/auth"), zh.NotifyChattyTitle("feat/auth"))
	}
	for _, pair := range [][2]string{
		{en.ApprovalPeekNext(), zh.ApprovalPeekNext()},
		{en.ApprovalPeekPrev(), zh.ApprovalPeekPrev()},
		{en.ApprovalPeekDefer(), zh.ApprovalPeekDefer()},
		{en.ApprovalPeekOpenSession(), zh.ApprovalPeekOpenSession()},
		{en.ApprovalPeekAllHandled(), zh.ApprovalPeekAllHandled()},
		{en.ApprovalPeekOtherSession(), zh.ApprovalPeekOtherSession()},
		{en.ApprovalDetailsShow(), zh.ApprovalDetailsShow()},
		{en.ApprovalDetailsHide(), zh.ApprovalDetailsHide()},
		{en.ActionDescApprovalPeek(), zh.ActionDescApprovalPeek()},
		{en.ApprovalDecisionAllowedOnce(), zh.ApprovalDecisionAllowedOnce()},
		{en.ApprovalDecisionAllowedSession(), zh.ApprovalDecisionAllowedSession()},
		{en.ApprovalDecisionDenied(), zh.ApprovalDecisionDenied()},
		{en.ToolAccessRead(), zh.ToolAccessRead()},
		{en.ToolAccessWrite(), zh.ToolAccessWrite()},
		{en.ToolAccessExecute(), zh.ToolAccessExecute()},
		{en.NotifyChattyBody(), zh.NotifyChattyBody()},
		{en.NotifyChattyMuteAction(), zh.NotifyChattyMuteAction()},
		{en.TimelineJumpLatest(), zh.TimelineJumpLatest()},
		{en.TimelineJumpLatestLabel(), zh.TimelineJumpLatestLabel()},
		{en.SettingsRowAutoSummonPeek(), zh.SettingsRowAutoSummonPeek()},
		{en.SettingsRowAutoSummonPeekDesc(), zh.SettingsRowAutoSummonPeekDesc()},
		{en.SettingsRowQuietWhenViewing(), zh.SettingsRowQuietWhenViewing()},
		{en.SettingsRowQuietWhenViewingDesc(), zh.SettingsRowQuietWhenViewingDesc()},
		{en.SettingsRowWaitingEscalation(), zh.SettingsRowWaitingEscalation()},
		{en.SettingsRowWaitingEscalationDesc(), zh.SettingsRowWaitingEscalationDesc()},
		{en.SettingsRowChattyMuteSuggestion(), zh.SettingsRowChattyMuteSuggestion()},
		{en.SettingsRowChattyMuteSuggestionDesc(), zh.SettingsRowChattyMuteSuggestionDesc()},
	} {
		if pair[0] == "" || pair[1] == "" {
			t.Fatalf("new desktop locale entry unexpectedly empty: en=%q zh=%q", pair[0], pair[1])
		}
	}

	// Verify non-Git folder draft ready hints and folder-friendly copy.
	if got := en.TimelineDraftReadyHintFolder("Finance Q1", "omp"); got != "Ready in Finance Q1 · Using omp. Type below or press i to start." {
		t.Fatalf("en-US TimelineDraftReadyHintFolder = %q", got)
	}
	if got := zh.TimelineDraftReadyHintFolder("Finance Q1", "omp"); got != "已在 Finance Q1 就绪 · 当前引擎 omp，在下方输入或按 i 开始。" {
		t.Fatalf("zh-CN TimelineDraftReadyHintFolder = %q", got)
	}
	if got := en.TimelineDraftReadyHintFolderStandard("Finance Q1", "omp"); got != "Ready in Finance Q1 · Using omp. Type below to start." {
		t.Fatalf("en-US TimelineDraftReadyHintFolderStandard = %q", got)
	}
	if got := zh.TimelineDraftReadyHintFolderStandard("Finance Q1", "omp"); got != "已在 Finance Q1 就绪 · 当前引擎 omp，在下方输入即可开始。" {
		t.Fatalf("zh-CN TimelineDraftReadyHintFolderStandard = %q", got)
	}
	if got := en.WorkspaceFolderMenuHint(); got != "Sessions run directly in this folder." || strings.Contains(strings.ToLower(got), "git") {
		t.Fatalf("en-US WorkspaceFolderMenuHint = %q", got)
	}
	if got := zh.WorkspaceFolderMenuHint(); got != "会话将直接在此文件夹目录中运行。" || strings.Contains(strings.ToLower(got), "git") {
		t.Fatalf("zh-CN WorkspaceFolderMenuHint = %q", got)
	}
	if got := en.SettingsPageProjectsDesc(); !strings.Contains(got, "folders") {
		t.Fatalf("en-US SettingsPageProjectsDesc = %q", got)
	}
	if got := zh.SettingsPageProjectsDesc(); !strings.Contains(got, "文件夹") {
		t.Fatalf("zh-CN SettingsPageProjectsDesc = %q", got)
	}
	if got := en.SettingsProjectsEmpty(); !strings.Contains(got, "local folder") {
		t.Fatalf("en-US SettingsProjectsEmpty = %q", got)
	}
	if got := zh.SettingsProjectsEmpty(); !strings.Contains(got, "本地文件夹") {
		t.Fatalf("zh-CN SettingsProjectsEmpty = %q", got)
	}
}

func TestCatalogContainsNoTelemetryMarketingCopy(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)(telemetry|0tel|零遥测|无遥测)`)
	for _, filename := range []string{"en-US.json", "zh-CN.json"} {
		keys := readCatalogKeys(t, filename)
		for k, v := range keys {
			if forbidden.MatchString(v) {
				t.Errorf("%s key %q contains forbidden telemetry marketing copy: %q", filename, k, v)
			}
		}
	}
}

func readCatalogKeys(t *testing.T, filename string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read %s: %v", filename, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal %s: %v", filename, err)
	}
	out := make(map[string]string, len(doc))
	for k, v := range doc {
		if strings.HasPrefix(k, "@") {
			continue
		}
		var msg string
		if err := json.Unmarshal(v, &msg); err != nil {
			t.Fatalf("%s key %q is not a string message: %v", filename, k, err)
		}
		out[k] = msg
	}
	return out
}
