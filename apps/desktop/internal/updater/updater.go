// Package updater implements safe desktop self-update target detection,
// archive verification and extraction, atomic binary swapping with rollback,
// leftover backup cleanup, and graceful local skeind shutdown before relaunch.
//
// Invariant: Zero dependency on github.com/egoist/mygo or any GUI toolkit;
// compiles cleanly with CGO_ENABLED=0 across Windows, macOS, and Linux.
package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// BlockedReasonDevBuild indicates the running binary is a development/test build
	// (go run, repo build/debug, or go test binary).
	BlockedReasonDevBuild = "dev_build"
	// BlockedReasonNotWritable indicates the install directory (or companion daemon
	// directory) cannot be written by the current user.
	BlockedReasonNotWritable = "not_writable"
	// BlockedReasonUnresolvedExe indicates the running executable path could not be resolved.
	BlockedReasonUnresolvedExe = "unresolved_exe"

	// MaxArchiveBytes caps compressed update archive size (512 MiB).
	MaxArchiveBytes int64 = protocol.MaxUpdatePackageBytes
	// MaxExtractedBytes caps total uncompressed extracted bytes (512 MiB).
	MaxExtractedBytes int64 = 512 * 1024 * 1024

	maxArchiveEntries         = 1024
	tarStreamOverheadBytes    = 4 * 1024 * 1024
	daemonShutdownWaitTimeout = 2500 * time.Millisecond
	daemonShutdownPollEvery   = 80 * time.Millisecond
	daemonHTTPTimeout         = 1 * time.Second

	// Optional flat top-level macOS .app bundle metadata entries included in signed
	// darwin self-update archives so OTA updates preserve sealed bundle signatures
	// while remaining backwards-compatible with older clients that ignore unknown
	// top-level archive entries.
	bundleMetaInfoPlist     = "Info.plist"
	bundleMetaAppIcon       = "AppIcon.icns"
	bundleMetaCodeResources = "CodeResources"
)

// Test seams for deterministic fault injection without modifying external state.
var (
	maxArchiveBytes               = MaxArchiveBytes
	maxExtractedBytes             = MaxExtractedBytes
	renameFileFn                  = os.Rename
	terminateLocalDaemonProcessFn = terminateLocalDaemonProcess
	backupSeqCounter              atomic.Uint64
)

var loopbackControlHTTPClient = &http.Client{
	Timeout: daemonHTTPTimeout,
	Transport: &http.Transport{
		Proxy: nil,
	},
}

// InstallTarget describes the detected desktop installation layout and whether
// in-place self-update is permitted.
type InstallTarget struct {
	AppPath       string // Full path to running skein binary (e.g. .../skein.exe or .../skein.app/Contents/MacOS/skein)
	InstallDir    string // Directory containing AppPath
	DaemonPath    string // Target path for companion skeind binary (sibling skeind/skeind.exe, or .../Contents/Resources/skeind when inside macOS .app bundle)
	AppBundlePath string // Non-empty only when running inside a macOS *.app bundle (e.g. /Applications/skein.app)
	IsDevBuild    bool
	Writable      bool
	BlockedReason string // Empty when self-update is allowed; otherwise machine-friendly code: "dev_build" | "not_writable" | "unresolved_exe"
}

// CanSelfUpdate reports whether in-place self-update is allowed for this target.
func (t InstallTarget) CanSelfUpdate() bool {
	return !t.IsDevBuild && t.Writable && t.BlockedReason == "" && strings.TrimSpace(t.AppPath) != ""
}

// ApplyResult summarizes binaries and optional macOS bundle metadata replaced by
// ApplyArchive and any backup paths still present on disk (e.g., a locked running
// .exe on Windows awaiting next-launch cleanup).
type ApplyResult struct {
	AppReplaced            bool
	DaemonReplaced         bool
	BundleMetadataReplaced bool
	AppPath                string
	DaemonPath             string
	BackupPaths            []string
}

// ResolveInstallTarget resolves the current running executable via os.Executable
// and determines its InstallTarget and self-update eligibility.
func ResolveInstallTarget() (InstallTarget, error) {
	exePath, err := os.Executable()
	if err != nil {
		return InstallTarget{BlockedReason: BlockedReasonUnresolvedExe}, fmt.Errorf("updater: resolve executable: %w", err)
	}
	if strings.TrimSpace(exePath) == "" {
		return InstallTarget{BlockedReason: BlockedReasonUnresolvedExe}, errors.New("updater: resolved executable path is empty")
	}
	return ResolveInstallTargetForExe(exePath, runtime.GOOS, os.LookupEnv)
}

