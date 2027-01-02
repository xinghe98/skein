package gui

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func assertZeroMyGoHygiene(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}

func newNonGitAndGitFixtureApp(t *testing.T) (*App, *projectGroup, *threadItem, *projectGroup, *threadItem) {
	t.Helper()
	folderDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(folderDir, "budget.csv"), []byte("Dept,Amount\nR&D,100\n"), 0o644); err != nil {
		t.Fatalf("write budget.csv: %v", err)
	}
	gitDir := t.TempDir()

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})

	now := time.Now().UTC()
	folderThread := &threadItem{
		ID:             "sess-folder-1",
		ProjectID:      "proj-folder",
		ProjectName:    "Finance Q1",
		HostID:         "host-local",
		HostCapsule:    "local",
		WorktreeID:     "wt-folder-synth",
		WorktreeName:   "main",
		WorktreePath:   folderDir,
		BranchName:     "main",
		BaseBranch:     "main",
		IsMainWorktree: true,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     folderDir,
			WorktreePath: folderDir,
			Branch:       "main",
		},
		Title:           "Q1 Budget Review",
		Age:             "2m",
		CreatedAt:       now.Add(-5 * time.Minute),
		UpdatedAt:       now.Add(-2 * time.Minute),
		Harness:         protocol.HarnessOMP,
		ModelLabel:      "omp",
		AccessMode:      protocol.AccessAsk,
		Status:          protocol.SessionIdle,
		Additions:       42,
		Deletions:       7,
		RawPatch:        "diff --git a/budget.csv b/budget.csv\n--- a/budget.csv\n+++ b/budget.csv\n@@ -1 +1 @@\n-old\n+new\n",
		Capabilities:    protocol.Capabilities{CanResume: true, CanSteer: true},
		Messages: []*timelineMessage{
			{
				ID:      101,
				MsgKey:  "msg-folder-u1",
				Role:    protocol.RoleUser,
				Content: "Summarize Q1 budget",
				Done:    true,
			},
			{
				ID:            102,
				MsgKey:        "msg-folder-a1",
				Role:          protocol.RoleAssistant,
				Harness:       protocol.HarnessOMP,
				Content:       "Summary complete.",
				Done:          true,
				ShowFilesChip: true,
				FilesChanged:  3,
				DiffAdd:       55,
				DiffDel:       12,
			},
		},
	}
	folderSibling := &threadItem{
		ID:             "sess-folder-2",
		ProjectID:      "proj-folder",
		ProjectName:    "Finance Q1",
		HostID:         "host-local",
		HostCapsule:    "local",
		WorktreeID:     "wt-folder-synth",
		WorktreeName:   "main",
		WorktreePath:   folderDir,
		BranchName:     "feat/should-hide",
		IsMainWorktree: true,
		Title:          "Q1 Forecast Notes",
		Age:            "5m",
		CreatedAt:      now.Add(-10 * time.Minute),
		UpdatedAt:      now.Add(-5 * time.Minute),
		Harness:        protocol.HarnessOMP,
		Status:         protocol.SessionIdle,
		PeerPresence: &protocol.PeerPresence{
			SessionID: "sess-folder-2",
			ProjectID: "proj-folder",
			Title:     "Q1 Forecast Notes",
			Harness:   protocol.HarnessOMP,
			Status:    protocol.SessionIdle,
			Branch:    "feat/should-hide",
		},
	}
	folderProj := &projectGroup{
		ID:            "proj-folder",
		HostID:        "host-local",
		Name:          "Finance Q1",
		HostCapsule:   "local",
		RootPath:      folderDir,
		DefaultBranch: "main",
		WorkspaceKind: protocol.WorkspaceKindFolder,
		Worktrees: []protocol.WorktreeInfo{
			{ID: "wt-folder-synth", ProjectID: "proj-folder", Name: "main", Path: folderDir, Branch: "main", IsMain: true},
		},
		Threads: []*threadItem{folderThread, folderSibling},
	}

	gitThread := &threadItem{
		ID:             "sess-git-1",
		ProjectID:      "proj-git",
		ProjectName:    "Core Repo",
		HostID:         "host-local",
		HostCapsule:    "local",
		WorktreeID:     "wt-git-feat",
		WorktreeName:   "wt-sync",
		WorktreePath:   gitDir,
		BranchName:     "feat/sync-engine",
		BaseBranch:     "main",
		IsMainWorktree: false,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     gitDir,
			WorktreePath: gitDir,
			Branch:       "feat/sync-engine",
		},
		Title:        "Fix Sync Engine",
		Age:          "1m",
		CreatedAt:    now.Add(-3 * time.Minute),
		UpdatedAt:    now.Add(-1 * time.Minute),
		Harness:      protocol.HarnessCodex,
		ModelLabel:   "codex",
		AccessMode:   protocol.AccessAutoEdit,
		Status:       protocol.SessionIdle,
		Additions:    19,
		Deletions:    5,
		Capabilities: protocol.Capabilities{CanResume: true, CanSteer: true},
	}
	gitProj := &projectGroup{
		ID:            "proj-git",
		HostID:        "host-local",
		Name:          "Core Repo",
		HostCapsule:   "local",
		RootPath:      gitDir,
		DefaultBranch: "main",
		WorkspaceKind: protocol.WorkspaceKindGit,
		Worktrees: []protocol.WorktreeInfo{
			{ID: "wt-git-feat", ProjectID: "proj-git", Name: "wt-sync", Path: gitDir, Branch: "feat/sync-engine", BaseBranch: "main", IsMain: false},
		},
		Threads: []*threadItem{gitThread},
	}

	app.projects = []*projectGroup{folderProj, gitProj}
	app.selectedProjIdx = 0
	app.selectedProjectID = folderProj.ID
	app.draftProjectMode = false
	app.rebuildFlatThreads()
	app.selectActiveThread(folderThread)
	return app, folderProj, folderThread, gitProj, gitThread
}

