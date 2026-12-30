package daemon_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWebOTAUpdateProvider_CheckChunkCacheAndFiltering(t *testing.T) {
	macPayload := bytes.Repeat([]byte("SKEIN-MAC-TAR-GZ-"), 4096) // ~68 KiB (multi-chunk)
	macSum := sha256.Sum256(macPayload)
	macSHA := hex.EncodeToString(macSum[:])

	apkPayload := []byte("SKEIN-ANDROID-APK-PAYLOAD-v2")
	apkSum := sha256.Sum256(apkPayload)
	apkSHA := hex.EncodeToString(apkSum[:])

	var (
		manifestHits atomic.Int32
		macHits      atomic.Int32
		etag         = `"v0.1.42-etag"`
	)

	otaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			manifestHits.Add(1)
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", etag)
			doc := map[string]any{
				"schema_version": 1,
				"updated_at":     "2026-12-30T10:00:00Z",
				"latest_version": "0.1.42",
				"platforms": map[string]any{
					"desktop-darwin-arm64": map[string]any{
						"target":       "desktop-darwin-arm64",
						"release_id":   "desktop-darwin-arm64-release-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"file_name":    "skein-desktop-darwin-arm64-0.1.42-42.tar.gz",
						"rel_path":     "releases/skein-desktop-darwin-arm64-0.1.42-42.tar.gz",
						"size_bytes":   len(macPayload),
						"sha256":       macSHA,
						"git_commit":   "abc1234",
						"built_at":     "2026-12-30T10:00:00Z",
						"notes":        "macOS OTA release",
					},
					"android": map[string]any{
						"target":       "android",
						"release_id":   "android-release-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"file_name":    "skein-android-release-0.1.42-42.apk",
						"rel_path":     "releases/skein-android-release-0.1.42-42.apk",
						"size_bytes":   len(apkPayload),
						"sha256":       apkSHA,
					},
					"ios": map[string]any{
						"target":       "ios",
						"release_id":   "ios-tf-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"external_url": "https://testflight.apple.com/join/EXAMPLE",
					},
					// Web-portal-only installer targets must be filtered out of in-app releases.
					"macos-dmg-arm64": map[string]any{
						"target":       "macos-dmg-arm64",
						"release_id":   "macos-dmg-arm64-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"file_name":    "skein-0.1.42-arm64.dmg",
						"rel_path":     "releases/skein-0.1.42-arm64.dmg",
						"size_bytes":   100,
						"sha256":       macSHA,
					},
					"windows-setup-amd64": map[string]any{
						"target":       "windows-setup-amd64",
						"release_id":   "windows-setup-amd64-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"file_name":    "skein-setup-0.1.42-amd64.exe",
						"rel_path":     "releases/skein-setup-0.1.42-amd64.exe",
						"size_bytes":   100,
						"sha256":       macSHA,
					},
				},
			}
			_ = json.NewEncoder(w).Encode(doc)

		case "/releases/skein-desktop-darwin-arm64-0.1.42-42.tar.gz":
			macHits.Add(1)
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(macPayload)

		case "/releases/skein-android-release-0.1.42-42.apk":
			_, _ = w.Write(apkPayload)

		default:
			http.NotFound(w, r)
		}
	}))
	defer otaSrv.Close()

	srv := startUpdateTestServer(t, daemon.Config{
		UpdatesDir:       filepath.Join(t.TempDir(), "empty-updates"),
		UpdatesURL:       otaSrv.URL,
		UpdatesURLPinned: true,
	})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. app.update_check lists canonical targets only and exposes updates_url.
	var checkRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             protocol.UpdateTargetDesktopDarwinARM64,
		CurrentVersionName: "0.1.41",
		CurrentVersionCode: 41,
	}, &checkRes); err != nil {
		t.Fatalf("app.update_check: %v", err)
	}
	if !checkRes.Available || checkRes.Release == nil {
		t.Fatalf("expected desktop-darwin-arm64 update available, got %+v", checkRes)
	}
	if checkRes.Source != protocol.UpdateSourceExternalManifest {
		t.Fatalf("Source = %q, want %q", checkRes.Source, protocol.UpdateSourceExternalManifest)
	}
	if checkRes.UpdatesURL != otaSrv.URL {
		t.Fatalf("UpdatesURL = %q, want %q", checkRes.UpdatesURL, otaSrv.URL)
	}
	if len(checkRes.Releases) != 3 {
		t.Fatalf("expected 3 canonical releases (android, desktop-darwin-arm64, ios), got %d: %+v", len(checkRes.Releases), checkRes.Releases)
	}
	if checkRes.Release.Source != protocol.UpdateSourceExternalManifest || checkRes.Release.VersionName != "0.1.42" {
		t.Fatalf("unexpected matched release: %+v", checkRes.Release)
	}

	// 2. Second check uses ETag 304 seamlessly and keeps the same releases.
	var checkRes2 protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             protocol.UpdateTargetDesktopDarwinARM64,
		CurrentVersionName: "0.1.41",
		CurrentVersionCode: 41,
	}, &checkRes2); err != nil {
		t.Fatalf("second app.update_check: %v", err)
	}
	if !checkRes2.Available || checkRes2.Release == nil || checkRes2.Release.ReleaseID != checkRes.Release.ReleaseID {
		t.Fatalf("expected identical release after ETag 304, got %+v", checkRes2)
	}

	// 3. Stream artifact across multiple chunks via app.update_chunk and verify single HTTP download + exact bytes.
	var assembled bytes.Buffer
	var offset int64
	for {
		var chunk protocol.AppUpdateChunkResult
		if err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
			Target:    protocol.UpdateTargetDesktopDarwinARM64,
			ReleaseID: checkRes.Release.ReleaseID,
			Offset:    offset,
			MaxBytes:  protocol.MinUpdateChunkBytes, // 16 KiB -> forces multiple chunks
		}, &chunk); err != nil {
			t.Fatalf("app.update_chunk offset=%d: %v", offset, err)
		}
		raw, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
		if err != nil {
			t.Fatalf("decode chunk: %v", err)
		}
		assembled.Write(raw)
		offset += int64(len(raw))
		if chunk.EOF {
			break
		}
	}
	if !bytes.Equal(assembled.Bytes(), macPayload) {
		t.Fatalf("reassembled OTA payload mismatch: got %d bytes, want %d bytes", assembled.Len(), len(macPayload))
	}
	if got := macHits.Load(); got != 1 {
		t.Fatalf("expected OTA artifact HTTP endpoint hit exactly once (disk cached), got %d hits", got)
	}
	if manifestHits.Load() < 2 {
		t.Fatalf("expected at least 2 manifest requests (initial + ETag check), got %d", manifestHits.Load())
	}
}