// ResolveInstallTargetForExe inspects exePath for the given target OS and environment
// lookup function, detecting symlinks, dev/test builds, macOS .app bundles, companion
// skeind placement, and directory writability.
func ResolveInstallTargetForExe(exePath, goos string, lookupEnv func(string) (string, bool)) (InstallTarget, error) {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return InstallTarget{BlockedReason: BlockedReasonUnresolvedExe}, errors.New("updater: executable path is empty")
	}
	if strings.TrimSpace(goos) == "" {
		goos = runtime.GOOS
	}
	if lookupEnv == nil {
		lookupEnv = func(string) (string, bool) { return "", false }
	}

	resolved := trimmed
	if eval, err := filepath.EvalSymlinks(trimmed); err == nil && strings.TrimSpace(eval) != "" {
		resolved = eval
	}
	appPath := filepath.Clean(resolved)
	if strings.EqualFold(goos, runtime.GOOS) && !filepath.IsAbs(appPath) && !strings.HasPrefix(appPath, "/") {
		if abs, err := filepath.Abs(appPath); err == nil {
			appPath = filepath.Clean(abs)
		}
	}

	installDir := filepath.Dir(appPath)
	daemonBinName := "skeind"
	if strings.EqualFold(goos, "windows") {
		daemonBinName = "skeind.exe"
	}

	target := InstallTarget{
		AppPath:    appPath,
		InstallDir: installDir,
		DaemonPath: filepath.Join(installDir, daemonBinName),
	}

	if strings.EqualFold(goos, "darwin") {
		if bundlePath := detectMacOSAppBundle(appPath); bundlePath != "" {
			target.AppBundlePath = bundlePath
			resourcesDir := filepath.Join(bundlePath, "Contents", "Resources")
			resourcesDaemon := filepath.Join(resourcesDir, daemonBinName)
			siblingDaemon := filepath.Join(installDir, daemonBinName)
			if !fileExists(siblingDaemon) && (dirExists(resourcesDir) || fileExists(resourcesDaemon)) {
				target.DaemonPath = resourcesDaemon
			}
		}
	}

	allowDev := false
	if rawAllow, ok := lookupEnv("SKEIN_ALLOW_DEV_SELF_UPDATE"); ok {
		norm := strings.ToLower(strings.TrimSpace(rawAllow))
		allowDev = norm == "1" || norm == "true"
	}
	if !allowDev && isDevBuildPath(appPath, installDir, goos) {
		target.IsDevBuild = true
		target.BlockedReason = BlockedReasonDevBuild
	}

	insideAppBundle := strings.TrimSpace(target.AppBundlePath) != ""
	writable := checkInstallDirWritable(installDir, insideAppBundle)
	daemonDir := filepath.Dir(target.DaemonPath)
	if writable && !sameCleanDir(installDir, daemonDir, goos) {
		writable = checkInstallDirWritable(daemonDir, insideAppBundle)
	}
	target.Writable = writable
	if !writable && target.BlockedReason == "" {
		target.BlockedReason = BlockedReasonNotWritable
	}

	return target, nil
}

func detectMacOSAppBundle(appPath string) string {
	macOSDir := filepath.Dir(appPath)
	if !strings.EqualFold(filepath.Base(macOSDir), "MacOS") {
		return ""
	}
	contentsDir := filepath.Dir(macOSDir)
	if contentsDir == macOSDir || !strings.EqualFold(filepath.Base(contentsDir), "Contents") {
		return ""
	}
	bundleDir := filepath.Dir(contentsDir)
	if bundleDir == contentsDir {
		return ""
	}
	bundleBase := filepath.Base(bundleDir)
	if len(bundleBase) <= len(".app") || !strings.HasSuffix(strings.ToLower(bundleBase), ".app") {
		return ""
	}
	return bundleDir
}

func isDevBuildPath(appPath, installDir, goos string) bool {
	baseLower := strings.ToLower(filepath.Base(appPath))
	if strings.HasSuffix(baseLower, ".test") || strings.HasSuffix(baseLower, ".test.exe") {
		return true
	}

	caseInsensitive := strings.EqualFold(goos, "windows") || strings.EqualFold(goos, "darwin") || runtime.GOOS == "windows"
	appSlashLower := strings.ToLower(filepath.ToSlash(appPath))
	if strings.Contains(appSlashLower, "go-build") {
		tmpDir := os.TempDir()
		if isPathWithinDir(appPath, tmpDir, caseInsensitive) {
			return true
		}
		if evalTmp, err := filepath.EvalSymlinks(tmpDir); err == nil && evalTmp != "" && evalTmp != tmpDir {
			if isPathWithinDir(appPath, evalTmp, caseInsensitive) {
				return true
			}
		}
	}

	installSlashLower := strings.ToLower(filepath.ToSlash(installDir))
	if strings.HasSuffix(installSlashLower, "/build/debug") || installSlashLower == "build/debug" {
		goModPath := filepath.Join(installDir, "..", "..", "go.mod")
		if fileExists(goModPath) {
			return true
		}
	}
	return false
}

func isPathWithinDir(candidate, dir string, caseInsensitive bool) bool {
	c := strings.TrimRight(filepath.ToSlash(filepath.Clean(candidate)), "/")
	d := strings.TrimRight(filepath.ToSlash(filepath.Clean(dir)), "/")
	if c == "" || d == "" {
		return false
	}
	if caseInsensitive {
		c = strings.ToLower(c)
		d = strings.ToLower(d)
	}
	return c == d || strings.HasPrefix(c, d+"/")
}

