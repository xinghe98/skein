package gui

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Lucide icons (ISC, see icons/LICENSE), embedded once and parsed at package
// init. Each icon owns exactly one meaning in the UI (design signoff §4.3):
// never reuse an icon for a second concept, and never reuse the Harness
// glyph namespace (◈ ◆ ◎ ✦) for anything other than harness identity.
//
//go:embed icons/*.svg
var iconFS embed.FS

// iconFiles maps every embedded SVG file to the package-level icon it backs.
// The table is the single source of truth for both init parsing and tests.
var iconFiles = []struct {
	file string
	dst  **ui.SVG
}{
	{"panel-left.svg", &iconPanelLeft},
	{"panel-right.svg", &iconPanelRight},
	{"square-terminal.svg", &iconSquareTerminal},
	{"search.svg", &iconSearch},
	{"list-filter.svg", &iconListFilter},
	{"folder-plus.svg", &iconFolderPlus},
	{"square-pen.svg", &iconSquarePen},
	{"settings.svg", &iconSettings},
	{"monitor-smartphone.svg", &iconMonitorSmartphone},
	{"folder-git-2.svg", &iconFolderGit2},
	{"git-fork.svg", &iconGitFork},
	{"git-branch.svg", &iconGitBranch},
	{"shield-check.svg", &iconShieldCheck},
	{"pencil-line.svg", &iconPencilLine},
	{"shield-off.svg", &iconShieldOff},
	{"list-checks.svg", &iconListChecks},
	{"refresh-cw.svg", &iconRefreshCw},
	{"star.svg", &iconStar},
	{"star-filled.svg", &iconStarFilled},
	{"arrow-up.svg", &iconArrowUp},
	{"wrench.svg", &iconWrench},
	{"terminal.svg", &iconTerminal},
	{"file-pen.svg", &iconFilePen},
}

var (
	iconPanelLeft         *ui.SVG // collapse / expand sidebar
	iconPanelRight        *ui.SVG // toggle right review panel
	iconSquareTerminal    *ui.SVG // toggle bottom terminal drawer
	iconSearch            *ui.SVG // sidebar search
	iconListFilter        *ui.SVG // quick picker (Ctrl+P)
	iconFolderPlus        *ui.SVG // open project (Ctrl+O)
	iconSquarePen         *ui.SVG // new thread (Ctrl+N)
	iconSettings          *ui.SVG // settings
	iconMonitorSmartphone *ui.SVG // remote hosts & pairing
	iconFolderGit2        *ui.SVG // main worktree checkout
	iconGitFork           *ui.SVG // isolated worktree
	iconGitBranch         *ui.SVG // branch not yet checked out (create-from-branch rows only)
	iconShieldCheck       *ui.SVG // access: ask before acting
	iconPencilLine        *ui.SVG // access: auto-edit
	iconShieldOff         *ui.SVG // access: full access
	iconListChecks        *ui.SVG // plan mode
	iconRefreshCw         *ui.SVG // refresh model catalog
	iconStar              *ui.SVG // not starred
	iconStarFilled        *ui.SVG // starred
	iconArrowUp           *ui.SVG // send / steer / queue prompt
	iconWrench            *ui.SVG // activity summary bar & generic tool calls
	iconTerminal          *ui.SVG // command / shell execution rows
	iconFilePen           *ui.SVG // file edit rows
)

func init() {
	for _, it := range iconFiles {
		data, err := iconFS.ReadFile("icons/" + it.file)
		if err != nil {
			panic("gui: missing embedded icon " + it.file + ": " + err.Error())
		}
		*it.dst = ui.MustParseSVG(data)
	}
}

// worktreeIcon returns the single icon owning the given worktree kind:
// folder-git-2 for the main checkout, git-fork for an isolated worktree.
func worktreeIcon(isMain bool) *ui.SVG {
	if isMain {
		return iconFolderGit2
	}
	return iconGitFork
}