func TestNonGitSidebarRowsAndDraftRowHideGitMetadataWhileGitSiblingPreservesIt(t *testing.T) {
	app, folderProj, folderThread, _, _ := newNonGitAndGitFixtureApp(t)
	defer app.Close()

	// Seed a saved new-thread draft on the non-Git folder project with polluted WorktreeBranch.
	app.ensureDraftMaps()
	app.projectNewDrafts[folderProj.ID] = projectNewDraftEntry{
		composerDraftEntry: composerDraftEntry{
			Text:        "Draft budget summary",
			UpdatedAtMs: time.Now().UnixMilli(),
		},
		Harness:        protocol.HarnessOMP,
		WorktreeID:     "wt-stale",
		WorktreeBranch: "feat/ghost-branch",
		CreateWorktree: true,
	}
	app.sidebarOpen = true
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()

	texts := tt.Texts()
	if !tt.HasText("Q1 Budget Review") {
		t.Fatalf("expected folder thread title in sidebar; texts=%v", texts)
	}
	if !tt.HasText("Draft budget summary") {
		t.Fatalf("expected folder project new-draft preview in sidebar; texts=%v", texts)
	}
	// Non-Git folder thread & draft row must NOT show "main", "feat/ghost-branch", "+42", "-7".
	for _, forbidden := range []string{"main", "feat/ghost-branch", "+42", "-7"} {
		if tt.HasText(forbidden) {
			t.Fatalf("non-Git sidebar leaked git metadata %q; texts=%v", forbidden, texts)
		}
	}
	// Sibling Git project in the same app MUST still show its branch and +19 / -5 diff stats.
	for _, want := range []string{"feat/sync-engine", "+19", "-5"} {
		if !tt.HasText(want) {
			t.Fatalf("sibling Git project missing %q in sidebar; texts=%v", want, texts)
		}
	}

	// Sidebar search must not match non-Git threads or drafts by polluted branch names.
	if app.projectNewDraftMatchesQuery(folderProj.ID, "ghost-branch") {
		t.Fatalf("projectNewDraftMatchesQuery unexpectedly matched branch on non-Git project")
	}
	ensureString(&app.sidebarQuery).Set("feat/should-hide")
	app.rebuildFlatThreads()
	if len(app.flatThreads) != 0 {
		t.Fatalf("rebuildFlatThreads matched non-Git thread by polluted branch: %d", len(app.flatThreads))
	}
	if got := app.collectSidebarMatchedThreads(); len(got) != 0 {
		t.Fatalf("collectSidebarMatchedThreads matched non-Git thread by polluted branch: %d", len(got))
	}
	ensureString(&app.sidebarQuery).Set("feat/sync-engine")
	app.rebuildFlatThreads()
	if len(app.flatThreads) != 1 || app.flatThreads[0].ID != "sess-git-1" {
		t.Fatalf("expected Git branch search to still match Git thread; got=%d", len(app.flatThreads))
	}
	ensureString(&app.sidebarQuery).Set("")
	app.rebuildFlatThreads()

	// Format overlap tooltip on non-Git folder skips ov.Branches and falls back to SessionTitles.
	folderThread.OverlapCount = 1
	folderThread.PeerOverlaps = []protocol.FileOverlap{
		{
			FilePath:      "budget.csv",
			SessionIDs:    []string{folderThread.ID, "sess-folder-2"},
			Branches:      []string{"main", "feat/hidden-peer-branch"},
			SessionTitles: []string{folderThread.Title, "Q1 Forecast Notes"},
		},
	}
	tip := app.formatSidebarOverlapTooltip(folderThread)
	if strings.Contains(tip, "feat/hidden-peer-branch") || !strings.Contains(tip, "Q1 Forecast Notes") {
		t.Fatalf("non-Git overlap tooltip = %q, want SessionTitle without branch", tip)
	}

	assertZeroMyGoHygiene(t, tt)
}