func TestWebOTAUpdateProvider_CompositePrecedenceAndOfflineFallback(t *testing.T) {
	updatesDir := filepath.Join(t.TempDir(), "local-updates")

	// Local directory hosts android v0.1.41 (older than OTA) and desktop-linux-amd64 v0.1.42 (equal to OTA).
	localApk := []byte("LOCAL-ANDROID-41")
	localApkSHA, localApkSize := writeTestArtifact(t, updatesDir, "skein-android-0.1.41.apk", localApk)
	localLinux := []byte("LOCAL-LINUX-42")
	localLinuxSHA, localLinuxSize := writeTestArtifact(t, updatesDir, "skein-linux-0.1.42.tar.gz", localLinux)

	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      "android",
				ReleaseID:   "local-android-41",
				VersionName: "0.1.41",
				VersionCode: 41,
				FileName:    "skein-android-0.1.41.apk",
				SizeBytes:   localApkSize,
				SHA256:      localApkSHA,
			},
			"desktop-linux-amd64": {
				Target:      "desktop-linux-amd64",
				ReleaseID:   "local-linux-42",
				VersionName: "0.1.42",
				VersionCode: 42,
				FileName:    "skein-linux-0.1.42.tar.gz",
				SizeBytes:   localLinuxSize,
				SHA256:      localLinuxSHA,
			},
		},
	})

	otaApk := []byte("OTA-ANDROID-43")
	otaApkSum := sha256.Sum256(otaApk)
	otaApkSHA := hex.EncodeToString(otaApkSum[:])

	otaLinux := []byte("OTA-LINUX-42")
	otaLinuxSum := sha256.Sum256(otaLinux)
	otaLinuxSHA := hex.EncodeToString(otaLinuxSum[:])

	otaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema_version": 1,
				"platforms": map[string]any{
					"android": map[string]any{
						"target":       "android",
						"release_id":   "ota-android-43",
						"version_name": "0.1.43",
						"version_code": 43,
						"file_name":    "skein-android-0.1.43.apk",
						"rel_path":     "releases/skein-android-0.1.43.apk",
						"size_bytes":   len(otaApk),
						"sha256":       otaApkSHA,
					},
					"desktop-linux-amd64": map[string]any{
						"target":       "desktop-linux-amd64",
						"release_id":   "ota-linux-42",
						"version_name": "0.1.42",
						"version_code": 42,
						"file_name":    "skein-linux-0.1.42.tar.gz",
						"rel_path":     "releases/skein-linux-0.1.42.tar.gz",
						"size_bytes":   len(otaLinux),
						"sha256":       otaLinuxSHA,
					},
				},
			})
		case "/releases/skein-android-0.1.43.apk":
			_, _ = w.Write(otaApk)
		case "/releases/skein-linux-0.1.42.tar.gz":
			_, _ = w.Write(otaLinux)
		default:
			http.NotFound(w, r)
		}
	}))

	srv := startUpdateTestServer(t, daemon.Config{
		UpdatesDir:       updatesDir,
		UpdatesURL:       otaSrv.URL,
		UpdatesURLPinned: true,
	})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var res protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{}, &res); err != nil {
		t.Fatalf("app.update_check: %v", err)
	}
	byTarget := map[string]protocol.AppUpdateRelease{}
	for _, rel := range res.Releases {
		byTarget[rel.Target] = rel
	}
	// Newer OTA android wins over older local android.
	if got := byTarget["android"]; got.ReleaseID != "ota-android-43" || got.Source != protocol.UpdateSourceExternalManifest {
		t.Fatalf("android release = %+v, want ota-android-43", got)
	}
	// Equal version tie goes to local daemon directory.
	if got := byTarget["desktop-linux-amd64"]; got.ReleaseID != "local-linux-42" || got.Source != protocol.UpdateSourceDaemon {
		t.Fatalf("linux release = %+v, want local-linux-42", got)
	}

	// Verify chunk routing serves OTA android and local linux from their respective providers.
	var androidChunk protocol.AppUpdateChunkResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "ota-android-43",
		Offset:    0,
	}, &androidChunk); err != nil {
		t.Fatalf("chunk ota android: %v", err)
	}
	if b, _ := base64.StdEncoding.DecodeString(androidChunk.DataBase64); !bytes.Equal(b, otaApk) {
		t.Fatalf("ota android bytes = %q, want %q", string(b), string(otaApk))
	}

	var linuxChunk protocol.AppUpdateChunkResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "desktop-linux-amd64",
		ReleaseID: "local-linux-42",
		Offset:    0,
	}, &linuxChunk); err != nil {
		t.Fatalf("chunk local linux: %v", err)
	}
	if b, _ := base64.StdEncoding.DecodeString(linuxChunk.DataBase64); !bytes.Equal(b, localLinux) {
		t.Fatalf("local linux bytes = %q, want %q", string(b), string(localLinux))
	}

	// Shut down LAN OTA server -> local releases still served cleanly without error!
	otaSrv.Close()
	var fallbackRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{}, &fallbackRes); err != nil {
		t.Fatalf("expected graceful fallback to local releases when OTA server offline, got err: %v", err)
	}
	if len(fallbackRes.Releases) != 2 {
		t.Fatalf("expected 2 local releases on OTA offline fallback, got %d", len(fallbackRes.Releases))
	}
}

