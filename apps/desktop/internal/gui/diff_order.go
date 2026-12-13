package gui

import (
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// DiffOrderMode selects how changed files are ordered in the right-panel Files tab.
type DiffOrderMode = protocol.DiffOrderMode

const (
	DiffOrderSmart DiffOrderMode = protocol.DiffOrderSmart
	DiffOrderAlpha DiffOrderMode = protocol.DiffOrderAlpha
)

// DiffFileImportance classifies a changed file by review priority so production
// code surfaces ahead of docs/config and generated/test/lock noise.
type DiffFileImportance = protocol.DiffFileImportance

const (
	DiffImportanceCore       DiffFileImportance = protocol.DiffImportanceCore
	DiffImportanceSupporting DiffFileImportance = protocol.DiffImportanceSupporting
	DiffImportanceMuted      DiffFileImportance = protocol.DiffImportanceMuted
)

// OrderedDiffFile pairs a DiffFileStat with its original index and smart-order classification.
type OrderedDiffFile = protocol.OrderedDiffFile

// ClassifyDiffFile categorizes a repository-relative file path into Core,
// Supporting, or Muted importance along with a short machine-readable reason.
func ClassifyDiffFile(filePath string) (DiffFileImportance, string) {
	return protocol.ClassifyDiffFile(filePath)
}

// OrderDiffFiles returns a newly allocated slice of OrderedDiffFile without
// mutating files. In DiffOrderAlpha mode, entries are sorted alphabetically by
// Path while preserving Importance metadata. In DiffOrderSmart (default) mode,
// Core files surface first (ordered by Additions+Deletions desc, then Path asc),
// followed by Supporting and Muted files.
func OrderDiffFiles(files []protocol.DiffFileStat, mode string) []OrderedDiffFile {
	return protocol.OrderDiffFiles(files, mode)
}

// OrderDiffFilesForWorkspace orders changed files using workspace-kind-aware importance rules
// shared identically across desktop and mobile clients.
func OrderDiffFilesForWorkspace(files []protocol.DiffFileStat, mode string, kind protocol.WorkspaceKind) []OrderedDiffFile {
	return client.OrderDiffFilesForWorkspace(files, mode, kind)
}
