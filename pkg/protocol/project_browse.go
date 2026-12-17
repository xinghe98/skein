package protocol

// Canonical quick-navigation root kinds returned by project.browse_dirs.
const (
	ProjectBrowseRootHome     = "home"
	ProjectBrowseRootShortcut = "shortcut"
	ProjectBrowseRootDrive    = "drive"
	ProjectBrowseRootSystem   = "root"
)

// BrowseProjectDirsParams configures a single-level directory listing on the daemon host
// so clients can interactively browse and choose a folder or Git repository to open via
// project.open.
type BrowseProjectDirsParams struct {
	Path          string `json:"path,omitempty"`
	IncludeHidden bool   `json:"include_hidden,omitempty"`
	Query         string `json:"query,omitempty"`
	Limit         int    `json:"limit,omitempty"`
}

// ProjectBrowseRoot represents a quick-navigation directory root on the daemon host
// (for example Home, Desktop, Documents, "/" on Unix, or drive roots such as "C:\\" on Windows).
type ProjectBrowseRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind,omitempty"`
}

// ProjectDirEntry describes one direct subdirectory entry returned by project.browse_dirs.
type ProjectDirEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	IsGit    bool   `json:"is_git,omitempty"`
	IsHidden bool   `json:"is_hidden,omitempty"`
}

// BrowseProjectDirsResult returns the resolved directory metadata, quick-navigation roots,
// and sorted direct subdirectories for project.browse_dirs.
type BrowseProjectDirsResult struct {
	Path       string              `json:"path"`
	ParentPath string              `json:"parent_path,omitempty"`
	PathSep    string              `json:"path_sep"`
	HomePath   string              `json:"home_path,omitempty"`
	Roots      []ProjectBrowseRoot `json:"roots"`
	Entries    []ProjectDirEntry   `json:"entries"`
	Truncated  bool                `json:"truncated,omitempty"`
}
