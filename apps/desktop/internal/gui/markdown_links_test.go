package gui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestParseMarkdownFileLink(t *testing.T) {
	winRoot := `C:\Users\mysta\Documents\skein`
	posixRoot := `/Users/alice/skein`
	diffPaths := []string{
		"internal/transport/ssh.go",
		"apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt",
		"apps/mobile/shared/src/commonMain/kotlin/ui/DiffReviewPane.kt",
	}
	wtPaths := []string{
		"apps/desktop/internal/gui/app.go",
		"apps/desktop/internal/gui/timeline.go",
		"apps/other/app.go",
		"PLAN.md",
	}

	t.Run("WindowsFileURLWithLineAndWorkspaceMatch", func(t *testing.T) {
		raw := "file:///C:/Users/mysta/Documents/skein/apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt#L1618"
		got, ok := ParseMarkdownFileLink(raw, winRoot, "", diffPaths, wtPaths)
		if !ok {
			t.Fatalf("expected %q parsed as file link", raw)
		}
		if got.DecodedPath != "C:/Users/mysta/Documents/skein/apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt" {
			t.Errorf("DecodedPath = %q", got.DecodedPath)
		}
		wantRel := "apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt"
		if got.RelativePath != wantRel || got.DisplayPath != wantRel {
			t.Errorf("RelativePath=%q DisplayPath=%q, want %q", got.RelativePath, got.DisplayPath, wantRel)
		}
		if got.FileName != "ThreadTimelineScreen.kt" {
			t.Errorf("FileName = %q", got.FileName)
		}
		if got.LineStart != 1618 || got.LineEnd != 0 || got.Column != 0 {
			t.Errorf("line=%d-%d col=%d, want 1618-0 col 0", got.LineStart, got.LineEnd, got.Column)
		}
		if got.MatchedDiffIdx != 1 {
			t.Errorf("MatchedDiffIdx = %d, want 1", got.MatchedDiffIdx)
		}
		if got.LineSuffix() != ":1618" {
			t.Errorf("LineSuffix() = %q, want :1618", got.LineSuffix())
		}
		if got.CopyTarget() != wantRel+":1618" {
			t.Errorf("CopyTarget() = %q", got.CopyTarget())
		}
		if got.TooltipLabel() != wantRel+":1618" {
			t.Errorf("TooltipLabel() = %q", got.TooltipLabel())
		}
	})

	t.Run("WindowsCaseInsensitiveRootAndPercentEncodedColon", func(t *testing.T) {
		raw := "file://localhost/c%3A/users/mysta/documents/skein/apps/desktop/internal/gui/timeline.go#L2768-L2776"
		got, ok := ParseMarkdownFileLink(raw, winRoot, "", diffPaths, wtPaths)
		if !ok {
			t.Fatalf("expected %q parsed", raw)
		}
		if got.RelativePath != "apps/desktop/internal/gui/timeline.go" {
			t.Errorf("RelativePath = %q", got.RelativePath)
		}
		if got.MatchedWorktreePath != "apps/desktop/internal/gui/timeline.go" {
			t.Errorf("MatchedWorktreePath = %q", got.MatchedWorktreePath)
		}
		if got.LineStart != 2768 || got.LineEnd != 2776 {
			t.Errorf("range = %d-%d, want 2768-2776", got.LineStart, got.LineEnd)
		}
		if got.LineSuffix() != ":2768-2776" {
			t.Errorf("LineSuffix() = %q", got.LineSuffix())
		}
	})

	t.Run("POSIXFileURLAndPercentEncodedSpacesAndCJK", func(t *testing.T) {
		raw := "file:///Users/alice/skein/docs/My%20Notes/%E4%B8%AD%E6%96%87%E6%96%87%E6%A1%A3.md#L1618C5"
		got, ok := ParseMarkdownFileLink(raw, posixRoot, "", diffPaths, wtPaths)
		if !ok {
			t.Fatalf("expected %q parsed", raw)
		}
		if got.DecodedPath != "/Users/alice/skein/docs/My Notes/中文文档.md" {
			t.Errorf("DecodedPath = %q", got.DecodedPath)
		}
		if got.RelativePath != "docs/My Notes/中文文档.md" {
			t.Errorf("RelativePath = %q", got.RelativePath)
		}
		if got.LineStart != 1618 || got.Column != 5 || got.LineEnd != 0 {
			t.Errorf("line=%d-%d col=%d, want 1618 col 5", got.LineStart, got.LineEnd, got.Column)
		}
	})

	t.Run("MalformedPercentFallback", func(t *testing.T) {
		raw := "file:///Users/alice/100%done/notes%20v1.md#1618-1620"
		got, ok := ParseMarkdownFileLink(raw, "", "", nil, nil)
		if !ok {
			t.Fatalf("expected %q parsed with fallback percent decode", raw)
		}
		if got.DecodedPath != "/Users/alice/100%done/notes v1.md" {
			t.Errorf("DecodedPath = %q", got.DecodedPath)
		}
		if got.LineStart != 1618 || got.LineEnd != 1620 {
			t.Errorf("range = %d-%d, want 1618-1620", got.LineStart, got.LineEnd)
		}
	})

	t.Run("FragmentFormats", func(t *testing.T) {
		cases := []struct {
			raw       string
			wantStart int
			wantEnd   int
			wantCol   int
			wantSuf   string
		}{
			{"file:///Users/alice/a.go#L42", 42, 0, 0, ":42"},
			{"file:///Users/alice/a.go#L10-L20", 10, 20, 0, ":10-20"},
			{"file:///Users/alice/a.go#L10-20", 10, 20, 0, ":10-20"},
			{"file:///Users/alice/a.go#L10C7", 10, 0, 7, ":10"},
			{"file:///Users/alice/a.go#1618", 1618, 0, 0, ":1618"},
			{"file:///Users/alice/a.go#1618-1620", 1618, 1620, 0, ":1618-1620"},
			{"file:///Users/alice/a.go#L12-L12", 12, 12, 0, ":12"},
		}
		for _, tc := range cases {
			got, ok := ParseMarkdownFileLink(tc.raw, "", "", nil, nil)
			if !ok {
				t.Fatalf("%q: expected ok", tc.raw)
			}
			if got.LineStart != tc.wantStart || got.LineEnd != tc.wantEnd || got.Column != tc.wantCol || got.LineSuffix() != tc.wantSuf {
				t.Errorf("%q: got (%d,%d,%d,%q), want (%d,%d,%d,%q)",
					tc.raw, got.LineStart, got.LineEnd, got.Column, got.LineSuffix(),
					tc.wantStart, tc.wantEnd, tc.wantCol, tc.wantSuf)
			}
		}
	})

	t.Run("ColonSuffixAndWindowsDriveProtection", func(t *testing.T) {
		got, ok := ParseMarkdownFileLink(`C:\Users\mysta\file.go`, "", "", nil, nil)
		if !ok {
			t.Fatal("expected Windows drive path parsed")
		}
		if got.DecodedPath != "C:/Users/mysta/file.go" || got.LineStart != 0 || got.Column != 0 {
			t.Errorf("drive colon misparsed: %+v", got)
		}

		got2, ok := ParseMarkdownFileLink(`C:\Users\mysta\file.go:42:10`, "", "", nil, nil)
		if !ok {
			t.Fatal("expected Windows drive path with :line:col parsed")
		}
		if got2.DecodedPath != "C:/Users/mysta/file.go" || got2.LineStart != 42 || got2.Column != 10 {
			t.Errorf("got2 = %+v", got2)
		}

		got3, ok := ParseMarkdownFileLink("DiffReviewPane.kt:717-757", "", "", diffPaths, wtPaths)
		if !ok {
			t.Fatal("expected bare DiffReviewPane.kt:717-757 parsed")
		}
		if got3.MatchedDiffIdx != 2 {
			t.Errorf("MatchedDiffIdx = %d, want 2", got3.MatchedDiffIdx)
		}
		if got3.RelativePath != "apps/mobile/shared/src/commonMain/kotlin/ui/DiffReviewPane.kt" {
			t.Errorf("RelativePath = %q", got3.RelativePath)
		}
		if got3.LineStart != 717 || got3.LineEnd != 757 {
			t.Errorf("range = %d-%d, want 717-757", got3.LineStart, got3.LineEnd)
		}
	})

	t.Run("MatchingSuffixAndAmbiguousBasename", func(t *testing.T) {
		// Suffix match without workspace root configured.
		got, ok := ParseMarkdownFileLink("file:///srv/remote/repo/internal/transport/ssh.go#L9", "", "", diffPaths, wtPaths)
		if !ok {
			t.Fatal("expected suffix match")
		}
		if got.MatchedDiffIdx != 0 || got.RelativePath != "internal/transport/ssh.go" {
			t.Errorf("got diff=%d rel=%q, want 0 and internal/transport/ssh.go", got.MatchedDiffIdx, got.RelativePath)
		}

		// Ambiguous basename "app.go" exists in two worktree paths -> must not pick arbitrarily.
		gotAmb, ok := ParseMarkdownFileLink("app.go:10", "", "", diffPaths, wtPaths)
		if !ok {
			t.Fatal("expected app.go:10 accepted via ext+line")
		}
		if gotAmb.MatchedWorktreePath != "" {
			t.Errorf("expected ambiguous basename app.go not matched, got %q", gotAmb.MatchedWorktreePath)
		}

		// Disambiguated relative suffix matches uniquely.
		gotDisamb, ok := ParseMarkdownFileLink("gui/app.go:10", "", "", diffPaths, wtPaths)
		if !ok {
			t.Fatal("expected gui/app.go:10 accepted")
		}
		if gotDisamb.MatchedWorktreePath != "apps/desktop/internal/gui/app.go" {
			t.Errorf("MatchedWorktreePath = %q", gotDisamb.MatchedWorktreePath)
		}

		// Unrelated absolute path with same basename as diff file must NOT hijack diff match.
		gotUnrel, ok := ParseMarkdownFileLink("file:///C:/Temp/scratch/ssh.go#L4", "", "", diffPaths, wtPaths)
		if !ok {
			t.Fatal("expected file:// parsed")
		}
		if gotUnrel.MatchedDiffIdx != -1 {
			t.Errorf("unrelated /Temp/scratch/ssh.go must not match diff idx %d", gotUnrel.MatchedDiffIdx)
		}
	})

	t.Run("RelativePrefixesAndRejections", func(t *testing.T) {
		if got, ok := ParseMarkdownFileLink("./PLAN.md", "", "", diffPaths, wtPaths); !ok || got.DisplayPath != "PLAN.md" {
			t.Errorf("./PLAN.md -> ok=%v got=%+v", ok, got)
		}
		if got, ok := ParseMarkdownFileLink("../README.md", "", "", nil, nil); !ok || got.DisplayPath != "../README.md" {
			t.Errorf("../README.md -> ok=%v got=%+v", ok, got)
		}

		rejects := []string{
			"",
			"   ",
			"#L1618",
			"#section-heading",
			"http://example.com/app.go",
			"https://github.com/org/repo/blob/main/app.go#L10",
			"HTTPS://EXAMPLE.COM/docs",
			"mailto:dev@example.com",
			"skein://session/sess-1",
			"SKEIN://session/sess-1",
			"javascript:alert(1)",
			"file://",
			"file:///",
			"colors.accent",
			"v1.2.3",
		}
		for _, r := range rejects {
			if got, ok := ParseMarkdownFileLink(r, winRoot, "", diffPaths, wtPaths); ok {
				t.Errorf("expected %q rejected, got %+v", r, got)
			}
		}
	})
}