func TestNonGitEmptyDraftReadyHintBilingual(t *testing.T) {
	app, folderProj, _, _, _ := newNonGitAndGitFixtureApp(t)
	defer app.Close()

	if got := app.resolveDraftBranch(folderProj); got != "" {
		t.Fatalf("resolveDraftBranch(folderProj) = %q, want empty", got)
	}

	app.openDraftProjectMode(0)
	tt := ui.NewTester(app.View, 1380, 860)

	// EN Vim mode
	app.vimEnabled = true
	app.setLocale("en-US")
	tt.Frame()
	wantEnVim := app.msgs().TimelineDraftReadyHintFolder(folderProj.Name, string(app.effectiveComposerHarness()))
	if !tt.HasText(wantEnVim) || tt.HasText("(main)") {
		t.Fatalf("expected EN folder Vim draft hint %q without (main); texts=%v", wantEnVim, tt.Texts())
	}

	// EN Standard mode
	app.vimEnabled = false
	app.notifyAll()
	tt.Frame()
	wantEnStd := app.msgs().TimelineDraftReadyHintFolderStandard(folderProj.Name, string(app.effectiveComposerHarness()))
	if !tt.HasText(wantEnStd) || tt.HasText("(main)") {
		t.Fatalf("expected EN folder Standard draft hint %q without (main); texts=%v", wantEnStd, tt.Texts())
	}

	// ZH Vim mode
	app.vimEnabled = true
	app.setLocale("zh-CN")
	tt.Frame()
	wantZhVim := app.msgs().TimelineDraftReadyHintFolder(folderProj.Name, string(app.effectiveComposerHarness()))
	if !tt.HasText(wantZhVim) || tt.HasText("（main）") {
		t.Fatalf("expected ZH folder Vim draft hint %q without （main）; texts=%v", wantZhVim, tt.Texts())
	}

	// ZH Standard mode
	app.vimEnabled = false
	app.notifyAll()
	tt.Frame()
	wantZhStd := app.msgs().TimelineDraftReadyHintFolderStandard(folderProj.Name, string(app.effectiveComposerHarness()))
	if !tt.HasText(wantZhStd) || tt.HasText("（main）") {
		t.Fatalf("expected ZH folder Standard draft hint %q without （main）; texts=%v", wantZhStd, tt.Texts())
	}

	assertZeroMyGoHygiene(t, tt)
}

