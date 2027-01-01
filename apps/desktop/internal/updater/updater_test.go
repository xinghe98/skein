package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestResolveInstallTargetForExe_LayoutsAndGuards(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }

	t.Run("empty exe path blocked as unresolved_exe", func(t *testing.T) {
		target, err := ResolveInstallTargetForExe("   ", "windows", noEnv)
		if err == nil {
			t.Fatal("expected error for empty exe path")
		}
		if target.BlockedReason != BlockedReasonUnresolvedExe {
			t.Fatalf("BlockedReason = %q, want %q", target.BlockedReason, BlockedReasonUnresolvedExe)
		}
		if target.CanSelfUpdate() {
			t.Fatal("expected CanSelfUpdate() == false")
		}
	})

	t.Run("normal windows install", func(t *testing.T) {
		dir := t.TempDir()
		exePath := filepath.Join(dir, "skein.exe")
		mustWriteFile(t, exePath, []byte("exe-v1"))

		target, err := ResolveInstallTargetForExe(exePath, "windows", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.CanSelfUpdate() {
			t.Fatalf("expected CanSelfUpdate() == true, got target=%+v", target)
		}
		if target.DaemonPath != filepath.Join(target.InstallDir, "skeind.exe") {
			t.Fatalf("DaemonPath = %q, want sibling skeind.exe", target.DaemonPath)
		}
		if target.AppBundlePath != "" {
			t.Fatalf("AppBundlePath = %q, want empty", target.AppBundlePath)
		}
	})

	t.Run("normal linux install", func(t *testing.T) {
		dir := t.TempDir()
		exePath := filepath.Join(dir, "skein")
		mustWriteFile(t, exePath, []byte("bin-v1"))

		target, err := ResolveInstallTargetForExe(exePath, "linux", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.CanSelfUpdate() {
			t.Fatalf("expected CanSelfUpdate() == true, got target=%+v", target)
		}
		if target.DaemonPath != filepath.Join(target.InstallDir, "skeind") {
			t.Fatalf("DaemonPath = %q, want sibling skeind", target.DaemonPath)
		}
	})

	t.Run("macOS app bundle with Contents/Resources uses Resources/skeind", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		exePath := filepath.Join(macOSDir, "skein")
		mustWriteFile(t, exePath, []byte("mac-app"))

		target, err := ResolveInstallTargetForExe(exePath, "darwin", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.CanSelfUpdate() {
			t.Fatalf("expected CanSelfUpdate() == true, got target=%+v", target)
		}
		wantBundle := evalCleanPath(bundle)
		if target.AppBundlePath != wantBundle {
			t.Fatalf("AppBundlePath = %q, want %q", target.AppBundlePath, wantBundle)
		}
		wantDaemon := filepath.Join(wantBundle, "Contents", "Resources", "skeind")
		if target.DaemonPath != wantDaemon {
			t.Fatalf("DaemonPath = %q, want %q", target.DaemonPath, wantDaemon)
		}
	})

	t.Run("macOS app bundle without Resources falls back to sibling skeind", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		mustMkdirAll(t, macOSDir)
		exePath := filepath.Join(macOSDir, "skein")
		mustWriteFile(t, exePath, []byte("mac-app"))

		target, err := ResolveInstallTargetForExe(exePath, "darwin", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantDaemon := filepath.Join(target.InstallDir, "skeind")
		if target.DaemonPath != wantDaemon {
			t.Fatalf("DaemonPath = %q, want %q", target.DaemonPath, wantDaemon)
		}
	})

	t.Run("macOS app bundle with existing sibling MacOS/skeind updates sibling", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)
		exePath := filepath.Join(macOSDir, "skein")
		mustWriteFile(t, exePath, []byte("mac-app"))
		mustWriteFile(t, filepath.Join(macOSDir, "skeind"), []byte("sibling-daemon"))

		target, err := ResolveInstallTargetForExe(exePath, "darwin", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantDaemon := filepath.Join(target.InstallDir, "skeind")
		if target.DaemonPath != wantDaemon {
			t.Fatalf("DaemonPath = %q, want sibling %q", target.DaemonPath, wantDaemon)
		}
	})

	t.Run("macOS app bundle with owner 0555 dirs self-heals for in-place update", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("owner 0555 POSIX permission self-healing applies to non-root Unix")
		}
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		exePath := filepath.Join(macOSDir, "skein")
		daemonPath := filepath.Join(resourcesDir, "skeind")
		mustWriteFile(t, exePath, []byte("old-mac-app"))
		mustWriteFile(t, daemonPath, []byte("old-mac-daemon"))

		// Simulate historical DMG build produced with mkisofs -r (0555 directories).
		if err := os.Chmod(macOSDir, 0o555); err != nil {
			t.Fatalf("chmod macOSDir: %v", err)
		}
		if err := os.Chmod(resourcesDir, 0o555); err != nil {
			t.Fatalf("chmod resourcesDir: %v", err)
		}
		defer func() {
			_ = os.Chmod(macOSDir, 0o755)
			_ = os.Chmod(resourcesDir, 0o755)
		}()

		target, err := ResolveInstallTargetForExe(exePath, "darwin", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.CanSelfUpdate() || !target.Writable || target.BlockedReason != "" {
			t.Fatalf("expected 0555 owner-owned macOS .app bundle to self-heal, got target=%+v", target)
		}

		// Verify ApplyArchive also succeeds end-to-end (including if dirs are 0555 again).
		if err := os.Chmod(macOSDir, 0o555); err != nil {
			t.Fatalf("re-chmod macOSDir: %v", err)
		}
		if err := os.Chmod(resourcesDir, 0o555); err != nil {
			t.Fatalf("re-chmod resourcesDir: %v", err)
		}
		archivePath := filepath.Join(t.TempDir(), "skein-darwin.tar.gz")
		archiveSHA := buildTarGzArchive(t, archivePath, []tarSpec{
			{name: "skein", typeflag: tar.TypeReg, data: []byte("new-mac-app-v2")},
			{name: "skeind", typeflag: tar.TypeReg, data: []byte("new-mac-daemon-v2")},
		})
		res, err := ApplyArchive(archivePath, archiveSHA, target)
		if err != nil {
			t.Fatalf("ApplyArchive after 0555 self-heal failed: %v", err)
		}
		if !res.AppReplaced || !res.DaemonReplaced {
			t.Fatalf("expected both app and daemon replaced, got %+v", res)
		}
		if got, err := os.ReadFile(exePath); err != nil || string(got) != "new-mac-app-v2" {
			t.Fatalf("app binary = (%q, %v), want new-mac-app-v2", string(got), err)
		}
		if got, err := os.ReadFile(daemonPath); err != nil || string(got) != "new-mac-daemon-v2" {
			t.Fatalf("daemon binary = (%q, %v), want new-mac-daemon-v2", string(got), err)
		}
	})

	t.Run("non-bundle 0555 dir is NOT auto-chmodded and remains not_writable", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("POSIX permission check applies to non-root Unix")
		}
		dir := filepath.Join(t.TempDir(), "readonly-bin")
		mustMkdirAll(t, dir)
		exePath := filepath.Join(dir, "skein")
		mustWriteFile(t, exePath, []byte("plain-app"))

		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatalf("chmod dir: %v", err)
		}
		defer func() { _ = os.Chmod(dir, 0o755) }()

		target, err := ResolveInstallTargetForExe(exePath, "darwin", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if target.CanSelfUpdate() || target.Writable || target.BlockedReason != BlockedReasonNotWritable {
			t.Fatalf("expected non-bundle 0555 dir to stay not_writable, got target=%+v", target)
		}
	})

	t.Run("dev build detection: go-build inside temp dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "go-build123456", "b001", "exe")
		mustMkdirAll(t, dir)
		exePath := filepath.Join(dir, "skein.exe")
		mustWriteFile(t, exePath, []byte("dev"))

		target, err := ResolveInstallTargetForExe(exePath, "windows", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.IsDevBuild || target.BlockedReason != BlockedReasonDevBuild || target.CanSelfUpdate() {
			t.Fatalf("expected dev_build block, got %+v", target)
		}

		// Override via SKEIN_ALLOW_DEV_SELF_UPDATE=1 or true.
		for _, val := range []string{"1", "true", "TRUE"} {
			env := func(k string) (string, bool) {
				if k == "SKEIN_ALLOW_DEV_SELF_UPDATE" {
					return val, true
				}
				return "", false
			}
			allowed, err := ResolveInstallTargetForExe(exePath, "windows", env)
			if err != nil {
				t.Fatalf("override %q error: %v", val, err)
			}
			if allowed.IsDevBuild || !allowed.CanSelfUpdate() {
				t.Fatalf("expected override %q to allow self-update, got %+v", val, allowed)
			}
		}

		// Non-truthy values stay blocked.
		for _, val := range []string{"0", "false", ""} {
			env := func(k string) (string, bool) {
				if k == "SKEIN_ALLOW_DEV_SELF_UPDATE" {
					return val, true
				}
				return "", false
			}
			blocked, err := ResolveInstallTargetForExe(exePath, "windows", env)
			if err != nil {
				t.Fatalf("env %q error: %v", val, err)
			}
			if !blocked.IsDevBuild || blocked.BlockedReason != BlockedReasonDevBuild {
				t.Fatalf("expected env %q to remain blocked, got %+v", val, blocked)
			}
		}
	})

	t.Run("dev build detection: repo build/debug with ../../go.mod", func(t *testing.T) {
		repo := t.TempDir()
		debugDir := filepath.Join(repo, "build", "debug")
		mustMkdirAll(t, debugDir)
		mustWriteFile(t, filepath.Join(repo, "go.mod"), []byte("module example.com/test\n"))
		exePath := filepath.Join(debugDir, "skein")
		mustWriteFile(t, exePath, []byte("debug-bin"))

		target, err := ResolveInstallTargetForExe(exePath, "linux", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !target.IsDevBuild || target.BlockedReason != BlockedReasonDevBuild {
			t.Fatalf("expected build/debug dev_build block, got %+v", target)
		}

		// Without go.mod two levels up, it is NOT treated as a dev build.
		if err := os.Remove(filepath.Join(repo, "go.mod")); err != nil {
			t.Fatalf("remove go.mod: %v", err)
		}
		target2, err := ResolveInstallTargetForExe(exePath, "linux", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if target2.IsDevBuild || !target2.CanSelfUpdate() {
			t.Fatalf("expected non-dev target without go.mod, got %+v", target2)
		}
	})

	t.Run("dev build detection: go test binary", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"updater.test", "updater.test.exe"} {
			exePath := filepath.Join(dir, name)
			mustWriteFile(t, exePath, []byte("test-bin"))
			target, err := ResolveInstallTargetForExe(exePath, "linux", noEnv)
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", name, err)
			}
			if !target.IsDevBuild || target.BlockedReason != BlockedReasonDevBuild {
				t.Fatalf("expected test binary %s to be dev_build, got %+v", name, target)
			}
		}
	})

	t.Run("not writable install directory", func(t *testing.T) {
		missingDir := filepath.Join(t.TempDir(), "does-not-exist", "bin")
		exePath := filepath.Join(missingDir, "skein.exe")

		target, err := ResolveInstallTargetForExe(exePath, "windows", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if target.Writable {
			t.Fatalf("expected Writable == false, got %+v", target)
		}
		if target.BlockedReason != BlockedReasonNotWritable {
			t.Fatalf("BlockedReason = %q, want %q", target.BlockedReason, BlockedReasonNotWritable)
		}
		if target.CanSelfUpdate() {
			t.Fatal("expected CanSelfUpdate() == false")
		}
	})

	t.Run("current go test binary detected by ResolveInstallTarget", func(t *testing.T) {
		t.Setenv("SKEIN_ALLOW_DEV_SELF_UPDATE", "")
		target, err := ResolveInstallTarget()
		if err != nil {
			t.Fatalf("ResolveInstallTarget failed: %v", err)
		}
		if !target.IsDevBuild || target.BlockedReason != BlockedReasonDevBuild {
			t.Fatalf("expected go test binary to be blocked as dev_build, got %+v", target)
		}
	})

	t.Run("symlink resolution points to real install dir", func(t *testing.T) {
		realDir := filepath.Join(t.TempDir(), "real-install")
		linkDir := filepath.Join(t.TempDir(), "bin")
		mustMkdirAll(t, realDir)
		mustMkdirAll(t, linkDir)

		realExe := filepath.Join(realDir, "skein")
		mustWriteFile(t, realExe, []byte("real"))
		linkExe := filepath.Join(linkDir, "skein")
		if err := os.Symlink(realExe, linkExe); err != nil {
			t.Skipf("symlink unavailable on this host: %v", err)
		}

		target, err := ResolveInstallTargetForExe(linkExe, "linux", noEnv)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantReal := evalCleanPath(realExe)
		if target.AppPath != wantReal {
			t.Fatalf("AppPath = %q, want resolved %q", target.AppPath, wantReal)
		}
	})
}