func TestWebOTAUpdateProvider_SecurityChecksumAndPathTraversal(t *testing.T) {
	goodPayload := []byte("GOOD-PAYLOAD")
	goodSum := sha256.Sum256(goodPayload)
	goodSHA := hex.EncodeToString(goodSum[:])

	tamperedPayload := []byte("EVIL-PAYLOAD") // same length as goodPayload!

	otaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema_version": 1,
				"platforms": map[string]any{
					// Unsafe traversal rel_path -> skipped
					"android": map[string]any{
						"target":       "android",
						"release_id":   "bad-traversal",
						"version_name": "0.1.99",
						"version_code": 99,
						"file_name":    "evil.apk",
						"rel_path":     "../../etc/passwd",
						"size_bytes":   len(goodPayload),
						"sha256":       goodSHA,
					},
					// Unsafe cross-origin rel_path -> skipped
					"desktop-linux-amd64": map[string]any{
						"target":       "desktop-linux-amd64",
						"release_id":   "bad-cross-origin",
						"version_name": "0.1.99",
						"version_code": 99,
						"file_name":    "evil.tar.gz",
						"rel_path":     "http://169.254.169.254/latest/meta-data",
						"size_bytes":   len(goodPayload),
						"sha256":       goodSHA,
					},
					// Valid manifest entry whose server serves tampered bytes -> ReadChunk must reject checksum mismatch
					"desktop-darwin-arm64": map[string]any{
						"target":       "desktop-darwin-arm64",
						"release_id":   "tampered-mac",
						"version_name": "0.1.99",
						"version_code": 99,
						"file_name":    "skein-mac.tar.gz",
						"rel_path":     "releases/skein-mac.tar.gz",
						"size_bytes":   len(goodPayload),
						"sha256":       goodSHA,
					},
				},
			})
		case "/releases/skein-mac.tar.gz":
			_, _ = w.Write(tamperedPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer otaSrv.Close()

	srv := startUpdateTestServer(t, daemon.Config{
		UpdatesDir:       filepath.Join(t.TempDir(), "empty"),
		UpdatesURL:       otaSrv.URL,
		UpdatesURLPinned: true,
	})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var checkRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{}, &checkRes); err != nil {
		t.Fatalf("app.update_check: %v", err)
	}
	if len(checkRes.Releases) != 1 || checkRes.Releases[0].Target != "desktop-darwin-arm64" {
		t.Fatalf("expected unsafe traversal/cross-origin entries filtered, got %+v", checkRes.Releases)
	}

	var chunk protocol.AppUpdateChunkResult
	err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "desktop-darwin-arm64",
		ReleaseID: "tampered-mac",
		Offset:    0,
	}, &chunk)
	if err == nil {
		t.Fatalf("expected checksum mismatch error for tampered OTA artifact, got nil")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrUpdateChecksumMismatch {
		t.Fatalf("expected %s error, got: %v", protocol.ErrUpdateChecksumMismatch, err)
	}
}

