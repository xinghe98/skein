package protocol

import (
	"regexp"
	"strings"
	"time"
)

// Canonical harness upgrade lifecycle phases shared by skeind, internal/client,
// Desktop MyGo UI, and Mobile KMP UI.
const (
	HarnessUpgradePhaseIdle        = "idle"
	HarnessUpgradePhaseChecking    = "checking"
	HarnessUpgradePhaseUpgrading   = "upgrading"
	HarnessUpgradePhaseSucceeded   = "succeeded"
	HarnessUpgradePhaseUpToDate    = "up_to_date"
	HarnessUpgradePhaseFailed      = "failed"
	HarnessUpgradePhaseCancelled   = "cancelled"
	HarnessUpgradePhaseUnsupported = "unsupported"
)

// Canonical harness update check result statuses.
const (
	HarnessUpdateCheckUnknown     = "unknown"
	HarnessUpdateCheckAvailable   = "update_available"
	HarnessUpdateCheckUpToDate    = "up_to_date"
	HarnessUpdateCheckUnsupported = "unsupported"
	HarnessUpdateCheckError       = "error"
)

// HarnessUpgradeOutputMaxBytes bounds the UTF-8 log tail carried in RPC responses
// and host-level push notifications so snapshots stay compact on mobile & desktop.
const HarnessUpgradeOutputMaxBytes = 16 * 1024

// HarnessUpgradeState captures the current check/upgrade lifecycle, resolved command
// preview, version delta, and bounded output tail for a single structured harness.
type HarnessUpgradeState struct {
	Kind            HarnessKind `json:"kind"`
	Phase           string      `json:"phase"`
	CheckStatus     string      `json:"check_status,omitempty"`
	SupportsCheck   bool        `json:"supports_check"`
	SupportsUpgrade bool        `json:"supports_upgrade"`
	Method          string      `json:"method,omitempty"`
	CommandPreview  string      `json:"command_preview,omitempty"`
	CurrentVersion  string      `json:"current_version,omitempty"`
	LatestVersion   string      `json:"latest_version,omitempty"`
	PreviousVersion string      `json:"previous_version,omitempty"`
	ActiveSessions  int         `json:"active_sessions,omitempty"`
	OutputTail      string      `json:"output_tail,omitempty"`
	ErrorCode       string      `json:"error_code,omitempty"`
	ErrorMessage    string      `json:"error_message,omitempty"`
	CheckedAt       *time.Time  `json:"checked_at,omitempty"`
	StartedAt       *time.Time  `json:"started_at,omitempty"`
	FinishedAt      *time.Time  `json:"finished_at,omitempty"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// HarnessUpgradeStatusParams requests current upgrade states for all harnesses on a host.
type HarnessUpgradeStatusParams struct {
	Harness HarnessKind `json:"harness,omitempty"`
}

// HarnessCheckUpdatesParams checks for newer versions of one harness or all structured harnesses.
type HarnessCheckUpdatesParams struct {
	Harness HarnessKind `json:"harness,omitempty"`
	Force   bool        `json:"force,omitempty"`
}

// HarnessUpgradeParams triggers upgrading one harness or all upgradable harnesses (when Harness is empty).
type HarnessUpgradeParams struct {
	Harness HarnessKind `json:"harness,omitempty"`
	Force   bool        `json:"force,omitempty"`
}

// HarnessCancelUpgradeParams cancels an in-flight upgrade for one harness or all active upgrades.
type HarnessCancelUpgradeParams struct {
	Harness HarnessKind `json:"harness,omitempty"`
}

// HarnessUpgradeResult is returned by harness.upgrade_status, harness.check_updates,
// harness.upgrade, and harness.cancel_upgrade.
type HarnessUpgradeResult struct {
	HostID    string                `json:"host_id"`
	States    []HarnessUpgradeState `json:"states"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// HarnessUpgradeUpdatedPayload is broadcast via NotifyHarnessUpgradeUpdated whenever
// a harness check/upgrade transitions phase or streams new bounded output.
type HarnessUpgradeUpdatedPayload struct {
	HostID    string                `json:"host_id"`
	States    []HarnessUpgradeState `json:"states"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// CanonicalStructuredHarnesses returns all registered structured harnesses in stable UI order.
func CanonicalStructuredHarnesses() []HarnessKind {
	descs := StructuredHarnessDescriptors()
	out := make([]HarnessKind, 0, len(descs))
	for _, d := range descs {
		out = append(out, d.Kind)
	}
	return out
}

// IsHarnessUpgradeActive reports whether phase denotes an in-flight check or upgrade.
func IsHarnessUpgradeActive(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case HarnessUpgradePhaseChecking, HarnessUpgradePhaseUpgrading:
		return true
	default:
		return false
	}
}

// CountHarnessUpdatesAvailable counts how many harness states currently report an available update.
func CountHarnessUpdatesAvailable(states []HarnessUpgradeState) int {
	n := 0
	for _, st := range states {
		if st.CheckStatus == HarnessUpdateCheckAvailable {
			n++
		}
	}
	return n
}

var harnessSemverExtractRe = regexp.MustCompile(`\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?`)

// NormalizeHarnessVersion extracts a clean semver token from harness version output
// (e.g. "omp/19.1.1" -> "19.1.1", "codex-cli 0.172.0" -> "0.172.0", "v1.19.6" -> "1.19.6").
func NormalizeHarnessVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if match := harnessSemverExtractRe.FindString(trimmed); match != "" {
		return match
	}
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	return strings.TrimSpace(trimmed)
}

// CompareHarnessVersions compares two harness version strings, returning 1 if a > b,
// -1 if a < b, and 0 if equal (or when either string cannot be parsed into a version).
func CompareHarnessVersions(a, b string) int {
	na := NormalizeHarnessVersion(a)
	nb := NormalizeHarnessVersion(b)
	if na == "" || nb == "" {
		return 0
	}
	return compareSemverStrings(na, nb)
}

var ansiEscapeRe = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

// StripANSIEscapes removes ANSI/VT control sequences and normalizes CRLF/CR progress redraws
// into readable lines for desktop and mobile log viewers.
func StripANSIEscapes(raw string) string {
	if raw == "" {
		return ""
	}
	cleaned := ansiEscapeRe.ReplaceAllString(raw, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	// Collapse carriage-return spinner overwrites on the same line by keeping the final segment.
	if strings.ContainsRune(cleaned, '\r') {
		lines := strings.Split(cleaned, "\n")
		for i, line := range lines {
			if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
				lines[i] = line[idx+1:]
			}
		}
		cleaned = strings.Join(lines, "\n")
	}
	return cleaned
}