func TestResolveInlineCodeFileLink(t *testing.T) {
	winRoot := `C:\Users\mysta\Documents\skein`
	diffPaths := []string{
		"apps/mobile/shared/src/commonMain/kotlin/ui/DiffReviewPane.kt",
		"apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt",
	}
	wtPaths := []string{
		"apps/desktop/internal/gui/app.go",
		"PLAN.md",
	}

	positives := []struct {
		code string
		want string
	}{
		{"DiffReviewPane.kt:717-757", "apps/mobile/shared/src/commonMain/kotlin/ui/DiffReviewPane.kt#L717-L757"},
		{"apps/desktop/internal/gui/app.go:42", "apps/desktop/internal/gui/app.go#L42"},
		{"ThreadTimelineScreen.kt#L1618", "apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt#L1618"},
		{"apps/desktop/internal/gui/app.go", "apps/desktop/internal/gui/app.go"},
		{"@apps/desktop/internal/gui/app.go", "apps/desktop/internal/gui/app.go"},
		{"PLAN.md", "PLAN.md"},
		{"internal/vim/engine.go:12:4", "internal/vim/engine.go#L12C4"},
		{`apps\desktop\internal\gui\timeline.go:99`, "apps/desktop/internal/gui/timeline.go#L99"},
	}
	for _, tc := range positives {
		got, ok := ResolveInlineCodeFileLink(tc.code, winRoot, "", diffPaths, wtPaths)
		if !ok || got != tc.want {
			t.Errorf("ResolveInlineCodeFileLink(%q) = (%q, %v), want (%q, true)", tc.code, got, ok, tc.want)
		}
	}

	negatives := []string{
		"",
		"colors.accent",
		"v1.2.3",
		"126dp vs 156dp",
		"foo.bar",
		"@filename",
		"/cmd",
		"/review",
		"-flag",
		"--verbose",
		"skeinInsetGroupBorder",
		"https://example.com/app.go",
		"http://localhost:8080/api.json",
		"skein://session/sess-1",
		"line1\napps/desktop/internal/gui/app.go",
		"go test ./...",
		"unknown.go",
		"a/b",
	}
	for _, code := range negatives {
		if got, ok := ResolveInlineCodeFileLink(code, winRoot, "", diffPaths, wtPaths); ok {
			t.Errorf("expected inline code %q rejected, got %q", code, got)
		}
	}
}

