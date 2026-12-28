package protocol

import (
	"path"
	"sort"
	"strings"
)

// DiffOrderMode selects how changed files are ordered in diff/files views.
type DiffOrderMode = string

const (
	DiffOrderSmart DiffOrderMode = "smart"
	DiffOrderAlpha DiffOrderMode = "alpha"
)

// DiffFileImportance classifies a changed file by review priority so production
// code surfaces ahead of docs/config and generated/test/lock noise.
type DiffFileImportance string

const (
	DiffImportanceCore       DiffFileImportance = "core"
	DiffImportanceSupporting DiffFileImportance = "supporting"
	DiffImportanceMuted      DiffFileImportance = "muted"
)

// OrderedDiffFile pairs a DiffFileStat with its original index and smart-order classification.
type OrderedDiffFile struct {
	OriginalIdx int                `json:"original_idx"`
	Stat        DiffFileStat       `json:"stat"`
	Importance  DiffFileImportance `json:"importance"`
	Reason      string             `json:"reason"`
}

var diffLockFiles = map[string]bool{
	"go.sum":            true,
	"package-lock.json": true,
	"pnpm-lock.yaml":    true,
	"yarn.lock":         true,
	"cargo.lock":        true,
	"bun.lock":          true,
	"bun.lockb":         true,
	"poetry.lock":       true,
	"composer.lock":     true,
	"gemfile.lock":      true,
}

var diffMutedDirs = map[string]string{
	"fixtures":      "fixture",
	"testdata":      "testdata",
	"mocks":         "mock",
	"__mocks__":     "mock",
	"__snapshots__": "snapshot",
}

var diffSupportingDirs = map[string]string{
	"locales": "locale",
	"docs":    "docs",
	"doc":     "docs",
	"scripts": "script",
}

var diffCoreExts = map[string]bool{
	".go":      true,
	".ts":      true,
	".tsx":     true,
	".js":      true,
	".jsx":     true,
	".mjs":     true,
	".cjs":     true,
	".rs":      true,
	".kt":      true,
	".kts":     true,
	".swift":   true,
	".py":      true,
	".sql":     true,
	".c":       true,
	".cc":      true,
	".cpp":     true,
	".cxx":     true,
	".h":       true,
	".hh":      true,
	".hpp":     true,
	".java":    true,
	".cs":      true,
	".rb":      true,
	".php":     true,
	".lua":     true,
	".luau":    true,
	".zig":     true,
	".css":     true,
	".scss":    true,
	".sass":    true,
	".less":    true,
	".html":    true,
	".vue":     true,
	".svelte":  true,
	".proto":   true,
	".graphql": true,
	".gql":     true,
}

// ClassifyDiffFile categorizes a repository-relative file path into Core,
// Supporting, or Muted importance along with a short machine-readable reason.
func ClassifyDiffFile(filePath string) (DiffFileImportance, string) {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(filePath), "\\", "/"))
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" {
		return DiffImportanceSupporting, "other"
	}

	base := path.Base(norm)
	segments := strings.Split(norm, "/")
	dirSegments := segments[:max(0, len(segments)-1)]

	// 1. Muted: lockfiles, generated artifacts, snapshots, minified assets,
	// tests, and fixture/testdata/mock directories.
	if diffLockFiles[base] {
		return DiffImportanceMuted, "lockfile"
	}
	for _, seg := range dirSegments {
		if reason, ok := diffMutedDirs[seg]; ok {
			return DiffImportanceMuted, reason
		}
	}
	if strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".min.css") {
		return DiffImportanceMuted, "minified"
	}
	if strings.HasSuffix(base, ".snap") {
		return DiffImportanceMuted, "snapshot"
	}
	if strings.HasSuffix(base, "_gen.go") ||
		strings.HasSuffix(base, ".pb.go") ||
		strings.HasSuffix(base, "_pb.go") ||
		strings.Contains(base, ".generated.") ||
		strings.Contains(base, "_generated.") {
		return DiffImportanceMuted, "generated"
	}
	if isTestFileName(base) {
		return DiffImportanceMuted, "test"
	}

	// 2. Supporting: locales, docs, scripts, build/manifest files, and data/config formats.
	for _, seg := range dirSegments {
		if reason, ok := diffSupportingDirs[seg]; ok {
			return DiffImportanceSupporting, reason
		}
	}
	if base == "makefile" || base == "dockerfile" ||
		strings.HasPrefix(base, "dockerfile.") || strings.HasSuffix(base, ".dockerfile") {
		return DiffImportanceSupporting, "build"
	}
	if base == "go.mod" || base == "package.json" || base == "tsconfig.json" || base == "cargo.toml" {
		return DiffImportanceSupporting, "manifest"
	}
	if base == ".gitignore" || base == ".editorconfig" || base == "license" || strings.HasPrefix(base, "license.") {
		return DiffImportanceSupporting, "meta"
	}

	ext := path.Ext(base)
	switch ext {
	case ".md", ".mdx", ".txt", ".rst":
		return DiffImportanceSupporting, "docs"
	case ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env":
		return DiffImportanceSupporting, "config"
	case ".sh", ".ps1", ".bat", ".cmd":
		return DiffImportanceSupporting, "script"
	}

	// 3. Core: production source files.
	if diffCoreExts[ext] {
		return DiffImportanceCore, "source"
	}

	return DiffImportanceSupporting, "other"
}