func TestNonGitRightPanelTabsCoercionActionsAndStatusBar(t *testing.T) {
	app, folderProj, _, gitProj, gitThread := newNonGitAndGitFixtureApp(t)
	defer app.Close()

	// Pollute diffFiles and attempt to force rightTabDiff.
	app.diffFiles = []protocol.DiffFileStat{
		{Path: "budget.csv", Status: "M", Additions: 10, Deletions: 2},
	}
	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	app.statusbarStyle = "lualine"
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()

	// Right panel tabs strictly [Artifacts, Outline, Plan].
	wantTabs := []int{rightTabArtifacts, rightTabOutline, rightTabPlan}
	if gotTabs := app.rightPanelTabsForActiveWorkspace(); !slices.Equal(gotTabs, wantTabs) {
		t.Fatalf("rightPanelTabsForActiveWorkspace() = %v, want %v", gotTabs, wantTabs)
	}
	if !tt.HasText("Artifacts") || !tt.HasText("Outline") || !tt.HasText("Plan") {
		t.Fatalf("expected Artifacts/Outline/Plan tabs rendered; texts=%v", tt.Texts())
	}
	if tt.HasText("Diff") || tt.HasText("Files (1)") || tt.HasText("No file changes in this worktree yet.") {
		t.Fatalf("expected Diff/Files tabs and diff body hidden on non-Git folder; texts=%v", tt.Texts())
	}

	// setRightTab coerces rightTabDiff / rightTabFiles to rightTabArtifacts.
	app.setRightTab(rightTabDiff)
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("setRightTab(rightTabDiff) -> %d, want rightTabArtifacts (%d)", app.rightTab, rightTabArtifacts)
	}
	app.setRightTab(rightTabFiles)
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("setRightTab(rightTabFiles) -> %d, want rightTabArtifacts (%d)", app.rightTab, rightTabArtifacts)
	}

	// Git-only actions must no-op safely without opening Commit popover or entering ModeOverlay / ModeDiffNote.
	reg := app.vim.Registry()
	app.vim.SetMode(vim.ModeNormal)
	app.vim.SetContext(vim.CtxTimeline)
	origOrder := app.diffOrderMode
	for _, actionID := range []string{
		vim.ActionToggleCommitPopover,
		vim.ActionRightTabDiff,
		vim.ActionRightTabFiles,
		vim.ActionDiffAddNote,
		vim.ActionDiffSendAllNotes,
		vim.ActionDiffApplyHunk,
		vim.ActionDiffRevertHunk,
		vim.ActionDiffHunkNext,
		vim.ActionDiffHunkPrev,
		vim.ActionDiffFileNext,
		vim.ActionDiffFilePrev,
		vim.ActionDiffToggleOrder,
	} {
		if err := reg.Execute(actionID, nil); err != nil {
			t.Fatalf("action %s returned error: %v", actionID, err)
		}
	}
	if ensureBool(&app.commitPopoverOpen).Peek() {
		t.Fatal("ActionToggleCommitPopover opened commit popover on non-Git folder")
	}
	if app.vim.Mode() == vim.ModeOverlay || app.vim.Mode() == vim.ModeDiffNote {
		t.Fatalf("git-only actions transitioned vim mode to %q on non-Git folder", app.vim.Mode())
	}
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("git-only actions changed rightTab to %d on non-Git folder", app.rightTab)
	}
	if len(app.diffNotes) != 0 {
		t.Fatalf("ActionDiffAddNote added %d notes on non-Git folder", len(app.diffNotes))
	}
	if app.diffOrderMode != origOrder {
		t.Fatalf("ActionDiffToggleOrder mutated diffOrderMode from %q to %q", origOrder, app.diffOrderMode)
	}

	// :command bar hides diff.* completions and ignores :difforder.
	if cands := app.commandCompletionCandidates("diff"); len(cands) != 0 {
		t.Fatalf("expected no diff.* command completions on non-Git folder, got %v", cands)
	}
	app.executeCommandLine(":difforder alpha")
	if app.diffOrderMode != origOrder {
		t.Fatalf(":difforder mutated diffOrderMode on non-Git folder")
	}

	// moveActiveThreadWorktree no-ops on non-Git folder, while actionSelectWorktree with no args opens Folder Workspace popover.
	origWTCount := len(folderProj.Worktrees)
	app.moveActiveThreadWorktree("", true, "feat/should-not-create")
	if len(folderProj.Worktrees) != origWTCount {
		t.Fatalf("moveActiveThreadWorktree mutated worktrees on non-Git folder")
	}
	if err := reg.Execute(actionSelectWorktree, nil); err != nil {
		t.Fatalf("actionSelectWorktree(nil) failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Folder Workspace") || !tt.HasText("Sessions run directly in this folder.") {
		t.Fatalf("expected Folder Workspace popover with folder hint; texts=%v", tt.Texts())
	}
	app.closeWherePopover()
	tt.Frame()

	// Bottom status bar hides branch and +N/-M in both lualine and minimal modes on non-Git folder.
	for _, mode := range []string{"lualine", "minimal"} {
		app.statusbarStyle = mode
		app.notifyAll()
		tt.Frame()
		for _, forbidden := range []string{"+42", "-7", "main"} {
			if tt.HasText(forbidden) {
				t.Fatalf("status bar (%s) leaked %q on non-Git folder; texts=%v", mode, forbidden, tt.Texts())
			}
		}
	}

	// OpenInEditor targets folder root rather than polluted diffFiles[0]; luaWorkspaceSnapshot omits branch.
	var launchedArgs []string
	app.editorLauncher = func(bin string, args []string) error {
		launchedArgs = append([]string{bin}, args...)
		return nil
	}
	if err := app.OpenInEditor("", 1); err != nil {
		t.Fatalf("OpenInEditor: %v", err)
	}
	if strings.Contains(strings.Join(launchedArgs, " "), "budget.csv") {
		t.Fatalf("OpenInEditor targeted polluted diffFile instead of folder root: %v", launchedArgs)
	}
	snap := app.luaWorkspaceSnapshot()
	if br, _ := snap["branch"].(string); br != "" {
		t.Fatalf("luaWorkspaceSnapshot branch = %q on non-Git folder, want empty", br)
	}

	// Switching to sibling Git project restores status bar branch & diff stats + Lua snapshot branch.
	app.selectActiveThread(gitThread)
	app.statusbarStyle = "lualine"
	app.notifyAll()
	tt.Frame()
	if !tt.HasText(gitThread.BranchName) || !tt.HasText("+19") || !tt.HasText("-5") {
		t.Fatalf("expected Git project status bar to render branch and +19/-5; texts=%v", tt.Texts())
	}
	if br, _ := app.luaWorkspaceSnapshot()["branch"].(string); br != gitThread.BranchName {
		t.Fatalf("Git luaWorkspaceSnapshot branch = %q, want %q", br, gitThread.BranchName)
	}
	_ = gitProj

	assertZeroMyGoHygiene(t, tt)
}