func TestApplyArchive_ZipAndTarGzHappyPaths(t *testing.T) {
	t.Run("zip replaces skein.exe and skeind.exe with SHA-256 verification", func(t *testing.T) {
		installDir := t.TempDir()
		appPath := filepath.Join(installDir, "skein.exe")
		daemonPath := filepath.Join(installDir, "skeind.exe")
		mustWriteFile(t, appPath, []byte("old-app-v1"))
		mustWriteFile(t, daemonPath, []byte("old-daemon-v1"))

		target := InstallTarget{
			AppPath:    appPath,
			InstallDir: installDir,
			DaemonPath: daemonPath,
			Writable:   true,
		}

		archivePath := filepath.Join(t.TempDir(), "skein-windows-amd64.zip")
		digest := buildZipArchive(t, archivePath, []zipSpec{
			{name: "skein.exe", data: []byte("new-app-v2")},
			{name: "skeind.exe", data: []byte("new-daemon-v2")},
			{name: "README.txt", data: []byte("ignored-doc")},
		})

		res, err := ApplyArchive(archivePath, "SHA256:"+strings.ToUpper(digest), target)
		if err != nil {
			t.Fatalf("ApplyArchive failed: %v", err)
		}
		if !res.AppReplaced || !res.DaemonReplaced {
			t.Fatalf("expected both app and daemon replaced, got %+v", res)
		}
		assertFileContent(t, appPath, "new-app-v2")
		assertFileContent(t, daemonPath, "new-daemon-v2")
		if fileExists(filepath.Join(installDir, "README.txt")) {
			t.Fatal("non-whitelisted README.txt must not be extracted into installDir")
		}
		assertNoStagingDirs(t, installDir)
	})

	t.Run("zip with skein.exe only leaves existing skeind.exe untouched", func(t *testing.T) {
		installDir := t.TempDir()
		appPath := filepath.Join(installDir, "skein.exe")
		daemonPath := filepath.Join(installDir, "skeind.exe")
		mustWriteFile(t, appPath, []byte("old-app"))
		mustWriteFile(t, daemonPath, []byte("keep-daemon"))

		target := InstallTarget{
			AppPath:    appPath,
			InstallDir: installDir,
			DaemonPath: daemonPath,
			Writable:   true,
		}

		// No .zip extension: detected via magic bytes PK\x03\x04.
		archivePath := filepath.Join(t.TempDir(), "downloaded.pkg")
		digest := buildZipArchive(t, archivePath, []zipSpec{
			{name: "./skein.exe", data: []byte("new-app-only")},
		})

		res, err := ApplyArchive(archivePath, digest, target)
		if err != nil {
			t.Fatalf("ApplyArchive failed: %v", err)
		}
		if !res.AppReplaced || res.DaemonReplaced {
			t.Fatalf("unexpected ApplyResult: %+v", res)
		}
		assertFileContent(t, appPath, "new-app-only")
		assertFileContent(t, daemonPath, "keep-daemon")
	})

	t.Run("tar.gz with leading ./ replaces macOS bundle app and Resources/skeind", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		appPath := filepath.Join(macOSDir, "skein")
		daemonPath := filepath.Join(resourcesDir, "skeind")
		mustWriteFile(t, appPath, []byte("mac-app-v1"))
		mustWriteFile(t, daemonPath, []byte("mac-daemon-v1"))

		target, err := ResolveInstallTargetForExe(appPath, "darwin", nil)
		if err != nil {
			t.Fatalf("ResolveInstallTargetForExe: %v", err)
		}
		if !target.CanSelfUpdate() {
			t.Fatalf("expected CanSelfUpdate() == true, got %+v", target)
		}

		archivePath := filepath.Join(t.TempDir(), "skein-darwin-arm64.tar.gz")
		digest := buildTarGzArchive(t, archivePath, []tarSpec{
			{name: "./", typeflag: tar.TypeDir},
			{name: "./skein", typeflag: tar.TypeReg, data: []byte("mac-app-v2")},
			{name: "./skeind", typeflag: tar.TypeReg, data: []byte("mac-daemon-v2")},
			{name: "SHA256SUMS", typeflag: tar.TypeReg, data: []byte("ignored")},
		})

		res, err := ApplyArchive(archivePath, digest, target)
		if err != nil {
			t.Fatalf("ApplyArchive tar.gz failed: %v", err)
		}
		if !res.AppReplaced || !res.DaemonReplaced {
			t.Fatalf("expected both app and daemon replaced, got %+v", res)
		}
		assertFileContent(t, appPath, "mac-app-v2")
		assertFileContent(t, daemonPath, "mac-daemon-v2")
		if runtime.GOOS != "windows" {
			info, statErr := os.Stat(appPath)
			if statErr != nil {
				t.Fatalf("stat replaced app: %v", statErr)
			}
			if info.Mode().Perm()&0o111 == 0 {
				t.Fatalf("expected executable mode on unix, got %#o", info.Mode().Perm())
			}
		}
		assertNoStagingDirs(t, macOSDir)
	})
}

