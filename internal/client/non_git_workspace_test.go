package client_test

import (
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestNonGitWorkspacePresenterAndSnapshotSuppression(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	folderProj := protocol.Project{
		ID:            "proj-folder",
		HostID:        "host-1",
		Name:          "Q4 Docs",
		RootPath:      "/Users/alice/Q4-Docs",
		WorkspaceKind: protocol.WorkspaceKindFolder,
	}
	gitProj := protocol.Project{
		ID:            "proj-git",
		HostID:        "host-1",
		Name:          "skein",
		RootPath:      "/Users/alice/skein",
		DefaultBranch: "main",
		WorkspaceKind: protocol.WorkspaceKindGit,
	}

	snap := client.StateSnapshot{
		Hosts: []client.HostState{
			{Host: protocol.HostInfo{ID: "host-1", Name: "local", Mode: protocol.TransportLocal}, Phase: client.PhaseLive},
		},
		Projects: []protocol.Project{folderProj, gitProj},
		Worktrees: map[string][]protocol.WorktreeInfo{
			"proj-folder": {
				{
					ID:           "wt-folder",
					ProjectID:    "proj-folder",
					Name:         "Q4 Docs",
					Path:         "/Users/alice/Q4-Docs",
					Branch:       "stale-branch",
					BaseBranch:   "main",
					HeadCommit:   "abc123",
					Additions:    42,
					Deletions:    7,
					ChangedFiles: 2,
					Dirty:        true,
					IsMain:       true,
				},
			},
			"proj-git": {
				{
					ID:           "wt-git",
					ProjectID:    "proj-git",
					Name:         "main",
					Path:         "/Users/alice/skein",
					Branch:       "feat/ui",
					Additions:    15,
					Deletions:    3,
					ChangedFiles: 1,
					Dirty:        true,
					IsMain:       true,
				},
			},
		},
		Branches: map[string][]protocol.BranchRef{
			"proj-folder": {{Name: "stale-main", Current: true}},
			"proj-git":    {{Name: "main", IsDefault: true}, {Name: "feat/ui", Current: true}},
		},
		Sessions: map[string]protocol.Session{
			"sess-folder": {
				ID:         "sess-folder",
				ProjectID:  "proj-folder",
				WorktreeID: "wt-folder",
				HostID:     "host-1",
				Title:      "Draft Q4 Report",
				Harness:    protocol.HarnessCodex,
				Status:     protocol.SessionRunning,
				Additions:  42,
				Deletions:  7,
				SourceContext: &protocol.SessionSourceContext{
					RepoRoot:     "/Users/alice/Q4-Docs",
					WorktreePath: "/Users/alice/Q4-Docs",
					Branch:       "stale-branch",
					HeadSHA:      "abc123",
				},
				UpdatedAt: now,
			},
			"sess-git": {
				ID:         "sess-git",
				ProjectID:  "proj-git",
				WorktreeID: "wt-git",
				HostID:     "host-1",
				Title:      "Refactor UI",
				Harness:    protocol.HarnessCodex,
				Status:     protocol.SessionRunning,
				Additions:  15,
				Deletions:  3,
				SourceContext: &protocol.SessionSourceContext{
					RepoRoot:     "/Users/alice/skein",
					WorktreePath: "/Users/alice/skein",
					Branch:       "feat/ui",
					HeadSHA:      "def456",
				},
				UpdatedAt: now,
			},
		},
		Diffs: map[string]protocol.DiffUpdatedPayload{
			"sess-folder": {
				WorktreeID:     "wt-folder",
				Patch:          "diff --git a/notes.md b/notes.md\n+hello\n",
				Files:          []protocol.DiffFileStat{{Path: "notes.md", Status: "M", Additions: 42, Deletions: 7}},
				TotalAdditions: 42,
				TotalDeletions: 7,
			},
			"wt-folder": {
				WorktreeID:     "wt-folder",
				Patch:          "diff --git a/notes.md b/notes.md\n+hello\n",
				Files:          []protocol.DiffFileStat{{Path: "notes.md", Status: "M", Additions: 42, Deletions: 7}},
				TotalAdditions: 42,
				TotalDeletions: 7,
			},
			"wt-git": {
				WorktreeID:     "wt-git",
				Patch:          "diff --git a/app.go b/app.go\n+ok\n",
				Files:          []protocol.DiffFileStat{{Path: "app.go", Status: "M", Additions: 15, Deletions: 3}},
				TotalAdditions: 15,
				TotalDeletions: 3,
			},
		},
		PeerPresences: map[string]protocol.PeerPresence{
			"sess-folder": {
				SessionID: "sess-folder",
				ProjectID: "proj-folder",
				Branch:    "stale-branch",
				Status:    protocol.SessionRunning,
			},
			"sess-git": {
				SessionID: "sess-git",
				ProjectID: "proj-git",
				Branch:    "feat/ui",
				Status:    protocol.SessionRunning,
			},
		},
		PeerOverlaps: map[string][]protocol.FileOverlap{
			"proj-folder": {
				{
					ProjectID:     "proj-folder",
					FilePath:      "notes.md",
					SessionIDs:    []string{"sess-folder", "sess-folder-2"},
					SessionTitles: []string{"Draft Q4 Report", "Review Q4 Report"},
					Branches:      []string{"", ""},
					SameWorktree:  true,
				},
			},
		},
	}

	// 1. StateSnapshot.IsGitProject & IsGitSession
	if snap.IsGitProject("proj-folder") || snap.IsGitSession("sess-folder") {
		t.Fatalf("expected proj-folder / sess-folder to report IsGit == false")
	}
	if !snap.IsGitProject("proj-git") || !snap.IsGitSession("sess-git") {
		t.Fatalf("expected proj-git / sess-git to report IsGit == true")
	}
	if !snap.IsGitProject("unknown-proj") || !snap.IsGitSession("unknown-sess") {
		t.Fatalf("expected unknown project/session IDs to default IsGit == true")
	}

	// 2. BuildAttentionBuckets suppresses branch and diff counts for non-Git sessions, keeps Git intact.
	buckets := client.BuildAttentionBuckets(snap)
	var folderEntry, gitEntry *client.AttentionEntry
	for i := range buckets.Working {
		switch buckets.Working[i].SessionID {
		case "sess-folder":
			folderEntry = &buckets.Working[i]
		case "sess-git":
			gitEntry = &buckets.Working[i]
		}
	}
	if folderEntry == nil || gitEntry == nil {
		t.Fatalf("expected both working sessions in buckets: %+v", buckets.Working)
	}
	if folderEntry.SourceBranch != "" || folderEntry.Additions != 0 || folderEntry.Deletions != 0 {
		t.Fatalf("non-Git AttentionEntry leaked git metadata: %+v", *folderEntry)
	}
	if gitEntry.SourceBranch != "feat/ui" || gitEntry.Additions != 15 || gitEntry.Deletions != 3 {
		t.Fatalf("Git AttentionEntry lost expected metadata: %+v", *gitEntry)
	}

	// 3. RankProjectSessionsForWorkspace suppresses branch & wt.Name fallback on non-Git projects.
	wtMap := map[string]protocol.WorktreeInfo{
		"wt-folder": snap.Worktrees["proj-folder"][0],
	}
	ranked := client.RankProjectSessionsForWorkspace(
		[]protocol.Session{snap.Sessions["sess-folder"]},
		snap.PeerPresences,
		wtMap,
		"",
		"proj-folder",
		"",
		10,
		false,
	)
	if len(ranked) != 1 {
		t.Fatalf("expected 1 ranked folder session, got %d", len(ranked))
	}
	if ranked[0].Branch != "" {
		t.Fatalf("non-Git RankProjectSessionsForWorkspace leaked Branch=%q", ranked[0].Branch)
	}
	// Querying by stale branch or worktree folder name must not match via branch on non-Git.
	if byBranch := client.RankProjectSessionsForWorkspace(
		[]protocol.Session{snap.Sessions["sess-folder"]},
		snap.PeerPresences,
		wtMap,
		"",
		"proj-folder",
		"stale-branch",
		10,
		false,
	); len(byBranch) != 0 {
		t.Fatalf("expected stale-branch query to not match non-Git session, got %+v", byBranch)
	}

	// 4. GroupSessions sidebar query must not match stale SourceContext.Branch on non-Git projects.
	groups := client.GroupSessions(snap, client.SidebarGroupProjects, client.SidebarSortUpdated, "stale-branch")
	for _, g := range groups {
		for _, sid := range g.SessionIDs {
			if sid == "sess-folder" {
				t.Fatalf("non-Git session matched stale SourceContext.Branch in sidebar search")
			}
		}
	}

	// 5. CompactSnapshotForMobile strips diffs, branches, git stats & branch metadata for non-Git projects.
	compacted := client.CompactSnapshotForMobile(snap)
	if _, has := compacted.Diffs["sess-folder"]; has {
		t.Fatalf("CompactSnapshotForMobile kept sess-folder diff")
	}
	if _, has := compacted.Diffs["wt-folder"]; has {
		t.Fatalf("CompactSnapshotForMobile kept wt-folder diff")
	}
	if _, has := compacted.Diffs["wt-git"]; !has {
		t.Fatalf("CompactSnapshotForMobile unexpectedly stripped wt-git diff")
	}
	if _, has := compacted.Branches["proj-folder"]; has {
		t.Fatalf("CompactSnapshotForMobile kept proj-folder branches")
	}
	if len(compacted.Branches["proj-git"]) != 2 {
		t.Fatalf("CompactSnapshotForMobile unexpectedly stripped proj-git branches")
	}
	cs := compacted.Sessions["sess-folder"]
	if cs.Additions != 0 || cs.Deletions != 0 || (cs.SourceContext != nil && (cs.SourceContext.Branch != "" || cs.SourceContext.HeadSHA != "")) {
		t.Fatalf("CompactSnapshotForMobile leaked git/diff fields on sess-folder: %+v", cs)
	}
	cwt := compacted.Worktrees["proj-folder"][0]
	if cwt.Branch != "" || cwt.BaseBranch != "" || cwt.HeadCommit != "" || cwt.Additions != 0 || cwt.Deletions != 0 || cwt.ChangedFiles != 0 || cwt.Dirty {
		t.Fatalf("CompactSnapshotForMobile leaked git/diff fields on wt-folder: %+v", cwt)
	}
	if compacted.PeerPresences["sess-folder"].Branch != "" {
		t.Fatalf("CompactSnapshotForMobile leaked PeerPresence.Branch on sess-folder")
	}
	if len(compacted.PeerOverlaps["proj-folder"]) != 1 || len(compacted.PeerOverlaps["proj-folder"][0].Branches) != 0 {
		t.Fatalf("CompactSnapshotForMobile leaked FileOverlap.Branches on proj-folder: %+v", compacted.PeerOverlaps["proj-folder"])
	}
}
