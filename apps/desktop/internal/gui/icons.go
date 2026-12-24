package gui

import (
	"embed"
	"sync"

	"github.com/egoist/mygo"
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
	{"folder.svg", &iconFolder},
	{"folder-plus.svg", &iconFolderPlus},
	{"square-pen.svg", &iconSquarePen},
	{"settings.svg", &iconSettings},
	{"monitor-smartphone.svg", &iconMonitorSmartphone},
	{"bar-chart-3.svg", &iconBarChart3},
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
	{"moon.svg", &iconMoon},
	{"bell.svg", &iconBell},
	{"bell-off.svg", &iconBellOff},
	{"trash-2.svg", &iconTrash2},
	{"archive.svg", &iconArchive},
	{"archive-restore.svg", &iconArchiveRestore},
	{"pin.svg", &iconPin},
	{"pin-off.svg", &iconPinOff},
	{"info.svg", &iconInfo},
	{"circle-check.svg", &iconCircleCheck},
	{"triangle-alert.svg", &iconTriangleAlert},
	{"download.svg", &iconAppUpdate},
	{"x.svg", &iconX},
}

var (
	iconPanelLeft         *ui.SVG // collapse / expand sidebar
	iconPanelRight        *ui.SVG // toggle right review panel
	iconSquareTerminal    *ui.SVG // toggle bottom terminal drawer
	iconSearch            *ui.SVG // sidebar search
	iconListFilter        *ui.SVG // quick picker (Ctrl+P)
	iconFolder            *ui.SVG // directory / folder mention & autocomplete row
	iconFolderPlus        *ui.SVG // open project (Ctrl+O)
	iconSquarePen         *ui.SVG // new thread (Ctrl+N)
	iconSettings          *ui.SVG // settings
	iconMonitorSmartphone *ui.SVG // remote hosts & pairing
	iconBarChart3         *ui.SVG // local usage & spend statistics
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
	iconMoon              *ui.SVG // sleep / hibernate session
	iconBell              *ui.SVG // mark session unread / read
	iconBellOff           *ui.SVG // mute / unmute session notifications
	iconTrash2            *ui.SVG // delete session
	iconArchive           *ui.SVG // archive session / archived sessions view
	iconArchiveRestore    *ui.SVG // reactivate / unarchive session
	iconPin               *ui.SVG // pin session / pinned indicator
	iconPinOff            *ui.SVG // unpin session
	iconInfo              *ui.SVG // toast info / neutral glyph
	iconCircleCheck       *ui.SVG // toast success glyph
	iconTriangleAlert     *ui.SVG // toast warning / danger glyph
	iconAppUpdate         *ui.SVG // in-app update download & availability glyph
	iconX                 *ui.SVG // toast / compact overlay dismiss glyph

	menuIconMu    sync.Mutex
	menuIconCache = make(map[*ui.SVG]ui.MenuIcon)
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

// menuIconFor rasterizes and caches an embedded Lucide SVG as a template MenuIcon
// so native context menu items tint icons automatically (including Danger red).
func menuIconFor(svg *ui.SVG) ui.MenuIcon {
	if svg == nil {
		return nil
	}
	menuIconMu.Lock()
	defer menuIconMu.Unlock()
	if cached, ok := menuIconCache[svg]; ok {
		return cached
	}
	ic, err := mygo.NewMenuIconSVG(svg, true)
	if err != nil {
		return nil
	}
	menuIconCache[svg] = ic
	return ic
}