func TestApplyArchive_ValidationAndSecurityRejections(t *testing.T) {
	newTarget := func(t *testing.T, win bool) InstallTarget {
		t.Helper()
		dir := t.TempDir()
		appName, daemonName := "skein", "skeind"
		if win {
			appName, daemonName = "skein.exe", "skeind.exe"
		}
		appPath := filepath.Join(dir, appName)
		daemonPath := filepath.Join(dir, daemonName)
		mustWriteFile(t, appPath, []byte("orig-app"))
		mustWriteFile(t, daemonPath, []byte("orig-daemon"))
		return InstallTarget{
			AppPath:    appPath,
			InstallDir: dir,
			DaemonPath: daemonPath,
			Writable:   true,
		}
	}

	t.Run("blocked target rejected", func(t *testing.T) {
		target := newTarget(t, true)
		target.IsDevBuild = true
		target.BlockedReason = BlockedReasonDevBuild
		archivePath := filepath.Join(t.TempDir(), "ok.zip")
		buildZipArchive(t, archivePath, []zipSpec{{name: "skein.exe", data: []byte("v2")}})

		if _, err := ApplyArchive(archivePath, "", target); err == nil {
			t.Fatal("expected error for dev_build target")
		}
		assertFileContent(t, target.AppPath, "orig-app")
	})

	t.Run("SHA-256 mismatch rejected", func(t *testing.T) {
		target := newTarget(t, true)
		archivePath := filepath.Join(t.TempDir(), "ok.zip")
		buildZipArchive(t, archivePath, []zipSpec{{name: "skein.exe", data: []byte("v2")}})

		wrong := strings.Repeat("a", 64)
		if _, err := ApplyArchive(archivePath, wrong, target); err == nil {
			t.Fatal("expected sha256 mismatch error")
		}
		assertFileContent(t, target.AppPath, "orig-app")
	})

	t.Run("malformed SHA-256 rejected", func(t *testing.T) {
		target := newTarget(t, true)
		archivePath := filepath.Join(t.TempDir(), "ok.zip")
		buildZipArchive(t, archivePath, []zipSpec{{name: "skein.exe", data: []byte("v2")}})

		if _, err := ApplyArchive(archivePath, "not-valid-hex", target); err == nil {
			t.Fatal("expected invalid expected sha256 error")
		}
	})

	t.Run("missing required main binary rejected", func(t *testing.T) {
		target := newTarget(t, true)
		archivePath := filepath.Join(t.TempDir(), "daemon-only.zip")
		buildZipArchive(t, archivePath, []zipSpec{{name: "skeind.exe", data: []byte("daemon-only")}})

		if _, err := ApplyArchive(archivePath, "", target); err == nil {
			t.Fatal("expected error when skein.exe is missing")
		}
		assertFileContent(t, target.AppPath, "orig-app")
		assertFileContent(t, target.DaemonPath, "orig-daemon")
	})

	t.Run("empty file and unrecognized format rejected", func(t *testing.T) {
		target := newTarget(t, true)
		emptyPath := filepath.Join(t.TempDir(), "empty.zip")
		mustWriteFile(t, emptyPath, nil)
		if _, err := ApplyArchive(emptyPath, "", target); err == nil {
			t.Fatal("expected error for 0-byte archive")
		}

		badPath := filepath.Join(t.TempDir(), "garbage.bin")
		mustWriteFile(t, badPath, []byte("not-an-archive"))
		if _, err := ApplyArchive(badPath, "", target); err == nil {
			t.Fatal("expected error for unrecognized archive format")
		}
	})

	t.Run("zip security rejections", func(t *testing.T) {
		cases := []struct {
			name    string
			entries []zipSpec
		}{
			{
				name: "parent traversal",
				entries: []zipSpec{
					{name: "../evil.exe", data: []byte("bad")},
					{name: "skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "dot-slash parent traversal",
				entries: []zipSpec{
					{name: "./../evil.exe", data: []byte("bad")},
					{name: "skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "nested subdirectory file",
				entries: []zipSpec{
					{name: "sub/skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "backslash nested file",
				entries: []zipSpec{
					{name: `sub\skein.exe`, data: []byte("v2")},
				},
			},
			{
				name: "nested directory entry",
				entries: []zipSpec{
					{name: "sub/", mode: fs.ModeDir | 0o755},
					{name: "skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "absolute unix path",
				entries: []zipSpec{
					{name: "/etc/passwd", data: []byte("bad")},
					{name: "skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "drive prefixed path",
				entries: []zipSpec{
					{name: "C:skein.exe", data: []byte("bad")},
					{name: "skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "double dot-slash prefix",
				entries: []zipSpec{
					{name: "././skein.exe", data: []byte("v2")},
				},
			},
			{
				name: "symlink entry",
				entries: []zipSpec{
					{name: "skein.exe", data: []byte("v2")},
					{name: "link", data: []byte("/etc/passwd"), mode: fs.ModeSymlink | 0o777},
				},
			},
			{
				name: "duplicate main binary",
				entries: []zipSpec{
					{name: "skein.exe", data: []byte("v2a")},
					{name: "./skein.exe", data: []byte("v2b")},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				target := newTarget(t, true)
				archivePath := filepath.Join(t.TempDir(), "bad.zip")
				buildZipArchive(t, archivePath, tc.entries)

				if _, err := ApplyArchive(archivePath, "", target); err == nil {
					t.Fatalf("expected security rejection for %s", tc.name)
				}
				assertFileContent(t, target.AppPath, "orig-app")
				assertFileContent(t, target.DaemonPath, "orig-daemon")
				assertNoStagingDirs(t, target.InstallDir)
			})
		}
	})

	t.Run("tar.gz security rejections", func(t *testing.T) {
		cases := []struct {
			name    string
			entries []tarSpec
		}{
			{
				name: "symlink",
				entries: []tarSpec{
					{name: "skein", typeflag: tar.TypeReg, data: []byte("v2")},
					{name: "evil-link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
				},
			},
			{
				name: "hardlink",
				entries: []tarSpec{
					{name: "skein", typeflag: tar.TypeReg, data: []byte("v2")},
					{name: "hard", typeflag: tar.TypeLink, linkname: "skein"},
				},
			},
			{
				name: "fifo device",
				entries: []tarSpec{
					{name: "skein", typeflag: tar.TypeReg, data: []byte("v2")},
					{name: "pipe", typeflag: tar.TypeFifo},
				},
			},
			{
				name: "nested dir",
				entries: []tarSpec{
					{name: "bin/", typeflag: tar.TypeDir},
					{name: "skein", typeflag: tar.TypeReg, data: []byte("v2")},
				},
			},
			{
				name: "traversal path",
				entries: []tarSpec{
					{name: "../skein", typeflag: tar.TypeReg, data: []byte("v2")},
				},
			},
			{
				name: "absolute path",
				entries: []tarSpec{
					{name: "/usr/bin/skein", typeflag: tar.TypeReg, data: []byte("v2")},
				},
			},
			{
				name: "duplicate app binary",
				entries: []tarSpec{
					{name: "skein", typeflag: tar.TypeReg, data: []byte("v2a")},
					{name: "./skein", typeflag: tar.TypeReg, data: []byte("v2b")},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				target := newTarget(t, false)
				archivePath := filepath.Join(t.TempDir(), "bad.tar.gz")
				buildTarGzArchive(t, archivePath, tc.entries)

				if _, err := ApplyArchive(archivePath, "", target); err == nil {
					t.Fatalf("expected security rejection for %s", tc.name)
				}
				assertFileContent(t, target.AppPath, "orig-app")
				assertFileContent(t, target.DaemonPath, "orig-daemon")
				assertNoStagingDirs(t, target.InstallDir)
			})
		}
	})

	t.Run("bounded extraction rejects oversized zip and tar.gz bombs", func(t *testing.T) {
		origExtracted := maxExtractedBytes
		origArchive := maxArchiveBytes
		t.Cleanup(func() {
			maxExtractedBytes = origExtracted
			maxArchiveBytes = origArchive
		})
		maxExtractedBytes = 1024

		// Zip exceeding uncompressed limit.
		winTarget := newTarget(t, true)
		zipBomb := filepath.Join(t.TempDir(), "bomb.zip")
		buildZipArchive(t, zipBomb, []zipSpec{
			{name: "skein.exe", data: bytes.Repeat([]byte("A"), 2048)},
		})
		if _, err := ApplyArchive(zipBomb, "", winTarget); err == nil {
			t.Fatal("expected error for oversized zip entry")
		}
		assertFileContent(t, winTarget.AppPath, "orig-app")

		// Tar.gz exceeding uncompressed limit on binary.
		unixTarget := newTarget(t, false)
		tarBomb := filepath.Join(t.TempDir(), "bomb.tar.gz")
		buildTarGzArchive(t, tarBomb, []tarSpec{
			{name: "skein", typeflag: tar.TypeReg, data: bytes.Repeat([]byte("B"), 2048)},
		})
		if _, err := ApplyArchive(tarBomb, "", unixTarget); err == nil {
			t.Fatal("expected error for oversized tar.gz binary")
		}
		assertFileContent(t, unixTarget.AppPath, "orig-app")

		// Tar.gz exceeding decompressed stream cap via non-whitelisted junk file.
		junkBomb := filepath.Join(t.TempDir(), "junk-bomb.tar.gz")
		buildTarGzArchive(t, junkBomb, []tarSpec{
			{name: "junk.txt", typeflag: tar.TypeReg, data: bytes.Repeat([]byte("Z"), 128*1024)},
			{name: "skein", typeflag: tar.TypeReg, data: []byte("v2")},
		})
		if _, err := ApplyArchive(junkBomb, "", unixTarget); err == nil {
			t.Fatal("expected error for oversized decompressed tar.gz stream")
		}
		assertFileContent(t, unixTarget.AppPath, "orig-app")

		// Archive file itself exceeding maxArchiveBytes.
		maxExtractedBytes = origExtracted
		maxArchiveBytes = 64
		if _, err := ApplyArchive(zipBomb, "", winTarget); err == nil {
			t.Fatal("expected error when archive exceeds maxArchiveBytes")
		}
	})
}

func TestApplyArchive_AtomicSwapRollback(t *testing.T) {
	// Test failing at each rename step:
	//   step 1: backup app
	//   step 2: place app
	//   step 3: backup daemon
	//   step 4: place daemon
	for failStep := 1; failStep <= 4; failStep++ {
		t.Run(fmt.Sprintf("fail_at_rename_step_%d", failStep), func(t *testing.T) {
			installDir := t.TempDir()
			appPath := filepath.Join(installDir, "skein.exe")
			daemonPath := filepath.Join(installDir, "skeind.exe")
			mustWriteFile(t, appPath, []byte("orig-app-v1"))
			mustWriteFile(t, daemonPath, []byte("orig-daemon-v1"))

			archivePath := filepath.Join(t.TempDir(), "update.zip")
			buildZipArchive(t, archivePath, []zipSpec{
				{name: "skein.exe", data: []byte("new-app-v2")},
				{name: "skeind.exe", data: []byte("new-daemon-v2")},
			})

			target := InstallTarget{
				AppPath:    appPath,
				InstallDir: installDir,
				DaemonPath: daemonPath,
				Writable:   true,
			}

			origRename := renameFileFn
			t.Cleanup(func() { renameFileFn = origRename })

			var calls int
			renameFileFn = func(oldpath, newpath string) error {
				calls++
				if calls == failStep {
					return errors.New("injected rename failure")
				}
				return origRename(oldpath, newpath)
			}

			if _, err := ApplyArchive(archivePath, "", target); err == nil {
				t.Fatalf("expected error on injected failure at step %d", failStep)
			}

			assertFileContent(t, appPath, "orig-app-v1")
			assertFileContent(t, daemonPath, "orig-daemon-v1")
			assertNoStagingDirs(t, installDir)

			// Ensure no leftover .old-* backup files remain after rollback.
			entries, err := os.ReadDir(installDir)
			if err != nil {
				t.Fatalf("readdir: %v", err)
			}
			for _, e := range entries {
				if isOldBinaryBackupName(e.Name()) {
					t.Fatalf("leftover backup %q after rollback", e.Name())
				}
			}
		})
	}
}

func TestCleanupOldBinaries(t *testing.T) {
	installDir := t.TempDir()
	daemonDir := t.TempDir()

	shouldRemove := []string{
		filepath.Join(installDir, ".skein.old-100-170000"),
		filepath.Join(installDir, ".skein.exe.old-101-170001"),
		filepath.Join(installDir, ".SKEIN.EXE.OLD-102-170002"),
		filepath.Join(installDir, ".skeind.old-103-170003"),
		filepath.Join(daemonDir, ".skeind.exe.old-104-170004"),
		filepath.Join(daemonDir, ".skeind.old-105-170005"),
	}
	shouldKeep := []string{
		filepath.Join(installDir, "skein.exe"),
		filepath.Join(installDir, "skeind.exe"),
		filepath.Join(installDir, "skein.exe.old-123"), // missing leading dot
		filepath.Join(installDir, ".other.old-123"),    // unrelated prefix
		filepath.Join(installDir, ".skein-config"),     // missing .old-
		filepath.Join(installDir, ".skein.old-"),       // empty suffix
		filepath.Join(daemonDir, "skeind"),
		filepath.Join(daemonDir, "icon.icns"),
	}

	for _, p := range append(append([]string(nil), shouldRemove...), shouldKeep...) {
		mustWriteFile(t, p, []byte("data"))
	}
	keepDir := filepath.Join(installDir, ".skein.old-dir")
	mustMkdirAll(t, keepDir)

	CleanupOldBinaries(InstallTarget{
		AppPath:    filepath.Join(installDir, "skein.exe"),
		InstallDir: installDir,
		DaemonPath: filepath.Join(daemonDir, "skeind"),
	})

	for _, p := range shouldRemove {
		if fileExists(p) {
			t.Fatalf("expected backup %q to be removed", p)
		}
	}
	for _, p := range shouldKeep {
		if !fileExists(p) {
			t.Fatalf("expected non-matching file %q to be preserved", p)
		}
	}
	if !dirExists(keepDir) {
		t.Fatalf("expected directory %q not to be removed", keepDir)
	}
}

func TestStopLocalDaemon(t *testing.T) {
	t.Run("missing daemon.json returns nil", func(t *testing.T) {
		homeDir := t.TempDir()
		if err := StopLocalDaemonForRestart(context.Background(), homeDir); err != nil {
			t.Fatalf("expected nil when daemon.json missing, got: %v", err)
		}
	})

	t.Run("authenticated POST /internal/shutdown stops daemon gracefully", func(t *testing.T) {
		homeDir := t.TempDir()
		const secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

		var (
			gotMethod atomic.Value
			gotAuth   atomic.Value
			alive     atomic.Bool
		)
		alive.Store(true)

		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/healthz":
				if !alive.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			case "/internal/shutdown":
				gotMethod.Store(r.Method)
				gotAuth.Store(r.Header.Get("Authorization"))
				w.WriteHeader(http.StatusOK)
				go func() {
					time.Sleep(40 * time.Millisecond)
					alive.Store(false)
					_ = os.Remove(filepath.Join(homeDir, config.DaemonEndpointFileName))
					srv.Close()
				}()
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		listenAddr := strings.TrimPrefix(srv.URL, "http://")
		ep := protocol.DaemonEndpointFile{
			PID:        999999,
			ListenAddr: listenAddr,
			WSURL:      "ws://" + listenAddr + "/ws",
			Token:      secret,
		}
		if err := config.WriteDaemonEndpoint(homeDir, ep); err != nil {
			t.Fatalf("WriteDaemonEndpoint: %v", err)
		}

		if err := StopLocalDaemonForRestart(context.Background(), homeDir); err != nil {
			t.Fatalf("StopLocalDaemonForRestart failed: %v", err)
		}
		if gotMethod.Load() != http.MethodPost {
			t.Fatalf("shutdown method = %v, want POST", gotMethod.Load())
		}
		if gotAuth.Load() != "Bearer "+secret {
			t.Fatalf("Authorization = %v, want Bearer <secret>", gotAuth.Load())
		}
	})

	t.Run("handles WSURL when ListenAddr is empty", func(t *testing.T) {
		var alive atomic.Bool
		alive.Store(true)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/healthz":
				if !alive.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			case "/internal/shutdown":
				alive.Store(false)
				w.WriteHeader(http.StatusNoContent)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		ep := protocol.DaemonEndpointFile{
			WSURL: "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws",
			Token: "tok",
		}
		if err := StopLocalDaemonAtEndpoint(context.Background(), ep, ""); err != nil {
			t.Fatalf("StopLocalDaemonAtEndpoint failed: %v", err)
		}
	})

	t.Run("refuses non-loopback host before sending token", func(t *testing.T) {
		for _, addr := range []string{
			"192.168.1.50:49280",
			"evil.example.com:49280",
			"0.0.0.0:49280",
			"https://127.0.0.1:49280",
		} {
			ep := protocol.DaemonEndpointFile{
				ListenAddr: addr,
				Token:      "super-secret-token",
			}
			if err := StopLocalDaemonAtEndpoint(context.Background(), ep, ""); err == nil {
				t.Fatalf("expected error for non-loopback/invalid address %q", addr)
			}
		}
	})

	t.Run("legacy 404 and 405 fallback invokes platform terminator and cleans stale daemon.json", func(t *testing.T) {
		for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
			t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
				homeDir := t.TempDir()
				const fakePID = 424242
				var alive atomic.Bool
				alive.Store(true)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/healthz":
						if !alive.Load() {
							w.WriteHeader(http.StatusServiceUnavailable)
							return
						}
						w.WriteHeader(http.StatusOK)
					case "/internal/shutdown":
						w.WriteHeader(status)
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer srv.Close()

				listenAddr := strings.TrimPrefix(srv.URL, "http://")
				ep := protocol.DaemonEndpointFile{
					PID:        fakePID,
					ListenAddr: listenAddr,
					Token:      "legacy-token",
				}
				if err := config.WriteDaemonEndpoint(homeDir, ep); err != nil {
					t.Fatalf("WriteDaemonEndpoint: %v", err)
				}

				origTerm := terminateLocalDaemonProcessFn
				t.Cleanup(func() { terminateLocalDaemonProcessFn = origTerm })

				var mu sync.Mutex
				var terminatedPIDs []int
				terminateLocalDaemonProcessFn = func(_ context.Context, pid int) error {
					mu.Lock()
					terminatedPIDs = append(terminatedPIDs, pid)
					mu.Unlock()
					alive.Store(false)
					return nil
				}

				if err := StopLocalDaemonAtEndpoint(context.Background(), ep, homeDir); err != nil {
					t.Fatalf("StopLocalDaemonAtEndpoint legacy fallback failed: %v", err)
				}

				mu.Lock()
				got := append([]int(nil), terminatedPIDs...)
				mu.Unlock()
				if len(got) != 1 || got[0] != fakePID {
					t.Fatalf("terminated PIDs = %v, want [%d]", got, fakePID)
				}
				if fileExists(filepath.Join(homeDir, config.DaemonEndpointFileName)) {
					t.Fatal("expected stale daemon.json to be removed after legacy fallback termination")
				}
			})
		}
	})

	t.Run("legacy 404 refuses to terminate current process PID or non-positive PID", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		origTerm := terminateLocalDaemonProcessFn
		t.Cleanup(func() { terminateLocalDaemonProcessFn = origTerm })
		called := false
		terminateLocalDaemonProcessFn = func(_ context.Context, _ int) error {
			called = true
			return nil
		}

		for _, pid := range []int{0, -5, os.Getpid()} {
			ep := protocol.DaemonEndpointFile{
				PID:        pid,
				ListenAddr: strings.TrimPrefix(srv.URL, "http://"),
				Token:      "tok",
			}
			if err := StopLocalDaemonAtEndpoint(context.Background(), ep, ""); err == nil {
				t.Fatalf("expected error for unsafe PID %d", pid)
			}
			if called {
				t.Fatalf("terminateLocalDaemonProcessFn must not be called for PID %d", pid)
			}
		}
	})

	t.Run("401 unauthorized returns error without terminating process", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		origTerm := terminateLocalDaemonProcessFn
		t.Cleanup(func() { terminateLocalDaemonProcessFn = origTerm })
		called := false
		terminateLocalDaemonProcessFn = func(_ context.Context, _ int) error {
			called = true
			return nil
		}

		ep := protocol.DaemonEndpointFile{
			PID:        424242,
			ListenAddr: strings.TrimPrefix(srv.URL, "http://"),
			Token:      "wrong",
		}
		if err := StopLocalDaemonAtEndpoint(context.Background(), ep, ""); err == nil {
			t.Fatal("expected error on 401")
		}
		if called {
			t.Fatal("must not fall back to process kill on 401")
		}
	})

	t.Run("already-dead daemon cleans up stale daemon.json", func(t *testing.T) {
		homeDir := t.TempDir()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		addr := strings.TrimPrefix(srv.URL, "http://")
		srv.Close() // Now guaranteed closed & unreachable.

		ep := protocol.DaemonEndpointFile{
			PID:        999998,
			ListenAddr: addr,
			Token:      "stale-token",
		}
		if err := config.WriteDaemonEndpoint(homeDir, ep); err != nil {
			t.Fatalf("WriteDaemonEndpoint: %v", err)
		}
		if err := StopLocalDaemonForRestart(context.Background(), homeDir); err != nil {
			t.Fatalf("expected nil for already-dead daemon, got: %v", err)
		}
		if fileExists(filepath.Join(homeDir, config.DaemonEndpointFileName)) {
			t.Fatal("expected stale daemon.json to be removed")
		}
	})
}

type zipSpec struct {
	name string
	data []byte
	mode fs.FileMode
}

func buildZipArchive(t *testing.T, path string, entries []zipSpec) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o755)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip CreateHeader(%q): %v", e.name, err)
		}
		if len(e.data) > 0 {
			if _, err := w.Write(e.data); err != nil {
				t.Fatalf("zip write(%q): %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	mustWriteFile(t, path, buf.Bytes())
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

type tarSpec struct {
	name     string
	typeflag byte
	linkname string
	data     []byte
}

func buildTarGzArchive(t *testing.T, path string, entries []tarSpec) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: tf,
			Linkname: e.linkname,
			Mode:     0o755,
			Size:     int64(len(e.data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar WriteHeader(%q): %v", e.name, err)
		}
		if len(e.data) > 0 && (tf == tar.TypeReg || tf == tar.TypeRegA) {
			if _, err := tw.Write(e.data); err != nil {
				t.Fatalf("tar Write(%q): %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	mustWriteFile(t, path, buf.Bytes())
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

func mustWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", dir, err)
	}
}

func evalCleanPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("file %q content = %q, want %q", path, string(got), want)
	}
}

func assertNoStagingDirs(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %q: %v", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".skein-update-stage-") {
			t.Fatalf("leftover staging dir %q in %q", e.Name(), dir)
		}
	}
}

func TestApplyArchive_MacOSBundleMetadataAndRollback(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }

	t.Run("replaces binaries and bundle metadata cleanly with zero stray files", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		appPath := filepath.Join(macOSDir, "skein")
		daemonPath := filepath.Join(resourcesDir, "skeind")
		infoPlistPath := filepath.Join(bundle, "Contents", "Info.plist")
		iconPath := filepath.Join(resourcesDir, "AppIcon.icns")
		codeResPath := filepath.Join(bundle, "Contents", "_CodeSignature", "CodeResources")

		mustWriteFile(t, appPath, []byte("skein-v1"))
		mustWriteFile(t, daemonPath, []byte("skeind-v1"))
		mustWriteFile(t, infoPlistPath, []byte("<plist>v1</plist>"))
		mustWriteFile(t, iconPath, []byte("icns-v1"))

		target, err := ResolveInstallTargetForExe(appPath, "darwin", noEnv)
		if err != nil || !target.CanSelfUpdate() {
			t.Fatalf("ResolveInstallTargetForExe = (%+v, %v), want updatable", target, err)
		}

		// Archive 1: upgrades a legacy bundle lacking Contents/_CodeSignature.
		archive1 := filepath.Join(t.TempDir(), "skein-darwin-v2.tar.gz")
		sha1 := buildTarGzArchive(t, archive1, []tarSpec{
			{name: "skein", data: []byte("skein-v2")},
			{name: "skeind", data: []byte("skeind-v2")},
			{name: "Info.plist", data: []byte("<plist>v2</plist>")},
			{name: "AppIcon.icns", data: []byte("icns-v2")},
			{name: "CodeResources", data: []byte("<plist>code-resources-v2</plist>")},
		})
		res1, err := ApplyArchive(archive1, sha1, target)
		if err != nil {
			t.Fatalf("ApplyArchive v2 failed: %v", err)
		}
		if !res1.AppReplaced || !res1.DaemonReplaced || !res1.BundleMetadataReplaced {
			t.Fatalf("unexpected ApplyResult v2: %+v", res1)
		}
		if len(res1.BackupPaths) != 0 {
			t.Fatalf("expected no lingering backup paths, got %v", res1.BackupPaths)
		}

		assertFileContent(t, appPath, "skein-v2")
		assertFileContent(t, daemonPath, "skeind-v2")
		assertFileContent(t, infoPlistPath, "<plist>v2</plist>")
		assertFileContent(t, iconPath, "icns-v2")
		assertFileContent(t, codeResPath, "<plist>code-resources-v2</plist>")

		if runtime.GOOS != "windows" {
			if info, err := os.Stat(appPath); err != nil || info.Mode().Perm() != 0o755 {
				t.Fatalf("skein perm = %v (err=%v), want 0755", info.Mode().Perm(), err)
			}
			if info, err := os.Stat(codeResPath); err != nil || info.Mode().Perm() != 0o644 {
				t.Fatalf("CodeResources perm = %v (err=%v), want 0644", info.Mode().Perm(), err)
			}
			if info, err := os.Stat(infoPlistPath); err != nil || info.Mode().Perm() != 0o644 {
				t.Fatalf("Info.plist perm = %v (err=%v), want 0644", info.Mode().Perm(), err)
			}
		}

		// Archive 2: subsequent OTA update swaps existing CodeResources cleanly.
		archive2 := filepath.Join(t.TempDir(), "skein-darwin-v3.tar.gz")
		sha2 := buildTarGzArchive(t, archive2, []tarSpec{
			{name: "skein", data: []byte("skein-v3")},
			{name: "skeind", data: []byte("skeind-v3")},
			{name: "Info.plist", data: []byte("<plist>v3</plist>")},
			{name: "AppIcon.icns", data: []byte("icns-v3")},
			{name: "CodeResources", data: []byte("<plist>code-resources-v3</plist>")},
		})
		res2, err := ApplyArchive(archive2, sha2, target)
		if err != nil {
			t.Fatalf("ApplyArchive v3 failed: %v", err)
		}
		if !res2.BundleMetadataReplaced {
			t.Fatalf("expected BundleMetadataReplaced=true on v3")
		}
		assertFileContent(t, codeResPath, "<plist>code-resources-v3</plist>")

		// Verify zero stray backup or staging entries exist anywhere inside skein.app.
		err = filepath.WalkDir(bundle, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			base := d.Name()
			if strings.HasPrefix(base, ".skein-update-stage-") || strings.HasPrefix(base, ".backup-") || strings.Contains(base, ".old-") {
				t.Errorf("stray updater file left inside signed bundle: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk bundle: %v", err)
		}

		// Legacy archive without metadata leaves existing Info.plist / CodeResources untouched.
		legacyArchive := filepath.Join(t.TempDir(), "skein-darwin-legacy.tar.gz")
		legacySHA := buildTarGzArchive(t, legacyArchive, []tarSpec{
			{name: "skein", data: []byte("skein-legacy")},
			{name: "skeind", data: []byte("skeind-legacy")},
		})
		resLegacy, err := ApplyArchive(legacyArchive, legacySHA, target)
		if err != nil {
			t.Fatalf("ApplyArchive legacy failed: %v", err)
		}
		if resLegacy.BundleMetadataReplaced {
			t.Fatalf("expected BundleMetadataReplaced=false for legacy archive")
		}
		assertFileContent(t, appPath, "skein-legacy")
		assertFileContent(t, infoPlistPath, "<plist>v3</plist>")
		assertFileContent(t, codeResPath, "<plist>code-resources-v3</plist>")
	})

	t.Run("rolls back all binaries, metadata, and newly created _CodeSignature dir on failure", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		appPath := filepath.Join(macOSDir, "skein")
		daemonPath := filepath.Join(resourcesDir, "skeind")
		infoPlistPath := filepath.Join(bundle, "Contents", "Info.plist")
		iconPath := filepath.Join(resourcesDir, "AppIcon.icns")
		codeSigDir := filepath.Join(bundle, "Contents", "_CodeSignature")

		mustWriteFile(t, appPath, []byte("skein-orig"))
		mustWriteFile(t, daemonPath, []byte("skeind-orig"))
		mustWriteFile(t, infoPlistPath, []byte("<plist>orig</plist>"))
		mustWriteFile(t, iconPath, []byte("icns-orig"))

		target, err := ResolveInstallTargetForExe(appPath, "darwin", noEnv)
		if err != nil || !target.CanSelfUpdate() {
			t.Fatalf("ResolveInstallTargetForExe = (%+v, %v), want updatable", target, err)
		}

		archivePath := filepath.Join(t.TempDir(), "skein-darwin-fail.tar.gz")
		archiveSHA := buildTarGzArchive(t, archivePath, []tarSpec{
			{name: "skein", data: []byte("skein-new")},
			{name: "skeind", data: []byte("skeind-new")},
			{name: "Info.plist", data: []byte("<plist>new</plist>")},
			{name: "AppIcon.icns", data: []byte("icns-new")},
			{name: "CodeResources", data: []byte("<plist>new-res</plist>")},
		})

		origRename := renameFileFn
		defer func() { renameFileFn = origRename }()
		renameFileFn = func(oldPath, newPath string) error {
			if filepath.Base(newPath) == bundleMetaCodeResources {
				return errors.New("injected code_resources placement failure")
			}
			return origRename(oldPath, newPath)
		}

		if _, err := ApplyArchive(archivePath, archiveSHA, target); err == nil {
			t.Fatal("expected ApplyArchive to fail when CodeResources placement fails")
		}

		assertFileContent(t, appPath, "skein-orig")
		assertFileContent(t, daemonPath, "skeind-orig")
		assertFileContent(t, infoPlistPath, "<plist>orig</plist>")
		assertFileContent(t, iconPath, "icns-orig")
		if dirExists(codeSigDir) {
			t.Fatalf("expected newly created %q to be removed on rollback", codeSigDir)
		}
		assertNoStagingDirs(t, macOSDir)
	})

	t.Run("non-bundle target ignores macOS bundle metadata entries", func(t *testing.T) {
		dir := t.TempDir()
		appPath := filepath.Join(dir, "skein")
		daemonPath := filepath.Join(dir, "skeind")
		mustWriteFile(t, appPath, []byte("linux-app-v1"))
		mustWriteFile(t, daemonPath, []byte("linux-daemon-v1"))

		target, err := ResolveInstallTargetForExe(appPath, "linux", noEnv)
		if err != nil || !target.CanSelfUpdate() {
			t.Fatalf("ResolveInstallTargetForExe = (%+v, %v), want updatable", target, err)
		}

		archivePath := filepath.Join(t.TempDir(), "skein-non-bundle.tar.gz")
		archiveSHA := buildTarGzArchive(t, archivePath, []tarSpec{
			{name: "skein", data: []byte("linux-app-v2")},
			{name: "skeind", data: []byte("linux-daemon-v2")},
			{name: "Info.plist", data: []byte("<plist>ignored</plist>")},
			{name: "CodeResources", data: []byte("<plist>ignored</plist>")},
		})
		res, err := ApplyArchive(archivePath, archiveSHA, target)
		if err != nil {
			t.Fatalf("ApplyArchive failed: %v", err)
		}
		if res.BundleMetadataReplaced {
			t.Fatalf("expected BundleMetadataReplaced=false for non-bundle target")
		}
		assertFileContent(t, appPath, "linux-app-v2")
		assertFileContent(t, daemonPath, "linux-daemon-v2")
		if fileExists(filepath.Join(dir, "Info.plist")) || fileExists(filepath.Join(dir, "CodeResources")) {
			t.Fatalf("non-bundle target must not materialize macOS metadata entries")
		}
	})

	t.Run("rejects duplicate CodeResources entry inside bundle archive", func(t *testing.T) {
		root := t.TempDir()
		bundle := filepath.Join(root, "skein.app")
		macOSDir := filepath.Join(bundle, "Contents", "MacOS")
		resourcesDir := filepath.Join(bundle, "Contents", "Resources")
		mustMkdirAll(t, macOSDir)
		mustMkdirAll(t, resourcesDir)

		appPath := filepath.Join(macOSDir, "skein")
		mustWriteFile(t, appPath, []byte("skein-orig"))

		target, err := ResolveInstallTargetForExe(appPath, "darwin", noEnv)
		if err != nil || !target.CanSelfUpdate() {
			t.Fatalf("ResolveInstallTargetForExe = (%+v, %v), want updatable", target, err)
		}

		archivePath := filepath.Join(t.TempDir(), "dup-coderes.tar.gz")
		archiveSHA := buildTarGzArchive(t, archivePath, []tarSpec{
			{name: "skein", data: []byte("skein-v2")},
			{name: "CodeResources", data: []byte("first")},
			{name: "CodeResources", data: []byte("second")},
		})
		if _, err := ApplyArchive(archivePath, archiveSHA, target); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate CodeResources error, got %v", err)
		}
		assertFileContent(t, appPath, "skein-orig")
	})
}