func TestNonGitTimelineDiffSummaryPeerCardsSubagentsAndMarkdownLinks(t *testing.T) {
	app, _, folderThread, _, _ := newNonGitAndGitFixtureApp(t)
	defer app.Close()

	// Add a peer card with polluted branch names to the folder thread.
	peerMsg := &timelineMessage{
		ID:      103,
		MsgKey:  "msg-folder-peer",
		Role:    protocol.RoleSystem,
		Done:    true,
		Content: "Updated forecast numbers.",
		PeerCard: &timelinePeerCard{
			MessageID:     "pm-1",
			Kind:          protocol.PeerMsgInfo,
			Direction:     client.PeerDirectionIncoming,
			FromSessionID: "sess-folder-2",
			FromTitle:     "Q1 Forecast Notes",
			FromBranch:    "feat/peer-secret-branch",
			FromHarness:   protocol.HarnessOMP,
			ToSessionID:   folderThread.ID,
			ToTitle:       folderThread.Title,
			ToBranch:      "feat/target-secret-branch",
			ToHarness:     protocol.HarnessOMP,
			Body:          "Updated forecast numbers.",
		},
	}
	app.peerCardExpanded[peerMsg.peerFoldKey()] = true
	folderThread.Messages = append(folderThread.Messages, peerMsg)
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()

	// Assistant turn footer must hide inline diff summary chip even though ShowFilesChip=true & DiffAdd/DiffDel > 0.
	for _, forbidden := range []string{"3 files changed", "+55", "-12", "feat/peer-secret-branch", "feat/target-secret-branch"} {
		if tt.HasText(forbidden) {
			t.Fatalf("non-Git timeline leaked %q; texts=%v", forbidden, tt.Texts())
		}
	}
	if tag := app.formatPeerSenderTag(peerMsg.PeerCard); strings.Contains(tag, "feat/peer-secret-branch") {
		t.Fatalf("formatPeerSenderTag leaked branch on non-Git folder: %q", tag)
	}

	// Subagent workspace label omits "Own branch" for non-Git while keeping it for Git.
	m := app.msgs()
	sa := client.ActivityItem{
		Collab: &client.SubagentCollab{
			WorkspaceCode: "branch",
			TypeCode:      "research",
		},
	}
	nonGitParts := colleagueMetaPartsForWorkspace(m, sa, false)
	if slices.Contains(nonGitParts, m.CollabWsBranch()) {
		t.Fatalf("non-Git colleagueMetaPartsForWorkspace leaked %q: %v", m.CollabWsBranch(), nonGitParts)
	}
	gitParts := colleagueMetaPartsForWorkspace(m, sa, true)
	if !slices.Contains(gitParts, m.CollabWsBranch()) {
		t.Fatalf("Git colleagueMetaPartsForWorkspace missing %q: %v", m.CollabWsBranch(), gitParts)
	}

	// Markdown link must NOT match polluted app.diffFiles on non-Git folder.
	app.diffFiles = []protocol.DiffFileStat{{Path: "budget.csv", Status: "M", Additions: 2}}
	app.diffFilesRev++
	parsed, ok := app.parseMarkdownFileLinkForActiveContext("./budget.csv")
	if !ok {
		t.Fatal("expected ./budget.csv to parse as markdown file link")
	}
	if parsed.MatchedDiffIdx != -1 {
		t.Fatalf("non-Git markdown link MatchedDiffIdx = %d, want -1", parsed.MatchedDiffIdx)
	}
	app.rightTab = rightTabArtifacts
	app.openDiffFileFromMarkdownLink(0)
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("openDiffFileFromMarkdownLink switched rightTab to %d on non-Git folder", app.rightTab)
	}

	assertZeroMyGoHygiene(t, tt)
}

