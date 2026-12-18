package protocol

import "time"

// HarnessKind identifies one of the supported agent harnesses or the PTY escape hatch.
type HarnessKind string

const (
	HarnessOpenCode    HarnessKind = "opencode"
	HarnessAntigravity HarnessKind = "agy"
	HarnessCodex       HarnessKind = "codex"
	HarnessOMP         HarnessKind = "omp"
	HarnessDroid       HarnessKind = "droid"
	HarnessPTY         HarnessKind = "pty"
)

// Valid reports whether k is a canonical registered HarnessKind.
func (k HarnessKind) Valid() bool {
	harnessRegMu.RLock()
	_, ok := harnessReg[k]
	harnessRegMu.RUnlock()
	return ok
}

// Capabilities describes what runtime operations a harness/session supports.
// UI components MUST render controls strictly according to Capabilities rather
// than branching on HarnessKind strings.
type Capabilities struct {
	CanSteer            bool `json:"can_steer"`
	CanResume           bool `json:"can_resume"`
	SupportsThinking    bool `json:"supports_thinking"`
	SupportsApprovals   bool `json:"supports_approvals"`
	SupportsModelSwitch bool `json:"supports_model_switch"`
	SupportsCancel      bool `json:"supports_cancel"`
}

// ModelInfo describes a selectable model exposed by a harness.
type ModelInfo struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	Provider        string   `json:"provider,omitempty"`
	ReasoningEffort string   `json:"reasoning_effort,omitempty"`
	Efforts         []string `json:"efforts,omitempty"`
	Default         bool     `json:"default,omitempty"`
	ContextWindow   int64    `json:"context_window,omitempty"`
}

// HarnessInfo reports local availability and capabilities for a harness driver.
type HarnessInfo struct {
	Kind                 HarnessKind  `json:"kind"`
	DisplayName          string       `json:"display_name"`
	ShortLabel           string       `json:"short_label,omitempty"`
	Brand                BrandID      `json:"brand,omitempty"`
	Order                int          `json:"order,omitempty"`
	Available            bool         `json:"available"`
	Version              string       `json:"version,omitempty"`
	BinaryPath           string       `json:"binary_path,omitempty"`
	Capabilities         Capabilities `json:"capabilities"`
	SupportsQuotas       bool         `json:"supports_quotas,omitempty"`
	SupportsUpgrade      bool         `json:"supports_upgrade,omitempty"`
	SupportsUpgradeCheck bool         `json:"supports_upgrade_check,omitempty"`
	Models               []ModelInfo  `json:"models,omitempty"`
	CatalogStatus        string       `json:"catalog_status,omitempty"` // "ready" | "loading" | "stale" | "auth_required" | "error"
	CatalogError         string       `json:"catalog_error,omitempty"`
	ModelsFetchedAt      *time.Time   `json:"models_fetched_at,omitempty"`
}