func sameCleanDir(a, b, goos string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if strings.EqualFold(goos, "windows") || runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func checkInstallDirWritable(dir string, insideAppBundle bool) bool {
	if isDirWritable(dir) {
		return true
	}
	if insideAppBundle && ensureOwnerWritableBundleDir(dir) {
		return isDirWritable(dir)
	}
	return false
}

func isDirWritable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".skein-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

type archiveFormat int

const (
	archiveFormatUnknown archiveFormat = iota
	archiveFormatZip
	archiveFormatTarGz
)

// ApplyArchive validates archivePath (bounds + optional SHA-256), safely extracts
// skein (required) and optional skeind into a same-filesystem staging directory
// inside target.InstallDir, and atomically swaps binaries with full rollback on error.
func ApplyArchive(archivePath, expectedSHA256 string, target InstallTarget) (ApplyResult, error) {
	var zero ApplyResult
	if !target.CanSelfUpdate() {
		reason := target.BlockedReason
		if reason == "" {
			switch {
			case strings.TrimSpace(target.AppPath) == "":
				reason = BlockedReasonUnresolvedExe
			case target.IsDevBuild:
				reason = BlockedReasonDevBuild
			case !target.Writable:
				reason = BlockedReasonNotWritable
			default:
				reason = "blocked"
			}
		}
		return zero, fmt.Errorf("updater: self-update is blocked (%s)", reason)
	}

	archivePath = strings.TrimSpace(archivePath)
	if archivePath == "" {
		return zero, errors.New("updater: archive path is empty")
	}

	format, err := verifyArchiveFile(archivePath, expectedSHA256)
	if err != nil {
		return zero, err
	}

	appPath := filepath.Clean(target.AppPath)
	installDir := strings.TrimSpace(target.InstallDir)
	if installDir == "" {
		installDir = filepath.Dir(appPath)
	} else {
		installDir = filepath.Clean(installDir)
	}

	isWindowsTarget := strings.HasSuffix(strings.ToLower(appPath), ".exe")
	expectedAppName := "skein"
	expectedDaemonName := "skeind"
	if isWindowsTarget {
		expectedAppName = "skein.exe"
		expectedDaemonName = "skeind.exe"
	}

	daemonPath := strings.TrimSpace(target.DaemonPath)
	if daemonPath == "" {
		daemonPath = filepath.Join(installDir, expectedDaemonName)
	} else {
		daemonPath = filepath.Clean(daemonPath)
	}

	bundlePath := strings.TrimSpace(target.AppBundlePath)
	extractBundleMeta := bundlePath != "" && !isWindowsTarget

	if bundlePath != "" {
		_ = checkInstallDirWritable(installDir, true)
		daemonDir := filepath.Dir(daemonPath)
		if daemonDir != installDir {
			_ = checkInstallDirWritable(daemonDir, true)
		}
	}

	stagingDir, err := os.MkdirTemp(installDir, ".skein-update-stage-*")
	if err != nil {
		return zero, fmt.Errorf("updater: create staging dir in %q: %w", installDir, err)
	}
	defer func() { _ = os.RemoveAll(stagingDir) }()

	var extracted extractedArchive
	switch format {
	case archiveFormatZip:
		extracted, err = extractZipArchive(archivePath, stagingDir, expectedAppName, expectedDaemonName, isWindowsTarget, extractBundleMeta)
	case archiveFormatTarGz:
		extracted, err = extractTarGzArchive(archivePath, stagingDir, expectedAppName, expectedDaemonName, isWindowsTarget, extractBundleMeta)
	default:
		return zero, fmt.Errorf("updater: unsupported archive format for %q", archivePath)
	}
	if err != nil {
		return zero, err
	}
	if extracted.appPath == "" {
		return zero, fmt.Errorf("updater: archive %q missing required binary %q", filepath.Base(archivePath), expectedAppName)
	}

	type swapOp struct {
		kind       string
		stagedPath string
		dstPath    string
		backupPath string
		backedUp   bool
		placed     bool
	}

	ops := []swapOp{
		{
			kind:       "app",
			stagedPath: extracted.appPath,
			dstPath:    appPath,
			backupPath: makeBackupPath(appPath),
		},
	}
	if extracted.daemonPath != "" {
		ops = append(ops, swapOp{
			kind:       "daemon",
			stagedPath: extracted.daemonPath,
			dstPath:    daemonPath,
			backupPath: makeBackupPath(daemonPath),
		})
	}

	var createdDirs []string
	cleanupCreatedDirs := func() {
		for j := len(createdDirs) - 1; j >= 0; j-- {
			_ = os.Remove(createdDirs[j])
		}
	}

	bundleMetaReplaced := false
	if extractBundleMeta && (extracted.infoPlistPath != "" || extracted.appIconPath != "" || extracted.codeResPath != "") {
		contentsDir := filepath.Join(bundlePath, "Contents")
		_ = checkInstallDirWritable(contentsDir, true)

		ensureBundleSubdir := func(dir string) error {
			if !dirExists(dir) {
				if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
					return fmt.Errorf("updater: create bundle dir %q: %w", dir, mkErr)
				}
				createdDirs = append(createdDirs, dir)
			}
			_ = checkInstallDirWritable(dir, true)
			return nil
		}

		// Store bundle metadata backups inside stagingDir (same filesystem as Contents/)
		// so rollback is atomic and defer os.RemoveAll(stagingDir) leaves zero stray
		// dot-files inside the sealed macOS .app bundle.
		if extracted.infoPlistPath != "" {
			ops = append(ops, swapOp{
				kind:       "info_plist",
				stagedPath: extracted.infoPlistPath,
				dstPath:    filepath.Join(contentsDir, bundleMetaInfoPlist),
				backupPath: filepath.Join(stagingDir, ".backup-"+bundleMetaInfoPlist),
			})
			bundleMetaReplaced = true
		}
		if extracted.appIconPath != "" {
			resourcesDir := filepath.Join(contentsDir, "Resources")
			if mkErr := ensureBundleSubdir(resourcesDir); mkErr != nil {
				cleanupCreatedDirs()
				return zero, mkErr
			}
			ops = append(ops, swapOp{
				kind:       "app_icon",
				stagedPath: extracted.appIconPath,
				dstPath:    filepath.Join(resourcesDir, bundleMetaAppIcon),
				backupPath: filepath.Join(stagingDir, ".backup-"+bundleMetaAppIcon),
			})
			bundleMetaReplaced = true
		}
		if extracted.codeResPath != "" {
			codeSigDir := filepath.Join(contentsDir, "_CodeSignature")
			if mkErr := ensureBundleSubdir(codeSigDir); mkErr != nil {
				cleanupCreatedDirs()
				return zero, mkErr
			}
			ops = append(ops, swapOp{
				kind:       "code_resources",
				stagedPath: extracted.codeResPath,
				dstPath:    filepath.Join(codeSigDir, bundleMetaCodeResources),
				backupPath: filepath.Join(stagingDir, ".backup-"+bundleMetaCodeResources),
			})
			bundleMetaReplaced = true
		}
	}

	rollback := func(lastIdx int) error {
		var rbErrs []error
		for j := lastIdx; j >= 0; j-- {
			op := &ops[j]
			if op.placed {
				if err := renameFileFn(op.dstPath, op.stagedPath); err != nil {
					if rmErr := os.Remove(op.dstPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
						rbErrs = append(rbErrs, fmt.Errorf("revert placed %s %q: %w (remove fallback: %v)", op.kind, op.dstPath, err, rmErr))
					}
				}
			}
			if op.backedUp {
				if err := renameFileFn(op.backupPath, op.dstPath); err != nil {
					rbErrs = append(rbErrs, fmt.Errorf("restore backup %s %q -> %q: %w", op.kind, op.backupPath, op.dstPath, err))
				}
			}
		}
		cleanupCreatedDirs()
		return errors.Join(rbErrs...)
	}

	for i := range ops {
		op := &ops[i]
		_, statErr := os.Lstat(op.dstPath)
		if statErr == nil {
			if err := renameFileFn(op.dstPath, op.backupPath); err != nil {
				rbErr := rollback(i - 1)
				if rbErr != nil {
					return zero, fmt.Errorf("updater: backup %s %q -> %q: %w (rollback errors: %v)", op.kind, op.dstPath, op.backupPath, err, rbErr)
				}
				return zero, fmt.Errorf("updater: backup %s %q -> %q: %w", op.kind, op.dstPath, op.backupPath, err)
			}
			op.backedUp = true
		} else if !errors.Is(statErr, os.ErrNotExist) {
			rbErr := rollback(i - 1)
			if rbErr != nil {
				return zero, fmt.Errorf("updater: stat destination %s %q: %w (rollback errors: %v)", op.kind, op.dstPath, statErr, rbErr)
			}
			return zero, fmt.Errorf("updater: stat destination %s %q: %w", op.kind, op.dstPath, statErr)
		}

		if err := renameFileFn(op.stagedPath, op.dstPath); err != nil {
			rbErr := rollback(i)
			if rbErr != nil {
				return zero, fmt.Errorf("updater: place %s %q -> %q: %w (rollback errors: %v)", op.kind, op.stagedPath, op.dstPath, err, rbErr)
			}
			return zero, fmt.Errorf("updater: place %s %q -> %q: %w", op.kind, op.stagedPath, op.dstPath, err)
		}
		op.placed = true
	}

	res := ApplyResult{
		AppReplaced:            true,
		DaemonReplaced:         extracted.daemonPath != "",
		BundleMetadataReplaced: bundleMetaReplaced,
		AppPath:                appPath,
		DaemonPath:             daemonPath,
	}
	for _, op := range ops {
		if !op.backedUp {
			continue
		}
		if err := os.Remove(op.backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			// On Windows a running executable's renamed backup cannot be unlinked until
			// process exit; record it so callers know it awaits next-launch CleanupOldBinaries.
			res.BackupPaths = append(res.BackupPaths, op.backupPath)
		}
	}
	return res, nil
}