func TestNonGitArchivedModalQuickPickerAndAutocomplete(t *testing.T) {
	app, folderProj, folderThread, gitProj, gitThread := newNonGitAndGitFixtureApp(t)
	defer app.Close()

	// 1. Archived modal: verify archivedThreadItemFromSession strips git fields on non-Git folder.
	snap := client.StateSnapshot{
		Projects: []protocol.Project{
			{ID: folderProj.ID, Name: folderProj.Name, RootPath: folderProj.RootPath, DefaultBranch: "main", WorkspaceKind: protocol.WorkspaceKindFolder},
		},
		Worktrees: map[string][]protocol.WorktreeInfo{
			folderProj.ID: {{ID: "wt-folder-synth", ProjectID: folderProj.ID, Name: "main", Path: folderProj.RootPath, Branch: "main", IsMain: true}},
		},
	}
	archFromSnap := archivedThreadItemFromSession(protocol.Session{
		ID:         "sess-arch-folder",
		ProjectID:  folderProj.ID,
		WorktreeID: "wt-folder-synth",
		Title:      "Old Q4 Budget",
		Harness:    protocol.HarnessOMP,
		Archived:   true,
		Additions:  14,
		Deletions:  3,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     folderProj.RootPath,
			WorktreePath: folderProj.RootPath,
			Branch:       "main",
		},
	}, "host-local", "local", snap)
	if archFromSnap.BranchName != "" || archFromSnap.WorktreeName != "" || archFromSnap.SourceBranch() != "" || archFromSnap.Additions != 0 || archFromSnap.Deletions != 0 {
		t.Fatalf("archivedThreadItemFromSession leaked git metadata on folder: %+v", archFromSnap)
	}

	// Render archived modal with both a polluted non-Git archived row and a Git archived row.
	archFolderRow := &threadItem{
		ID:             "sess-arch-folder",
		ProjectID:      folderProj.ID,
		ProjectName:    folderProj.Name,
		HostID:         "host-local",
		HostCapsule:    "local",
		BranchName:     "main",
		WorktreeName:   "main",
		IsMainWorktree: true,
		Title:          "Old Q4 Budget",
		Age:            "2d",
		Harness:        protocol.HarnessOMP,
		Archived:       true,
	}
	archGitRow := &threadItem{
		ID:             "sess-arch-git",
		ProjectID:      gitProj.ID,
		ProjectName:    gitProj.Name,
		HostID:         "host-local",
		HostCapsule:    "local",
		BranchName:     "feat/archived-git",
		WorktreeName:   "wt-old",
		IsMainWorktree: false,
		Title:          "Old PR Review",
		Age:            "3d",
		Harness:        protocol.HarnessCodex,
		Archived:       true,
	}
	app.archivedThreads = []*threadItem{archFolderRow, archGitRow}
	app.archivedLoading = false
	if filtered := app.filterArchivedThreads(app.archivedThreads, "main"); len(filtered) != 0 {
		t.Fatalf("filterArchivedThreads matched non-Git archived thread by branch: %d", len(filtered))
	}

	tt := ui.NewTester(app.View, 1440, 900)
	app.openArchivedModal()
	tt.Frame()
	if !tt.HasText("Old Q4 Budget") || !tt.HasText("feat/archived-git") {
		t.Fatalf("expected archived rows rendered; texts=%v", tt.Texts())
	}
	if tt.HasText("main") {
		t.Fatalf("archived modal rendered 'main' branch on non-Git folder row; texts=%v", tt.Texts())
	}
	app.closeArchivedModal()
	tt.Frame()

	// 2. Quick Picker: hides Files tab, git-only actions, branch subtitle, and preview worktree/branch/+N -M.
	app.diffFiles = []protocol.DiffFileStat{{Path: "budget.csv", Status: "M", Additions: 10, Deletions: 2}}
	app.openPicker(pickerCatFiles)
	if app.pickerCategory != pickerCatAll {
		t.Fatalf("openPicker(pickerCatFiles) on non-Git folder got category %q, want %q", app.pickerCategory, pickerCatAll)
	}
	items := app.collectPickerItems()
	var sawFolderThread, sawGitThread bool
	for _, it := range items {
		if it.Category == pickerCatFiles {
			t.Fatalf("collectPickerItems included Files item %q on non-Git folder", it.Title)
		}
		if it.Category == pickerCatActions && isGitOnlyPickerAction(it.ActionSpec.ID) {
			t.Fatalf("collectPickerItems included git-only action %q on non-Git folder", it.ActionSpec.ID)
		}
		if it.ID == "thread:"+folderThread.ID {
			sawFolderThread = true
			if strings.Contains(it.Subtitle, "main") {
				t.Fatalf("non-Git thread picker subtitle leaked branch: %q", it.Subtitle)
			}
		}
		if it.ID == "thread:"+gitThread.ID {
			sawGitThread = true
			if !strings.Contains(it.Subtitle, gitThread.BranchName) {
				t.Fatalf("Git thread picker subtitle missing branch: %q", it.Subtitle)
			}
		}
	}
	if !sawFolderThread || !sawGitThread {
		t.Fatalf("expected both folder and git threads in picker items (folder=%v git=%v)", sawFolderThread, sawGitThread)
	}

	// Render picker with folder thread selected (index 0) and inspect rendered UI.
	app.pickerCategory = pickerCatThreads
	app.pickerIdx = 0
	app.notifyOverlay()
	tt.Frame()
	if tt.HasText("Files") {
		t.Fatalf("quick picker rendered Files category tab on non-Git folder; texts=%v", tt.Texts())
	}
	if tt.HasText("+42") || tt.HasText("-7") || tt.HasText("main (main)") {
		t.Fatalf("quick picker preview leaked git worktree/branch/diff on non-Git folder; texts=%v", tt.Texts())
	}
	app.closePicker()
	tt.Frame()

	// 3. @session and @file autocomplete on non-Git folder omit branch and Modified badge.
	acSessions, hasSiblings := app.buildSessionACItems(folderThread, "")
	if !hasSiblings || len(acSessions) == 0 {
		t.Fatal("expected sibling session in @session autocomplete")
	}
	for _, it := range acSessions {
		if it.SessionBranch != "" || strings.Contains(it.Secondary, "should-hide") {
			t.Fatalf("@session autocomplete leaked branch on non-Git folder: %+v", it)
		}
	}
	if byBranch, _ := app.buildSessionACItems(folderThread, "should-hide"); len(byBranch) != 0 {
		t.Fatalf("@session autocomplete matched non-Git session by polluted branch: %+v", byBranch)
	}
	_, modifiedMap := app.candidateWorkspaceFiles(folderThread)
	if len(modifiedMap) != 0 {
		t.Fatalf("candidateWorkspaceFiles marked files as modified on non-Git folder: %v", modifiedMap)
	}

	assertZeroMyGoHygiene(t, tt)
}