func TestWebOTAUpdateProvider_ConfigHotReloadAndWatcherPush(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	var (
		mu      sync.Mutex
		version = "0.1.41"
		code    = 41
	)
	payload := []byte("WATCHER-MAC-TAR-GZ")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	otaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version.json" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		v, c := version, code
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema_version": 1,
			"platforms": map[string]any{
				"desktop-darwin-arm64": map[string]any{
					"target":       "desktop-darwin-arm64",
					"release_id":   fmt.Sprintf("mac-%d", c),
					"version_name": v,
					"version_code": c,
					"file_name":    "skein-mac.tar.gz",
					"rel_path":     "releases/skein-mac.tar.gz",
					"size_bytes":   len(payload),
					"sha256":       sha,
				},
			},
		})
	}))
	defer otaSrv.Close()

	// Start with NO updates_url configured.
	srv := startUpdateTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		UpdatesDir:         filepath.Join(homeDir, "updates"),
		UpdatePollInterval: 40 * time.Millisecond,
	})
	if srv.UpdatesURL() != "" {
		t.Fatalf("expected empty initial UpdatesURL, got %q", srv.UpdatesURL())
	}

	notifCh := make(chan protocol.AppUpdateAvailablePayload, 8)
	rpcConn := dialAdminUpdateRPC(t, srv, func(method string, params json.RawMessage) {
		if method == protocol.NotifyAppUpdateAvailable {
			var p protocol.AppUpdateAvailablePayload
			if err := json.Unmarshal(params, &p); err == nil {
				select {
				case notifCh <- p:
				default:
				}
			}
		}
	})

	// Dynamically write daemon.updates_url into config.toml without restarting skeind!
	cfgContent := fmt.Sprintf("[daemon]\nupdates_url = %q\n", otaSrv.URL)
	if err := os.WriteFile(filepath.Join(homeDir, config.ConfigFileName), []byte(cfgContent), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var refreshRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateRefresh, map[string]any{}, &refreshRes); err != nil {
		t.Fatalf("app.update_refresh after config.toml edit: %v", err)
	}
	if refreshRes.UpdatesURL != otaSrv.URL || len(refreshRes.Releases) != 1 || refreshRes.Releases[0].VersionName != "0.1.41" {
		t.Fatalf("expected hot-reloaded OTA release v0.1.41, got %+v", refreshRes)
	}

	// Publish v0.1.42 on the LAN OTA server and verify background watcher pushes app.update_available automatically.
	mu.Lock()
	version = "0.1.42"
	code = 42
	mu.Unlock()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case p := <-notifCh:
			if p.UpdatesURL == otaSrv.URL && len(p.Releases) == 1 && p.Releases[0].VersionName == "0.1.42" {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for background watcher app.update_available push of v0.1.42")
		}
	}
}

func TestConfigValidatesDaemonUpdatesURL(t *testing.T) {
	homeDir := t.TempDir()
	badCfg := "[daemon]\nupdates_url = \"ftp://user:pass@192.168.31.9:8091\"\n"
	if err := os.WriteFile(filepath.Join(homeDir, config.ConfigFileName), []byte(badCfg), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	_, diags, err := config.NewManager(homeDir)
	if err == nil || len(diags) == 0 || diags[0].Code != config.DiagCodeInvalidURL {
		t.Fatalf("expected %s diagnostic for bad updates_url, got diags=%+v err=%v", config.DiagCodeInvalidURL, diags, err)
	}

	goodCfg := "[daemon]\nupdates_url = \"http://192.168.31.9:8091/\"\n"
	if err := os.WriteFile(filepath.Join(homeDir, config.ConfigFileName), []byte(goodCfg), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	mgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("expected valid updates_url, got diags=%+v err=%v", diags, err)
	}
	if got := mgr.Current().Config.Daemon.UpdatesURL; got != "http://192.168.31.9:8091" {
		t.Fatalf("normalized UpdatesURL = %q, want http://192.168.31.9:8091", got)
	}
}