func clickAccessLink(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleLink, label)
	if !ok {
		t.Fatalf("expected RoleLink %q in accessibility tree; texts=%v", label, tt.Texts())
	}
	b := info.Bounds
	if b.W <= 0 || b.H <= 0 {
		t.Fatalf("link %q has empty bounds %+v", label, b)
	}
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Frame()
	return info
}

func TestDesktopMarkdownLinksHeadlessInteractions(t *testing.T) {
	t.Run("ClickDiffFileLinkOpensRightPanelAndSelectsFile", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		// Add a dedicated Diff target file alongside smoke diffs so we verify index selection.
		targetRel := "apps/mobile/shared/src/commonMain/kotlin/ui/ThreadTimelineScreen.kt"
		app.diffFiles = append(app.diffFiles, protocol.DiffFileStat{Path: targetRel, Additions: 5, Deletions: 1})
		app.parsedPatches = append(app.parsedPatches, editor.DiffPatch(targetRel, targetRel, "old\n", "new\n"))
		targetIdx := len(app.diffFiles) - 1

		th := app.activeThread()
		if th == nil || len(th.Messages) == 0 {
			t.Fatal("expected active smoke thread with messages")
		}
		th.WorktreePath = `C:\Users\mysta\Documents\skein`
		th.Messages = []*timelineMessage{
			{
				ID:      901,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "Inspect [ThreadTimelineScreen.kt](file:///C:/Users/mysta/Documents/skein/" + targetRel + "#L1618) now.",
			},
		}
		app.rightPanelOpen = false
		app.rightTab = rightTabPlan
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		// Verify hover preview displays clean relative path + line instead of raw file:/// URI.
		linkInfo, ok := tt.AccessByRole(ui.RoleLink, "ThreadTimelineScreen.kt")
		if !ok {
			t.Fatalf("expected ThreadTimelineScreen.kt link; texts=%v", tt.Texts())
		}
		tt.MoveTo(ui.Point{X: linkInfo.Bounds.X + linkInfo.Bounds.W/2, Y: linkInfo.Bounds.Y + linkInfo.Bounds.H/2})
		tt.Advance(time.Second)
		if !tt.HasText(targetRel + ":1618") {
			t.Fatalf("expected clean tooltip preview %q; texts=%v", targetRel+":1618", tt.Texts())
		}

		// Click opens right panel Diff tab and selects targetIdx.
		clickAccessLink(t, tt, "ThreadTimelineScreen.kt")
		if !app.rightPanelOpen || app.rightTab != rightTabDiff {
			t.Fatalf("expected right panel Diff tab open, got open=%v tab=%d", app.rightPanelOpen, app.rightTab)
		}
		if app.activeFileIdx != targetIdx {
			t.Fatalf("expected activeFileIdx=%d, got %d", targetIdx, app.activeFileIdx)
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-diff-jump")
	})

	t.Run("ClickLocalFileNotInDiffOpensEditorAtLine", func(t *testing.T) {
		tmpDir := t.TempDir()
		localFile := filepath.Join(tmpDir, "notes.go")
		if err := os.WriteFile(localFile, []byte("package notes\n"), 0o644); err != nil {
			t.Fatalf("write temp file: %v", err)
		}

		var gotBin string
		var gotArgs []string
		var launchErr error
		app := New(Options{
			Headless:      true,
			InitialLocale: "en-US",
			EditorLauncher: func(bin string, args []string) error {
				gotBin = bin
				gotArgs = append([]string(nil), args...)
				return launchErr
			},
		})
		defer app.Close()

		th := app.activeThread()
		if th == nil {
			t.Fatal("expected active thread")
		}
		th.HostID = "host-local"
		th.HostCapsule = "local"
		th.WorktreePath = tmpDir
		app.hostMap["host-local"] = client.HostState{
			Host: protocol.HostInfo{
				ID:   "host-local",
				Name: "local",
				Mode: protocol.TransportLocal,
			},
			ActiveMode: protocol.TransportLocal,
		}

		fileURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(localFile), "/") + "#L42"
		th.Messages = []*timelineMessage{
			{
				ID:      902,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "See [notes.go](" + fileURI + ") for details.",
			},
		}
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		clickAccessLink(t, tt, "notes.go")
		if gotBin == "" {
			t.Fatal("expected editorLauncher invoked for local file not in diff")
		}
		if !slices.Contains(gotArgs, "+42") {
			t.Fatalf("expected +42 line argument in editor args %v", gotArgs)
		}
		if !slices.Contains(gotArgs, localFile) {
			t.Fatalf("expected resolved file %q in editor args %v", localFile, gotArgs)
		}

		// Verify error toast when editor launch fails.
		launchErr = errors.New("editor binary missing")
		clickAccessLink(t, tt, "notes.go")
		if !app.toastIsError || !strings.Contains(app.toastText, "editor binary missing") {
			t.Fatalf("expected editor error toast, got isError=%v text=%q", app.toastIsError, app.toastText)
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-editor-launch")
	})

	t.Run("ClickExternalWebLinkOpensViaContext", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		th := app.activeThread()
		th.Messages = []*timelineMessage{
			{
				ID:      903,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "Read [Example Docs](https://example.com/guide) carefully.",
			},
		}
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		clickAccessLink(t, tt, "Example Docs")
		if got := tt.OpenedURLs(); !slices.Equal(got, []string{"https://example.com/guide"}) {
			t.Fatalf("OpenedURLs() = %q, want [https://example.com/guide]", got)
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-external-url")
	})

	t.Run("ClickInlineCodeFileRefTriggersOnLinkViaCodeLink", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		targetRel := "apps/mobile/shared/src/commonMain/kotlin/ui/DiffReviewPane.kt"
		app.diffFiles = append(app.diffFiles, protocol.DiffFileStat{Path: targetRel, Additions: 12, Deletions: 3})
		app.parsedPatches = append(app.parsedPatches, editor.DiffPatch(targetRel, targetRel, "a\n", "b\n"))
		targetIdx := len(app.diffFiles) - 1

		th := app.activeThread()
		th.Messages = []*timelineMessage{
			{
				ID:      904,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "Check `DiffReviewPane.kt:717-757` and ignore `colors.accent`.",
			},
		}
		app.rightPanelOpen = false
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		if _, shouldNotBeLink := tt.AccessByRole(ui.RoleLink, "colors.accent"); shouldNotBeLink {
			t.Fatal("expected plain identifier colors.accent NOT converted into a link")
		}

		clickAccessLink(t, tt, "DiffReviewPane.kt:717-757")
		if !app.rightPanelOpen || app.rightTab != rightTabDiff || app.activeFileIdx != targetIdx {
			t.Fatalf("expected inline code click to jump to diff idx %d, got open=%v tab=%d idx=%d",
				targetIdx, app.rightPanelOpen, app.rightTab, app.activeFileIdx)
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-inline-code")
	})

	t.Run("RemoteHostFallbackCopiesPathAndShowsToast", func(t *testing.T) {
		editorCalled := false
		app := New(Options{
			Headless:      true,
			InitialLocale: "en-US",
			EditorLauncher: func(bin string, args []string) error {
				editorCalled = true
				return nil
			},
		})
		defer app.Close()

		th := app.activeThread()
		th.HostID = "host-remote-ssh"
		th.HostCapsule = "prod·SSH"
		th.WorktreePath = "/srv/workspace/api-srv"
		app.hostMap["host-remote-ssh"] = client.HostState{
			Host: protocol.HostInfo{
				ID:   "host-remote-ssh",
				Name: "prod",
				Mode: protocol.TransportSSH,
			},
			ActiveMode: protocol.TransportSSH,
		}
		th.Messages = []*timelineMessage{
			{
				ID:      905,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "See [remote_only.go](file:///srv/workspace/api-srv/cmd/remote_only.go#L88).",
			},
		}
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		clickAccessLink(t, tt, "remote_only.go")
		if editorCalled {
			t.Fatal("remote host file not in diff must NOT launch local editor")
		}
		wantCopy := "cmd/remote_only.go:88"
		if got := app.readClipboardText(); got != wantCopy {
			t.Fatalf("clipboard = %q, want %q", got, wantCopy)
		}
		if app.toastIsError || app.toastText != app.msgs().MarkdownLinkCopiedToast(wantCopy) {
			t.Fatalf("toast = (%v, %q), want %q", app.toastIsError, app.toastText, app.msgs().MarkdownLinkCopiedToast(wantCopy))
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-remote-copy-fallback")
	})

	t.Run("ContextMenuAndSkeinSessionLink", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		if len(app.flatThreads) < 2 {
			t.Fatal("expected at least 2 smoke threads")
		}
		origID := app.activeThread().ID
		var otherID string
		for _, item := range app.flatThreads {
			if item.ID != origID {
				otherID = item.ID
				break
			}
		}

		th := app.activeThread()
		th.Messages = []*timelineMessage{
			{
				ID:      906,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: "Open [ssh.go](internal/transport/ssh.go:21), [Go](https://go.dev), or [peer session](skein://session/" + otherID + ").",
			},
		}
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		// Right-click file link opens localized context menu with Open in Diff + Copy Path.
		fileLink, ok := tt.AccessByRole(ui.RoleLink, "ssh.go")
		if !ok {
			t.Fatal("expected ssh.go link")
		}
		tt.RightClickAt(ui.Point{X: fileLink.Bounds.X + fileLink.Bounds.W/2, Y: fileLink.Bounds.Y + fileLink.Bounds.H/2})
		tt.Frame()
		menuItems := tt.Menu()
		if !slices.Contains(menuItems, app.msgs().MarkdownLinkOpenDiff()) || !slices.Contains(menuItems, app.msgs().MarkdownLinkCopyPath()) {
			t.Fatalf("unexpected file link menu %q", menuItems)
		}
		if err := tt.ChooseMenuItem(app.msgs().MarkdownLinkCopyPath()); err != nil {
			t.Fatalf("choose Copy Path: %v", err)
		}
		if got := app.readClipboardText(); got != "internal/transport/ssh.go:21" {
			t.Fatalf("clipboard after Copy Path = %q", got)
		}

		// Right-click web link opens Open in Browser + Copy Link.
		webLink, ok := tt.AccessByRole(ui.RoleLink, "Go")
		if !ok {
			t.Fatal("expected Go web link")
		}
		tt.RightClickAt(ui.Point{X: webLink.Bounds.X + webLink.Bounds.W/2, Y: webLink.Bounds.Y + webLink.Bounds.H/2})
		tt.Frame()
		webMenu := tt.Menu()
		if !slices.Contains(webMenu, app.msgs().MarkdownLinkOpenBrowser()) || !slices.Contains(webMenu, app.msgs().MarkdownLinkCopyUrl()) {
			t.Fatalf("unexpected web link menu %q", webMenu)
		}
		tt.CloseMenu()

		// Clicking skein://session/<id> switches active thread.
		clickAccessLink(t, tt, "peer session")
		if app.activeThread() == nil || app.activeThread().ID != otherID {
			t.Fatalf("expected active thread switched to %q, got %+v", otherID, app.activeThread())
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-menu-and-session")
	})

	t.Run("ThoughtBlockMarkdownLinksAndLinkWeight", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		if app.mdOpts.Theme == nil || app.mdOpts.Theme.LinkWeight == 0 {
			t.Fatalf("expected mdOpts.Theme.LinkWeight configured, got %+v", app.mdOpts.Theme)
		}
		thoughtOpts := app.ensureThoughtMdOpts()
		if thoughtOpts.Theme == nil || thoughtOpts.Theme.LinkWeight == 0 {
			t.Fatalf("expected thoughtMdOpts.Theme.LinkWeight configured, got %+v", thoughtOpts.Theme)
		}

		th := app.activeThread()
		th.Messages = []*timelineMessage{
			{
				ID:          907,
				Role:        protocol.RoleAssistant,
				Harness:     protocol.HarnessOMP,
				Done:        true,
				ThoughtSec:  "1.2",
				ThoughtOpen: true,
				ThoughtText: "Inspecting `internal/transport/tls.go:18` before editing.",
				Content:     "Done.",
			},
		}
		app.rightPanelOpen = false
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		clickAccessLink(t, tt, "internal/transport/tls.go:18")
		if !app.rightPanelOpen || app.rightTab != rightTabDiff {
			t.Fatalf("expected thought block inline-code link to open Diff tab, got open=%v tab=%d", app.rightPanelOpen, app.rightTab)
		}
		if app.activeFileIdx < 0 || app.activeFileIdx >= len(app.diffFiles) || app.diffFiles[app.activeFileIdx].Path != "internal/transport/tls.go" {
			t.Fatalf("expected internal/transport/tls.go selected, got idx=%d files=%+v", app.activeFileIdx, app.diffFiles)
		}
		assertZeroReactiveHygiene(t, tt, "markdown-link-thought-block")
	})

	t.Run("SecurityBlocksOutsideWorkspaceAndExecutablesAndAllowsSVGAndAnchor", func(t *testing.T) {
		fakeHome := t.TempDir()
		t.Setenv("USERPROFILE", fakeHome)
		t.Setenv("HOME", fakeHome)

		wsDir := t.TempDir()
		outsideDir := t.TempDir()
		outsideDoc := filepath.Join(outsideDir, "secret.pdf")
		if err := os.WriteFile(outsideDoc, []byte("%PDF-1.4"), 0o644); err != nil {
			t.Fatalf("write outside pdf: %v", err)
		}
		wsExe := filepath.Join(wsDir, "payload.exe")
		if err := os.WriteFile(wsExe, []byte("MZ"), 0o644); err != nil {
			t.Fatalf("write payload.exe: %v", err)
		}
		wsPS1 := filepath.Join(wsDir, "deploy.ps1")
		if err := os.WriteFile(wsPS1, []byte("Write-Host hi\n"), 0o644); err != nil {
			t.Fatalf("write deploy.ps1: %v", err)
		}
		wsSVG := filepath.Join(wsDir, "diagram.svg")
		svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40"><circle cx="20" cy="20" r="16" fill="#2563eb"/></svg>`)
		if err := os.WriteFile(wsSVG, svgBytes, 0o644); err != nil {
			t.Fatalf("write diagram.svg: %v", err)
		}
		brainDir := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "conv-sec")
		if err := os.MkdirAll(brainDir, 0o755); err != nil {
			t.Fatalf("mkdir brainDir: %v", err)
		}
		brainNote := filepath.Join(brainDir, "plan.md")
		if err := os.WriteFile(brainNote, []byte("# Plan\n"), 0o644); err != nil {
			t.Fatalf("write brain plan.md: %v", err)
		}

		systemOpened := 0
		editorOpened := ""
		app := New(Options{
			Headless:      true,
			InitialLocale: "en-US",
			SystemOpenLauncher: func(path string) error {
				systemOpened++
				return nil
			},
			EditorLauncher: func(bin string, args []string) error {
				editorOpened = strings.Join(args, " ")
				return nil
			},
		})
		defer app.Close()

		if pg := app.activeProject(); pg != nil {
			pg.RootPath = wsDir
			pg.HostID = "host-local"
			pg.HostCapsule = "local"
		}
		th := app.activeThread()
		th.HostID = "host-local"
		th.HostCapsule = "local"
		th.WorktreePath = wsDir
		app.hostMap["host-local"] = client.HostState{
			Host: protocol.HostInfo{
				ID:   "host-local",
				Name: "local",
				Mode: protocol.TransportLocal,
			},
			ActiveMode: protocol.TransportLocal,
		}

		outsideURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(outsideDoc), "/")
		exeURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(wsExe), "/")
		ps1URI := "file:///" + strings.TrimPrefix(filepath.ToSlash(wsPS1), "/")
		svgURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(wsSVG), "/")
		brainURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(brainNote), "/")

		// 1. Outside-workspace file:// is blocked with toast; Copy Path remains available in menu.
		app.handleMarkdownLink(outsideURI)
		if systemOpened != 0 || editorOpened != "" {
			t.Fatalf("outside-workspace link must not launch OS app or editor (sys=%d ed=%q)", systemOpened, editorOpened)
		}
		if !app.toastIsError || !strings.Contains(app.toastText, "outside workspace") {
			t.Fatalf("expected outside-workspace error toast, got (%v, %q)", app.toastIsError, app.toastText)
		}

		// 2. Executable inside workspace (.exe) is blocked with MarkdownLinkBlockedExecutable.
		app.toastText = ""
		app.handleMarkdownLink(exeURI)
		if systemOpened != 0 || editorOpened != "" {
			t.Fatalf("executable link must not launch OS app or editor (sys=%d ed=%q)", systemOpened, editorOpened)
		}
		if !app.toastIsError || !strings.Contains(app.toastText, "executable") {
			t.Fatalf("expected blocked executable toast, got (%v, %q)", app.toastIsError, app.toastText)
		}

		// 3. Direct system-app helper blocks all dangerous script extensions (e.g. .ps1, .sh, .js, .lnk).
		for _, badExt := range []string{"run.ps1", "run.sh", "run.bat", "run.cmd", "run.js", "run.vbs", "run.lnk", "run.msi", "run.dmg", "run.app"} {
			if !isBlockedSystemOpenExecutable(badExt) {
				t.Errorf("expected isBlockedSystemOpenExecutable(%q) == true", badExt)
			}
		}
		parsedPS1, ok := app.parseMarkdownFileLinkForActiveContext(ps1URI)
		if !ok {
			t.Fatal("expected deploy.ps1 parsed")
		}
		app.toastText = ""
		app.openMarkdownLocalFileWithSystemApp(parsedPS1, wsPS1)
		if systemOpened != 0 || !app.toastIsError || !strings.Contains(app.toastText, "executable") {
			t.Fatalf("expected openMarkdownLocalFileWithSystemApp(.ps1) blocked; sys=%d toast=(%v,%q)", systemOpened, app.toastIsError, app.toastText)
		}

		// 4. Allowed agent artifact (~/.gemini/antigravity-cli/brain/...) opens in editor cleanly.
		app.handleMarkdownLink(brainURI)
		if !strings.Contains(editorOpened, "plan.md") {
			t.Fatalf("expected agent artifact plan.md opened in editor, got %q", editorOpened)
		}

		// 5. Clicking .svg link opens Skein's image preview drawer instead of $EDITOR!
		editorOpened = ""
		app.handleMarkdownLink(svgURI)
		if editorOpened != "" {
			t.Fatalf("expected .svg link to open preview drawer instead of editor, got editor=%q", editorOpened)
		}
		if !app.previewOpen || app.previewImage == nil || app.previewErr != "" {
			t.Fatalf("expected .svg preview loaded in drawer, got open=%v img=%v err=%q", app.previewOpen, app.previewImage, app.previewErr)
		}

		// 6. Clicking a #heading anchor link delegates to scrollActiveMarkdownAnchor instead of no-op.
		anchorMD := "# Top\n\nJump to [Build & Test](#build-test).\n\n## Build & Test\n\nDetails."
		th.Messages = []*timelineMessage{
			{
				ID:      909,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Done:    true,
				Content: anchorMD + "\n\nCheck [secret.pdf](" + outsideURI + ") and [deploy.ps1](" + ps1URI + ").",
			},
		}
		app.closeArtifactPreview()
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		tt.Advance(2 * time.Second)

		if !app.scrollActiveMarkdownAnchor(909, "#build-test") {
			t.Fatal("expected #build-test anchor resolved in registered timeline message 909")
		}
		clickAccessLink(t, tt, "Build & Test")
		if len(tt.OpenedURLs()) != 0 {
			t.Fatalf("#build-test anchor link must scroll in-app, not open external URLs: %q", tt.OpenedURLs())
		}

		outLink, ok := tt.AccessByRole(ui.RoleLink, "secret.pdf")
		if !ok {
			t.Fatal("expected secret.pdf link")
		}
		tt.RightClickAt(ui.Point{X: outLink.Bounds.X + outLink.Bounds.W/2, Y: outLink.Bounds.Y + outLink.Bounds.H/2})
		tt.Frame()
		outMenu := tt.Menu()
		if slices.Contains(outMenu, app.msgs().MarkdownLinkOpenSystemApp()) || slices.Contains(outMenu, app.msgs().MarkdownLinkRevealInFolder()) {
			t.Fatalf("outside-workspace menu must omit OS launch/reveal, got %q", outMenu)
		}
		if !slices.Contains(outMenu, app.msgs().MarkdownLinkCopyPath()) {
			t.Fatalf("outside-workspace menu must keep Copy Path, got %q", outMenu)
		}
		tt.CloseMenu()

		ps1Link, ok := tt.AccessByRole(ui.RoleLink, "deploy.ps1")
		if !ok {
			t.Fatal("expected deploy.ps1 link")
		}
		tt.RightClickAt(ui.Point{X: ps1Link.Bounds.X + ps1Link.Bounds.W/2, Y: ps1Link.Bounds.Y + ps1Link.Bounds.H/2})
		tt.Frame()
		ps1Menu := tt.Menu()
		if slices.Contains(ps1Menu, app.msgs().MarkdownLinkOpenSystemApp()) {
			t.Fatalf("executable .ps1 menu must omit Open with System App, got %q", ps1Menu)
		}
		if !slices.Contains(ps1Menu, app.msgs().MarkdownLinkCopyPath()) {
			t.Fatalf("executable .ps1 menu must keep Copy Path, got %q", ps1Menu)
		}
		tt.CloseMenu()
		assertZeroReactiveHygiene(t, tt, "markdown-link-security-guards")
	})
}