func makeBackupPath(dstPath string) string {
	seq := backupSeqCounter.Add(1)
	ts := time.Now().UnixNano() + int64(seq)
	return filepath.Join(
		filepath.Dir(dstPath),
		fmt.Sprintf(".%s.old-%d-%d", filepath.Base(dstPath), os.Getpid(), ts),
	)
}

func verifyArchiveFile(archivePath, expectedSHA256 string) (archiveFormat, error) {
	info, err := os.Stat(archivePath)
	if err != nil {
		return archiveFormatUnknown, fmt.Errorf("updater: stat archive %q: %w", archivePath, err)
	}
	if !info.Mode().IsRegular() {
		return archiveFormatUnknown, fmt.Errorf("updater: archive %q is not a regular file", archivePath)
	}
	if info.Size() <= 0 || info.Size() > maxArchiveBytes {
		return archiveFormatUnknown, fmt.Errorf("updater: archive %q size %d out of allowed bounds (1..%d)", archivePath, info.Size(), maxArchiveBytes)
	}

	expectedNorm := ""
	if strings.TrimSpace(expectedSHA256) != "" {
		norm, ok := protocol.NormalizeSHA256Hex(expectedSHA256)
		if !ok {
			return archiveFormatUnknown, fmt.Errorf("updater: invalid expected sha256 %q", expectedSHA256)
		}
		expectedNorm = norm
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return archiveFormatUnknown, fmt.Errorf("updater: open archive %q: %w", archivePath, err)
	}
	defer func() { _ = f.Close() }()

	hasher := sha256.New()
	var magicBuf [4]byte
	magicLen := 0

	buf := make([]byte, 32*1024)
	var total int64
	limited := io.LimitReader(f, maxArchiveBytes+1)
	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			if magicLen < len(magicBuf) {
				copied := copy(magicBuf[magicLen:], buf[:n])
				magicLen += copied
			}
			_, _ = hasher.Write(buf[:n])
			total += int64(n)
			if total > maxArchiveBytes {
				return archiveFormatUnknown, fmt.Errorf("updater: archive %q exceeds maximum size %d bytes", archivePath, maxArchiveBytes)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return archiveFormatUnknown, fmt.Errorf("updater: read archive %q: %w", archivePath, readErr)
		}
	}
	if total <= 0 {
		return archiveFormatUnknown, fmt.Errorf("updater: archive %q is empty", archivePath)
	}

	if expectedNorm != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(actual), []byte(expectedNorm)) != 1 {
			return archiveFormatUnknown, fmt.Errorf("updater: archive sha256 mismatch (got %s, want %s)", actual, expectedNorm)
		}
	}

	magic := magicBuf[:magicLen]
	if len(magic) >= 4 && magic[0] == 'P' && magic[1] == 'K' && magic[2] == 0x03 && magic[3] == 0x04 {
		return archiveFormatZip, nil
	}
	if len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		return archiveFormatTarGz, nil
	}

	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return archiveFormatZip, nil
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return archiveFormatTarGz, nil
	default:
		return archiveFormatUnknown, fmt.Errorf("updater: unrecognized archive format for %q", filepath.Base(archivePath))
	}
}

