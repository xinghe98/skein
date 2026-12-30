package protocol

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// UpdateSourceKind identifies where an application update package is hosted.
type UpdateSourceKind string

const (
	// UpdateManifestSchemaVersion is the current schema version for updates/manifest.json.
	UpdateManifestSchemaVersion = 1

	UpdateTargetAndroid             = "android"
	UpdateTargetIOS                 = "ios"
	UpdateTargetDesktopWindowsAMD64 = "desktop-windows-amd64"
	UpdateTargetDesktopDarwinARM64  = "desktop-darwin-arm64"
	UpdateTargetDesktopDarwinAMD64  = "desktop-darwin-amd64"
	UpdateTargetDesktopLinuxAMD64   = "desktop-linux-amd64"

	UpdateChannelRelease = "release"

	// UpdateSourceDaemon serves release packages directly from a connected skeind host.
	UpdateSourceDaemon UpdateSourceKind = "daemon"
	// UpdateSourceExternalManifest is reserved for future external HTTPS / GitHub Releases manifests.
	UpdateSourceExternalManifest UpdateSourceKind = "external_manifest"

	DefaultUpdateChunkBytes = 512 * 1024
	MinUpdateChunkBytes     = 16 * 1024
	MaxUpdateChunkBytes     = 1024 * 1024
	MaxUpdatePackageBytes   = 512 * 1024 * 1024

	UpdateDownloadPhaseIdle        = "idle"
	UpdateDownloadPhaseDownloading = "downloading"
	UpdateDownloadPhaseVerifying   = "verifying"
	UpdateDownloadPhaseReady       = "ready"
	UpdateDownloadPhaseCancelled   = "cancelled"
	UpdateDownloadPhaseFailed      = "failed"
)

// AppUpdateRelease describes a single installable client build hosted by skeind
// or an external manifest provider.
type AppUpdateRelease struct {
	Target            string           `json:"target"`
	Channel           string           `json:"channel,omitempty"`
	ReleaseID         string           `json:"release_id"`
	VersionName       string           `json:"version_name"`
	VersionCode       int64            `json:"version_code"`
	MinAndroidSDK     int              `json:"min_android_sdk,omitempty"`
	FileName          string           `json:"file_name,omitempty"`
	SizeBytes         int64            `json:"size_bytes"`
	SHA256            string           `json:"sha256,omitempty"`
	SigningCertSHA256 string           `json:"signing_cert_sha256,omitempty"`
	GitCommit         string           `json:"git_commit,omitempty"`
	BuiltAt           time.Time        `json:"built_at,omitempty"`
	Notes             string           `json:"notes,omitempty"`
	Source            UpdateSourceKind `json:"source,omitempty"`
	ExternalURL       string           `json:"external_url,omitempty"`
}

// AppUpdateManifest is the on-disk JSON manifest stored inside skeind's updates directory.
type AppUpdateManifest struct {
	SchemaVersion int                         `json:"schema_version"`
	UpdatedAt     time.Time                   `json:"updated_at"`
	Releases      map[string]AppUpdateRelease `json:"releases"`
}

// AppUpdateCheckParams queries available client updates hosted by a daemon.
type AppUpdateCheckParams struct {
	Target             string `json:"target,omitempty"`
	Channel            string `json:"channel,omitempty"`
	CurrentVersionCode int64  `json:"current_version_code,omitempty"`
	CurrentVersionName string `json:"current_version_name,omitempty"`
}

// AppUpdateCheckResult returns update availability for the requested target and/or
// the complete list of valid packages hosted by the daemon.
type AppUpdateCheckResult struct {
	HostID     string             `json:"host_id"`
	HostName   string             `json:"host_name,omitempty"`
	Source     UpdateSourceKind   `json:"source"`
	Available  bool               `json:"available"`
	Release    *AppUpdateRelease  `json:"release,omitempty"`
	Releases   []AppUpdateRelease `json:"releases,omitempty"`
	UpdatesDir string             `json:"updates_dir,omitempty"`
	UpdatesURL string             `json:"updates_url,omitempty"`
	CheckedAt  time.Time          `json:"checked_at"`
}