func isTestFileName(base string) bool {
	if strings.HasSuffix(base, "_test.go") {
		return true
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	ext := path.Ext(base)
	if ext != "" {
		stem := strings.TrimSuffix(base, ext)
		if strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_spec") {
			return true
		}
	}
	return false
}

func diffImportanceRank(imp DiffFileImportance) int {
	switch imp {
	case DiffImportanceCore:
		return 0
	case DiffImportanceSupporting:
		return 1
	default:
		return 2
	}
}

// OrderDiffFiles returns a newly allocated slice of OrderedDiffFile without
// mutating files. In DiffOrderAlpha mode, entries are sorted alphabetically by
// Path while preserving Importance metadata. In DiffOrderSmart (default) mode,
// Core files surface first (ordered by Additions+Deletions desc, then Path asc),
// followed by Supporting and Muted files.
func OrderDiffFiles(files []DiffFileStat, mode string) []OrderedDiffFile {
	if len(files) == 0 {
		return nil
	}
	out := make([]OrderedDiffFile, len(files))
	for i, st := range files {
		imp, reason := ClassifyDiffFile(st.Path)
		out[i] = OrderedDiffFile{
			OriginalIdx: i,
			Stat:        st,
			Importance:  imp,
			Reason:      reason,
		}
	}

	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	if normalizedMode == DiffOrderAlpha {
		sort.Slice(out, func(i, j int) bool {
			if out[i].Stat.Path != out[j].Stat.Path {
				return out[i].Stat.Path < out[j].Stat.Path
			}
			return out[i].OriginalIdx < out[j].OriginalIdx
		})
		return out
	}

	sort.Slice(out, func(i, j int) bool {
		ri := diffImportanceRank(out[i].Importance)
		rj := diffImportanceRank(out[j].Importance)
		if ri != rj {
			return ri < rj
		}
		magI := out[i].Stat.Additions + out[i].Stat.Deletions
		magJ := out[j].Stat.Additions + out[j].Stat.Deletions
		if magI != magJ {
			return magI > magJ
		}
		if out[i].Stat.Path != out[j].Stat.Path {
			return out[i].Stat.Path < out[j].Stat.Path
		}
		return out[i].OriginalIdx < out[j].OriginalIdx
	})
	return out
}