type nonGitLiveMockServer struct {
	mu           sync.Mutex
	hostID       string
	project      protocol.Project
	worktrees    []protocol.WorktreeInfo
	session      protocol.Session
	diffPayload  protocol.DiffUpdatedPayload
	calledMethod map[string]int
}

func (s *nonGitLiveMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *nonGitLiveMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &officeMockPipeStream{r: s2cR, w: c2sW}
	srv := &officeMockPipeStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *nonGitLiveMockServer) serve(st *officeMockPipeStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		s.mu.Lock()
		if s.calledMethod == nil {
			s.calledMethod = make(map[string]int)
		}
		s.calledMethod[req.Method]++
		s.mu.Unlock()

		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-nongit-test",
				HostID:        s.hostID,
				HostName:      "local",
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK([]protocol.Project{s.project})
		case protocol.MethodSessionList:
			sendOK([]protocol.Session{s.session})
		case protocol.MethodWorktreeList:
			sendOK(s.worktrees)
		case protocol.MethodWorktreeDiff:
			sendOK(s.diffPayload)
		case protocol.MethodWorktreeBranches:
			sendOK([]protocol.BranchRef{{Name: "main", Current: true}})
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodWorkspaceArtifacts:
			sendOK(protocol.WorkspaceArtifactsResult{ProjectID: s.project.ID, RootPath: s.project.RootPath})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func TestNonGitLivePoolSyncStripsGitMetadataAndSkipsGitRPCs(t *testing.T) {
	wsDir := t.TempDir()
	srv := &nonGitLiveMockServer{
		hostID: "host-local",
		project: protocol.Project{
			ID:            "proj-live-folder",
			HostID:        "host-local",
			Name:          "Ops Docs",
			RootPath:      wsDir,
			DefaultBranch: "main",
			WorkspaceKind: protocol.WorkspaceKindFolder,
		},
		worktrees: []protocol.WorktreeInfo{
			{ID: "wt-synth-1", ProjectID: "proj-live-folder", Name: "main", Path: wsDir, Branch: "main", IsMain: true},
		},
		session: protocol.Session{
			ID:         "sess-live-folder-1",
			HostID:     "host-local",
			ProjectID:  "proj-live-folder",
			WorktreeID: "wt-synth-1",
			Title:      "Draft SOP",
			Harness:    protocol.HarnessOMP,
			Status:     protocol.SessionIdle,
			AccessMode: protocol.AccessAsk,
			Additions:  17,
			Deletions:  6,
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot:     wsDir,
				WorktreePath: wsDir,
				Branch:       "main",
			},
		},
		diffPayload: protocol.DiffUpdatedPayload{
			WorktreeID:     "wt-synth-1",
			TotalAdditions: 17,
			TotalDeletions: 6,
			Patch:          "diff --git a/sop.md b/sop.md\n",
			Files:          []protocol.DiffFileStat{{Path: "sop.md", Status: "M", Additions: 17, Deletions: 6}},
		},
	}

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "local",
		Mode:    protocol.TransportLocal,
		Address: "127.0.0.1",
	}, "tok-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(context.Background(), "host-local"); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListWorktrees(context.Background(), "host-local", "proj-live-folder"); err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if _, err := pool.ListSessions(context.Background(), "host-local", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return len(app.projects) == 1 && app.activeThread() != nil
	}, "live folder project and session sync")

	// Trigger refreshOpenedProjectAsync on the non-Git folder and verify ListBranches / DiffWorktree are NOT called.
	app.refreshOpenedProjectAsync("host-local", "proj-live-folder")
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return srv.calledMethod[protocol.MethodSessionList] >= 2
	}, "refreshOpenedProjectAsync session refresh")

	srv.mu.Lock()
	branchCalls := srv.calledMethod[protocol.MethodWorktreeBranches]
	diffCalls := srv.calledMethod[protocol.MethodWorktreeDiff]
	srv.mu.Unlock()
	if branchCalls != 0 || diffCalls != 0 {
		t.Fatalf("refreshOpenedProjectAsync invoked Git RPCs on non-Git folder: ListBranches=%d DiffWorktree=%d", branchCalls, diffCalls)
	}

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected synced active thread")
	}
	if th.BranchName != "" || th.WorktreeName != "" || th.BaseBranch != "" || th.SourceBranch() != "" {
		t.Fatalf("live synced non-Git thread leaked git branch/worktree fields: branch=%q wt=%q base=%q src=%q",
			th.BranchName, th.WorktreeName, th.BaseBranch, th.SourceBranch())
	}
	if th.WorktreePath != wsDir {
		t.Fatalf("expected non-Git thread WorktreePath=%q preserved for filesystem root, got %q", wsDir, th.WorktreePath)
	}
	if th.Additions != 0 || th.Deletions != 0 || th.RawPatch != "" {
		t.Fatalf("live synced non-Git thread leaked diff fields: +%d -%d patch=%q", th.Additions, th.Deletions, th.RawPatch)
	}
	if len(app.diffFiles) != 0 || app.rightTab != rightTabArtifacts {
		t.Fatalf("expected empty diffFiles and rightTabArtifacts, got diffFiles=%d rightTab=%d", len(app.diffFiles), app.rightTab)
	}

	tt.Frame()
	for _, forbidden := range []string{"main", "+17", "-6"} {
		if tt.HasText(forbidden) {
			t.Fatalf("live synced non-Git UI leaked %q; texts=%v", forbidden, tt.Texts())
		}
	}

	assertZeroMyGoHygiene(t, tt)
}