// AppUpdateChunkParams fetches one bounded binary chunk of a hosted update artifact.
type AppUpdateChunkParams struct {
	Target    string `json:"target"`
	ReleaseID string `json:"release_id"`
	Offset    int64  `json:"offset"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
}

// AppUpdateChunkResult returns one base64-encoded chunk of the update package.
type AppUpdateChunkResult struct {
	Target     string `json:"target"`
	ReleaseID  string `json:"release_id"`
	Offset     int64  `json:"offset"`
	TotalBytes int64  `json:"total_bytes"`
	DataBase64 string `json:"data_base64"`
	EOF        bool   `json:"eof"`
	SHA256     string `json:"sha256,omitempty"`
}

// AppUpdateAvailablePayload is broadcast via NotifyAppUpdateAvailable whenever
// skeind detects a newly published or refreshed update manifest.
type AppUpdateAvailablePayload struct {
	HostID     string             `json:"host_id"`
	HostName   string             `json:"host_name,omitempty"`
	Source     UpdateSourceKind   `json:"source"`
	Releases   []AppUpdateRelease `json:"releases"`
	UpdatesDir string             `json:"updates_dir,omitempty"`
	UpdatesURL string             `json:"updates_url,omitempty"`
	UpdatedAt  time.Time          `json:"updated_at"`
}

// AppUpdateDownloadState snapshots the client-side streaming download & SHA-256 verification status.
type AppUpdateDownloadState struct {
	HostID          string    `json:"host_id,omitempty"`
	Target          string    `json:"target,omitempty"`
	ReleaseID       string    `json:"release_id,omitempty"`
	VersionName     string    `json:"version_name,omitempty"`
	VersionCode     int64     `json:"version_code,omitempty"`
	Phase           string    `json:"phase"`
	DownloadedBytes int64     `json:"downloaded_bytes"`
	TotalBytes      int64     `json:"total_bytes"`
	LocalPath       string    `json:"local_path,omitempty"`
	SHA256          string    `json:"sha256,omitempty"`
	ErrorCode       string    `json:"error_code,omitempty"`
	ErrorMessage    string    `json:"error_message,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

// NormalizeUpdateTarget trims and lowercases an update target identifier (e.g. "android").
func NormalizeUpdateTarget(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// DesktopUpdateTarget returns the canonical desktop self-update target identifier
// for the given (GOOS, GOARCH) pair (e.g. "desktop-windows-amd64"), or "" if
// either segment is empty or unsupported.
func DesktopUpdateTarget(goos, goarch string) string {
	osPart := strings.ToLower(strings.TrimSpace(goos))
	archPart := strings.ToLower(strings.TrimSpace(goarch))
	switch osPart + "/" + archPart {
	case "windows/amd64":
		return UpdateTargetDesktopWindowsAMD64
	case "darwin/arm64":
		return UpdateTargetDesktopDarwinARM64
	case "darwin/amd64":
		return UpdateTargetDesktopDarwinAMD64
	case "linux/amd64":
		return UpdateTargetDesktopLinuxAMD64
	default:
		if osPart == "" || archPart == "" {
			return ""
		}
		return "desktop-" + osPart + "-" + archPart
	}
}

// CurrentDesktopUpdateTarget returns the canonical desktop update target for the
// current runtime platform.
func CurrentDesktopUpdateTarget() string {
	return DesktopUpdateTarget(runtime.GOOS, runtime.GOARCH)
}

// IsDesktopUpdateTarget reports whether target names a desktop client release.
func IsDesktopUpdateTarget(target string) bool {
	return strings.HasPrefix(NormalizeUpdateTarget(target), "desktop-")
}

// IsCanonicalUpdateTarget reports whether target is a direct in-app update target
// (android, ios, or desktop-*), excluding web-portal-only installer targets such as
// windows-setup-amd64 or macos-dmg-arm64.
func IsCanonicalUpdateTarget(target string) bool {
	norm := NormalizeUpdateTarget(target)
	if norm == UpdateTargetAndroid || norm == UpdateTargetIOS {
		return true
	}
	return IsDesktopUpdateTarget(norm)
}

// NormalizeUpdatesURL validates and normalizes an optional self-hosted LAN/HTTPS
// OTA update source URL (e.g. "http://192.168.31.9:8091" or
// "http://192.168.31.9:8091/version.json"). An empty string is valid and disables
// remote OTA polling.
func NormalizeUpdatesURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return "", errors.New("updates_url must not contain control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid updates_url %q: %w", trimmed, err)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("updates_url scheme %q must be http or https", parsed.Scheme)
	}
	if strings.TrimSpace(parsed.Hostname()) == "" {
		return "", errors.New("updates_url must include a host")
	}
	if parsed.User != nil {
		return "", errors.New("updates_url must not embed credentials")
	}
	if parsed.Fragment != "" {
		return "", errors.New("updates_url must not contain a URL fragment")
	}
	parsed.Scheme = scheme
	if !strings.HasSuffix(strings.ToLower(parsed.Path), ".json") {
		parsed.Path = strings.TrimRight(parsed.Path, "/")
	}
	return parsed.String(), nil
}