// validateArchiveEntryName ensures an archive entry is a safe top-level filename
// (optionally prefixed with a single "./"), rejecting NUL bytes, absolute paths,
// Windows drive prefixes, ".." traversal, and nested subdirectories.
func validateArchiveEntryName(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("updater: archive contains entry with empty name")
	}
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("updater: archive entry %q contains NUL byte", raw)
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) {
		return "", fmt.Errorf("updater: archive entry %q uses absolute path", raw)
	}
	if len(raw) >= 2 && isASCIILetter(raw[0]) && raw[1] == ':' {
		return "", fmt.Errorf("updater: archive entry %q uses drive-prefixed path", raw)
	}

	trimmed := strings.TrimPrefix(raw, "./")
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("updater: archive entry %q is invalid path", raw)
	}
	if strings.ContainsAny(trimmed, `/\`) {
		return "", fmt.Errorf("updater: archive entry %q contains disallowed directory traversal or nesting", raw)
	}
	if len(trimmed) >= 2 && isASCIILetter(trimmed[0]) && trimmed[1] == ':' {
		return "", fmt.Errorf("updater: archive entry %q uses drive-prefixed path", raw)
	}
	return trimmed, nil
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isRootDirEntryName(raw string) bool {
	return raw == "." || raw == "./"
}

func matchBinaryName(entryBase, expected string, caseInsensitive bool) bool {
	if caseInsensitive {
		return strings.EqualFold(entryBase, expected)
	}
	return entryBase == expected
}

type extractedArchive struct {
	appPath       string
	daemonPath    string
	infoPlistPath string
	appIconPath   string
	codeResPath   string
}

func matchArchiveSlot(
	baseName, expectedAppName, expectedDaemonName string,
	caseInsensitive, extractBundleMeta bool,
	out *extractedArchive,
) (dstName string, targetSlot *string, mode os.FileMode, err error) {
	switch {
	case matchBinaryName(baseName, expectedAppName, caseInsensitive):
		if out.appPath != "" {
			return "", nil, 0, fmt.Errorf("updater: archive contains duplicate %q entry", expectedAppName)
		}
		return expectedAppName, &out.appPath, 0o755, nil
	case matchBinaryName(baseName, expectedDaemonName, caseInsensitive):
		if out.daemonPath != "" {
			return "", nil, 0, fmt.Errorf("updater: archive contains duplicate %q entry", expectedDaemonName)
		}
		return expectedDaemonName, &out.daemonPath, 0o755, nil
	case extractBundleMeta && baseName == bundleMetaInfoPlist:
		if out.infoPlistPath != "" {
			return "", nil, 0, fmt.Errorf("updater: archive contains duplicate %q entry", bundleMetaInfoPlist)
		}
		return bundleMetaInfoPlist, &out.infoPlistPath, 0o644, nil
	case extractBundleMeta && baseName == bundleMetaAppIcon:
		if out.appIconPath != "" {
			return "", nil, 0, fmt.Errorf("updater: archive contains duplicate %q entry", bundleMetaAppIcon)
		}
		return bundleMetaAppIcon, &out.appIconPath, 0o644, nil
	case extractBundleMeta && baseName == bundleMetaCodeResources:
		if out.codeResPath != "" {
			return "", nil, 0, fmt.Errorf("updater: archive contains duplicate %q entry", bundleMetaCodeResources)
		}
		return bundleMetaCodeResources, &out.codeResPath, 0o644, nil
	default:
		return "", nil, 0, nil
	}
}

func extractZipArchive(archivePath, stagingDir, expectedAppName, expectedDaemonName string, caseInsensitive, extractBundleMeta bool) (extractedArchive, error) {
	var out extractedArchive
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return out, fmt.Errorf("updater: open zip archive: %w", err)
	}
	defer func() { _ = zr.Close() }()

	if len(zr.File) > maxArchiveEntries {
		return out, fmt.Errorf("updater: zip archive contains %d entries (max %d)", len(zr.File), maxArchiveEntries)
	}

	remaining := maxExtractedBytes
	for _, f := range zr.File {
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return out, fmt.Errorf("updater: archive entry %q is a symlink", f.Name)
		}
		if mode&(os.ModeDevice|os.ModeCharDevice|os.ModeNamedPipe|os.ModeSocket) != 0 {
			return out, fmt.Errorf("updater: archive entry %q is a special device or pipe", f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			if isRootDirEntryName(f.Name) {
				continue
			}
			return out, fmt.Errorf("updater: archive entry %q is a nested directory", f.Name)
		}

		baseName, nameErr := validateArchiveEntryName(f.Name)
		if nameErr != nil {
			return out, nameErr
		}

		dstName, targetSlot, fileMode, slotErr := matchArchiveSlot(baseName, expectedAppName, expectedDaemonName, caseInsensitive, extractBundleMeta, &out)
		if slotErr != nil {
			return out, slotErr
		}
		if targetSlot == nil {
			continue
		}

		if f.UncompressedSize64 > uint64(remaining) {
			return out, fmt.Errorf("updater: archive entry %q exceeds maximum uncompressed size %d bytes", f.Name, maxExtractedBytes)
		}

		rc, openErr := f.Open()
		if openErr != nil {
			return out, fmt.Errorf("updater: open zip entry %q: %w", f.Name, openErr)
		}
		stagedPath := filepath.Join(stagingDir, dstName)
		written, writeErr := writeBoundedStagedFile(stagedPath, rc, remaining, fileMode)
		closeErr := rc.Close()
		if writeErr != nil {
			return out, writeErr
		}
		if closeErr != nil {
			return out, fmt.Errorf("updater: close zip entry %q: %w", f.Name, closeErr)
		}
		remaining -= written
		*targetSlot = stagedPath
	}

	return out, nil
}

type boundedStreamReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

func (b *boundedStreamReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.r.Read(probe[:])
		if n > 0 {
			b.exceeded = true
			return 0, fmt.Errorf("updater: decompressed archive stream exceeds maximum size %d bytes", maxExtractedBytes)
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func extractTarGzArchive(archivePath, stagingDir, expectedAppName, expectedDaemonName string, caseInsensitive, extractBundleMeta bool) (extractedArchive, error) {
	var out extractedArchive
	f, err := os.Open(archivePath)
	if err != nil {
		return out, fmt.Errorf("updater: open tar.gz archive: %w", err)
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return out, fmt.Errorf("updater: open gzip stream: %w", err)
	}
	defer func() { _ = gz.Close() }()

	streamOverhead := maxExtractedBytes / 16
	if streamOverhead < 64*1024 {
		streamOverhead = 64 * 1024
	}
	if streamOverhead > tarStreamOverheadBytes {
		streamOverhead = tarStreamOverheadBytes
	}
	streamBudget := maxExtractedBytes + streamOverhead
	if streamBudget < maxExtractedBytes {
		streamBudget = maxExtractedBytes
	}
	br := &boundedStreamReader{r: gz, remaining: streamBudget}
	tr := tar.NewReader(br)

	remaining := maxExtractedBytes
	entries := 0
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			if br.exceeded {
				return out, fmt.Errorf("updater: tar.gz archive exceeds maximum uncompressed size %d bytes", maxExtractedBytes)
			}
			return out, fmt.Errorf("updater: read tar header: %w", nextErr)
		}
		entries++
		if entries > maxArchiveEntries {
			return out, fmt.Errorf("updater: tar.gz archive exceeds maximum entry count (%d)", maxArchiveEntries)
		}

		switch hdr.Typeflag {
		case tar.TypeXGlobalHeader:
			continue
		case tar.TypeDir:
			if isRootDirEntryName(hdr.Name) {
				continue
			}
			return out, fmt.Errorf("updater: archive entry %q is a nested directory", hdr.Name)
		case tar.TypeSymlink:
			return out, fmt.Errorf("updater: archive entry %q is a symlink", hdr.Name)
		case tar.TypeLink:
			return out, fmt.Errorf("updater: archive entry %q is a hardlink", hdr.Name)
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			return out, fmt.Errorf("updater: archive entry %q is a special device or FIFO", hdr.Name)
		case tar.TypeReg, tar.TypeRegA:
		default:
			return out, fmt.Errorf("updater: archive entry %q has unsupported tar type %q", hdr.Name, hdr.Typeflag)
		}

		baseName, nameErr := validateArchiveEntryName(hdr.Name)
		if nameErr != nil {
			return out, nameErr
		}
		if hdr.Size < 0 || hdr.Size > maxExtractedBytes {
			return out, fmt.Errorf("updater: archive entry %q size %d out of allowed bounds", hdr.Name, hdr.Size)
		}

		dstName, targetSlot, fileMode, slotErr := matchArchiveSlot(baseName, expectedAppName, expectedDaemonName, caseInsensitive, extractBundleMeta, &out)
		if slotErr != nil {
			return out, slotErr
		}
		if targetSlot == nil {
			continue
		}

		if hdr.Size > remaining {
			return out, fmt.Errorf("updater: archive entry %q exceeds maximum uncompressed size %d bytes", hdr.Name, maxExtractedBytes)
		}

		stagedPath := filepath.Join(stagingDir, dstName)
		written, writeErr := writeBoundedStagedFile(stagedPath, tr, remaining, fileMode)
		if writeErr != nil {
			return out, writeErr
		}
		remaining -= written
		*targetSlot = stagedPath
	}

	return out, nil
}

func writeBoundedStagedFile(stagedPath string, src io.Reader, remaining int64, mode os.FileMode) (int64, error) {
	if mode == 0 {
		mode = 0o755
	}
	out, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return 0, fmt.Errorf("updater: create staged file %q: %w", filepath.Base(stagedPath), err)
	}
	removeOnErr := true
	defer func() {
		if removeOnErr {
			_ = os.Remove(stagedPath)
		}
	}()

	written, copyErr := io.Copy(out, io.LimitReader(src, remaining+1))
	if copyErr != nil {
		_ = out.Close()
		return 0, fmt.Errorf("updater: extract %q: %w", filepath.Base(stagedPath), copyErr)
	}
	if written > remaining {
		_ = out.Close()
		return 0, fmt.Errorf("updater: extracted content for %q exceeds maximum uncompressed size %d bytes", filepath.Base(stagedPath), maxExtractedBytes)
	}
	if written == 0 {
		_ = out.Close()
		return 0, fmt.Errorf("updater: extracted file %q is empty", filepath.Base(stagedPath))
	}
	if syncErr := out.Sync(); syncErr != nil {
		_ = out.Close()
		return 0, fmt.Errorf("updater: sync staged file %q: %w", filepath.Base(stagedPath), syncErr)
	}
	if closeErr := out.Close(); closeErr != nil {
		return 0, fmt.Errorf("updater: close staged file %q: %w", filepath.Base(stagedPath), closeErr)
	}
	if runtime.GOOS != "windows" {
		if chmodErr := os.Chmod(stagedPath, mode); chmodErr != nil {
			return 0, fmt.Errorf("updater: chmod staged file %q: %w", filepath.Base(stagedPath), chmodErr)
		}
	}
	removeOnErr = false
	return written, nil
}

// CleanupOldBinaries performs best-effort removal of leftover backup files matching
// `.skein*.old-*` or `.skeind*.old-*` (case-insensitive) from target.InstallDir and
// filepath.Dir(target.DaemonPath). Non-matching files and directories are untouched.
func CleanupOldBinaries(target InstallTarget) {
	var dirs []string
	addDir := func(dir string) {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		for _, existing := range dirs {
			if sameCleanDir(existing, clean, runtime.GOOS) {
				return
			}
		}
		dirs = append(dirs, clean)
	}

	if strings.TrimSpace(target.InstallDir) != "" {
		addDir(target.InstallDir)
	} else if strings.TrimSpace(target.AppPath) != "" {
		addDir(filepath.Dir(target.AppPath))
	}
	if strings.TrimSpace(target.DaemonPath) != "" {
		addDir(filepath.Dir(target.DaemonPath))
	}

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if !isOldBinaryBackupName(entry.Name()) {
				continue
			}
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func isOldBinaryBackupName(name string) bool {
	lower := strings.ToLower(name)
	if !strings.HasPrefix(lower, ".skein") {
		return false
	}
	idx := strings.Index(lower, ".old-")
	if idx < len(".skein") {
		return false
	}
	return idx+len(".old-") < len(lower)
}

// StopLocalDaemonForRestart reads <homeDir>/daemon.json and gracefully stops the
// local loopback skeind instance before desktop relaunch. If daemon.json is absent,
// it returns nil.
func StopLocalDaemonForRestart(ctx context.Context, homeDir string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	resolvedHome := strings.TrimSpace(homeDir)
	if resolvedHome == "" {
		var err error
		resolvedHome, err = config.ResolveHomeDir()
		if err != nil {
			return fmt.Errorf("updater: resolve home dir: %w", err)
		}
	} else {
		resolvedHome = filepath.Clean(resolvedHome)
	}

	ep, err := config.ReadDaemonEndpoint(resolvedHome)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("updater: read daemon endpoint: %w", err)
	}
	return StopLocalDaemonAtEndpoint(ctx, ep, resolvedHome)
}

// StopLocalDaemonAtEndpoint requests authenticated graceful shutdown of a local loopback
// skeind endpoint via POST /internal/shutdown, falling back to platform process termination
// on legacy daemons returning HTTP 404/405.
func StopLocalDaemonAtEndpoint(ctx context.Context, ep protocol.DaemonEndpointFile, homeDir string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	baseURL, err := loopbackDaemonBaseURL(ep)
	if err != nil {
		return err
	}

	resolvedHome := ""
	endpointPath := ""
	hadEndpointFile := false
	if strings.TrimSpace(homeDir) != "" {
		resolvedHome = filepath.Clean(homeDir)
		endpointPath = filepath.Join(resolvedHome, config.DaemonEndpointFileName)
		hadEndpointFile = fileExists(endpointPath)
	}

	reqCtx, cancel := context.WithTimeout(ctx, daemonHTTPTimeout)
	req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL+"/internal/shutdown", nil)
	if reqErr != nil {
		cancel()
		return fmt.Errorf("updater: build shutdown request: %w", reqErr)
	}
	if token := strings.TrimSpace(ep.Token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, doErr := loopbackControlHTTPClient.Do(req)
	cancel()
	if doErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// If the loopback endpoint is already unreachable, verify /healthz is dead
		// and clean up any stale daemon.json.
		if !isHealthzAlive(ctx, baseURL) {
			removeStaleEndpointFile(resolvedHome, ep)
			return nil
		}
		return fmt.Errorf("updater: request local daemon shutdown: %w", doErr)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if err := waitForDaemonStopped(ctx, baseURL, endpointPath, hadEndpointFile); err != nil {
			return err
		}
		return nil

	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		if ep.PID <= 0 || ep.PID == os.Getpid() {
			return fmt.Errorf("updater: legacy daemon returned HTTP %d on /internal/shutdown and has no external PID (%d)", resp.StatusCode, ep.PID)
		}
		termErr := terminateLocalDaemonProcessFn(ctx, ep.PID)
		if waitErr := waitForDaemonStopped(ctx, baseURL, "", false); waitErr == nil {
			removeStaleEndpointFile(resolvedHome, ep)
			return nil
		} else if termErr != nil {
			return termErr
		} else {
			return waitErr
		}

	default:
		return fmt.Errorf("updater: local daemon /internal/shutdown returned HTTP %d", resp.StatusCode)
	}
}

func loopbackDaemonBaseURL(ep protocol.DaemonEndpointFile) (string, error) {
	raw := strings.TrimSpace(ep.ListenAddr)
	if raw == "" {
		raw = strings.TrimSpace(ep.WSURL)
	}
	if raw == "" {
		return "", errors.New("updater: daemon endpoint has empty listen_addr and ws_url")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("updater: invalid daemon endpoint address %q", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("updater: daemon endpoint %q must not include userinfo", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
	default:
		return "", fmt.Errorf("updater: unsupported loopback daemon scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if !isLoopbackHost(host) {
		return "", fmt.Errorf("updater: refusing to contact non-loopback daemon host %q", host)
	}
	return "http://" + u.Host, nil
}

func isLoopbackHost(host string) bool {
	trimmed := strings.TrimSpace(host)
	if strings.EqualFold(trimmed, "localhost") {
		return true
	}
	ip := net.ParseIP(trimmed)
	return ip != nil && ip.IsLoopback()
}

func isHealthzAlive(ctx context.Context, baseURL string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, daemonHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, baseURL+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := loopbackControlHTTPClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func waitForDaemonStopped(ctx context.Context, baseURL, endpointPath string, checkEndpointRemoved bool) error {
	checkStopped := func() bool {
		if checkEndpointRemoved && endpointPath != "" && !fileExists(endpointPath) {
			return true
		}
		return !isHealthzAlive(ctx, baseURL)
	}

	if checkStopped() {
		return nil
	}

	deadline := time.NewTimer(daemonShutdownWaitTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(daemonShutdownPollEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if checkStopped() {
				return nil
			}
			return fmt.Errorf("updater: local daemon at %s did not stop within %s", baseURL, daemonShutdownWaitTimeout)
		case <-ticker.C:
			if checkStopped() {
				return nil
			}
		}
	}
}

func removeStaleEndpointFile(homeDir string, expected protocol.DaemonEndpointFile) {
	if strings.TrimSpace(homeDir) == "" {
		return
	}
	current, err := config.ReadDaemonEndpoint(homeDir)
	if err != nil {
		return
	}
	samePID := expected.PID > 0 && current.PID == expected.PID
	sameAddr := strings.TrimSpace(expected.ListenAddr) != "" &&
		strings.TrimSpace(current.ListenAddr) == strings.TrimSpace(expected.ListenAddr)
	sameWS := strings.TrimSpace(expected.WSURL) != "" &&
		strings.TrimSpace(current.WSURL) == strings.TrimSpace(expected.WSURL)
	if !samePID && !sameAddr && !sameWS {
		return
	}
	_ = os.Remove(filepath.Join(homeDir, config.DaemonEndpointFileName))
}