// ClassifyDiffFileForWorkspace categorizes a file path according to the workspace kind.
// Git repositories (and empty/unknown kinds) delegate verbatim to ClassifyDiffFile.
// Under WorkspaceKindFolder, office deliverables (spreadsheets, documents, decks, PDFs,
// Markdown/text prose, and chart images) surface as DiffImportanceCore with their canonical
// artifact category as reason, scripts/code/config are DiffImportanceSupporting, and temporary
// or internal/lock files (~$*, .DS_Store, Thumbs.db, .skein/*) are DiffImportanceMuted.
func ClassifyDiffFileForWorkspace(filePath string, kind WorkspaceKind) (DiffFileImportance, string) {
	if kind != WorkspaceKindFolder {
		return ClassifyDiffFile(filePath)
	}

	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(filePath), "\\", "/"))
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" {
		return DiffImportanceSupporting, "other"
	}

	base := path.Base(norm)
	segments := strings.Split(norm, "/")
	dirSegments := segments[:max(0, len(segments)-1)]

	// 1. Muted: Office lock/temp files, OS metadata, internal .skein storage, and lockfiles.
	if strings.HasPrefix(base, "~$") ||
		strings.HasPrefix(base, ".~lock.") ||
		base == ".ds_store" ||
		base == "thumbs.db" ||
		base == "desktop.ini" ||
		strings.HasSuffix(base, ".tmp") ||
		strings.HasSuffix(base, ".bak") ||
		strings.HasSuffix(base, ".swp") {
		return DiffImportanceMuted, "temp"
	}
	for _, seg := range dirSegments {
		if seg == ".skein" {
			return DiffImportanceMuted, "internal"
		}
		if reason, ok := diffMutedDirs[seg]; ok {
			return DiffImportanceMuted, reason
		}
	}
	if base == ".skein" {
		return DiffImportanceMuted, "internal"
	}
	if diffLockFiles[base] {
		return DiffImportanceMuted, "lockfile"
	}
	if strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".min.css") {
		return DiffImportanceMuted, "minified"
	}
	if strings.HasSuffix(base, ".snap") {
		return DiffImportanceMuted, "snapshot"
	}

	// 2. Core: Office deliverables (spreadsheets, docs, presentations, PDFs, prose, chart images).
	if IsOfficeDeliverableExt(norm) {
		return DiffImportanceCore, ClassifyArtifactCategory(norm)
	}

	// 3. Supporting: scripts, code, data/config files, and anything else.
	ext := path.Ext(base)
	switch ext {
	case ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd":
		return DiffImportanceSupporting, "script"
	case ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env", ".xml":
		return DiffImportanceSupporting, "config"
	}
	if diffCoreExts[ext] {
		return DiffImportanceSupporting, "code"
	}
	return DiffImportanceSupporting, "other"
}

// OrderDiffFilesForWorkspace orders changed files using workspace-kind-aware importance rules.
// Git repositories (and empty/unknown kinds) delegate verbatim to OrderDiffFiles.
func OrderDiffFilesForWorkspace(files []DiffFileStat, mode string, kind WorkspaceKind) []OrderedDiffFile {
	if kind != WorkspaceKindFolder {
		return OrderDiffFiles(files, mode)
	}
	if len(files) == 0 {
		return nil
	}

	out := make([]OrderedDiffFile, len(files))
	for i, st := range files {
		imp, reason := ClassifyDiffFileForWorkspace(st.Path, kind)
		out[i] = OrderedDiffFile{
			OriginalIdx: i,
			Stat:        st,
			Importance:  imp,
			Reason:      reason,
		}
	}

	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	if normalizedMode == DiffOrderAlpha {
		sort.Slice(out, func(i, j int) bool {
			if out[i].Stat.Path != out[j].Stat.Path {
				return out[i].Stat.Path < out[j].Stat.Path
			}
			return out[i].OriginalIdx < out[j].OriginalIdx
		})
		return out
	}

	sort.Slice(out, func(i, j int) bool {
		ri := diffImportanceRank(out[i].Importance)
		rj := diffImportanceRank(out[j].Importance)
		if ri != rj {
			return ri < rj
		}
		magI := out[i].Stat.Additions + out[i].Stat.Deletions
		magJ := out[j].Stat.Additions + out[j].Stat.Deletions
		if magI != magJ {
			return magI > magJ
		}
		hasModI := out[i].Stat.ModifiedAt != nil
		hasModJ := out[j].Stat.ModifiedAt != nil
		if hasModI != hasModJ {
			return hasModI
		}
		if hasModI && !out[i].Stat.ModifiedAt.Equal(*out[j].Stat.ModifiedAt) {
			return out[i].Stat.ModifiedAt.After(*out[j].Stat.ModifiedAt)
		}
		if out[i].Stat.SizeBytes != out[j].Stat.SizeBytes {
			return out[i].Stat.SizeBytes > out[j].Stat.SizeBytes
		}
		if out[i].Stat.Path != out[j].Stat.Path {
			return out[i].Stat.Path < out[j].Stat.Path
		}
		return out[i].OriginalIdx < out[j].OriginalIdx
	})
	return out
}