// CompareUpdateSemver compares two semver strings (major.minor.patch), returning
// 1 if a > b, -1 if a < b, and 0 if equal.
func CompareUpdateSemver(a, b string) int {
	return compareSemverStrings(a, b)
}

// NormalizeSHA256Hex strips an optional "sha256:" prefix and colon separators,
// returning a canonical 64-char lowercase hexadecimal digest if valid.
func NormalizeSHA256Hex(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) >= 7 && strings.EqualFold(s[:7], "sha256:") {
		s = s[7:]
	}
	var b strings.Builder
	b.Grow(64)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == ':' || ch == ' ' || ch == '-' {
			continue
		}
		if ch >= 'A' && ch <= 'F' {
			ch = ch - 'A' + 'a'
		}
		if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') {
			b.WriteByte(ch)
			continue
		}
		return "", false
	}
	out := b.String()
	if len(out) != 64 {
		return "", false
	}
	return out, true
}

// SanitizeUpdateFileName validates that raw is a safe single-segment filename
// with no path separators, parent traversal, or control characters.
func SanitizeUpdateFileName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || name == "." || name == ".." {
		return "", false
	}
	if strings.HasPrefix(name, ".") {
		return "", false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", false
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if ch < 0x20 || ch == 0x7f || strings.ContainsRune(`<>:"|?*`, rune(ch)) {
			return "", false
		}
	}
	return name, true
}

// ClampUpdateChunkSize clamps requested chunk sizes to [MinUpdateChunkBytes, MaxUpdateChunkBytes].
func ClampUpdateChunkSize(maxBytes int) int {
	if maxBytes <= 0 {
		return DefaultUpdateChunkBytes
	}
	if maxBytes < MinUpdateChunkBytes {
		return MinUpdateChunkBytes
	}
	if maxBytes > MaxUpdateChunkBytes {
		return MaxUpdateChunkBytes
	}
	return maxBytes
}

// ValidateAppUpdateRelease verifies required metadata invariants for a release entry.
func ValidateAppUpdateRelease(rel AppUpdateRelease) error {
	if NormalizeUpdateTarget(rel.Target) == "" {
		return errors.New("update release target must not be empty")
	}
	if strings.TrimSpace(rel.ReleaseID) == "" {
		return errors.New("update release_id must not be empty")
	}
	if strings.TrimSpace(rel.VersionName) == "" {
		return errors.New("update version_name must not be empty")
	}
	if rel.VersionCode < 0 {
		return errors.New("update version_code must be non-negative")
	}
	if strings.TrimSpace(rel.ExternalURL) == "" {
		if _, ok := SanitizeUpdateFileName(rel.FileName); !ok {
			return fmt.Errorf("update file_name %q is invalid", rel.FileName)
		}
		if rel.SizeBytes <= 0 || rel.SizeBytes > MaxUpdatePackageBytes {
			return fmt.Errorf("update size_bytes %d out of bounds", rel.SizeBytes)
		}
		if _, ok := NormalizeSHA256Hex(rel.SHA256); !ok {
			return errors.New("update sha256 must be a valid 64-hex digest")
		}
	}
	if strings.TrimSpace(rel.SigningCertSHA256) != "" {
		if _, ok := NormalizeSHA256Hex(rel.SigningCertSHA256); !ok {
			return errors.New("update signing_cert_sha256 must be a valid 64-hex digest")
		}
	}
	return nil
}

// IsNewerAppUpdate reports whether release is strictly newer than the installed
// (currentVersionCode, currentVersionName) pair.
func IsNewerAppUpdate(currentVersionCode int64, currentVersionName string, release AppUpdateRelease) bool {
	if strings.TrimSpace(release.ReleaseID) == "" {
		return false
	}
	if release.VersionCode > 0 && currentVersionCode > 0 {
		return release.VersionCode > currentVersionCode
	}
	return compareSemverStrings(release.VersionName, currentVersionName) > 0
}

func compareSemverStrings(a, b string) int {
	pa := parseSemverTuple(a)
	pb := parseSemverTuple(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func parseSemverTuple(raw string) [3]int {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexAny(s, "+-"); idx >= 0 {
		s = s[:idx]
	}
	var out [3]int
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err == nil && n > 0 {
			out[i] = n
		}
	}
	return out
}
