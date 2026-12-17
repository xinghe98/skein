package daemon_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func startUpdateTestServer(t *testing.T, cfg daemon.Config) *daemon.Server {
	t.Helper()
	if cfg.HomeDir == "" {
		cfg.HomeDir = filepath.Join(t.TempDir(), "home")
	}
	if cfg.HostID == "" {
		cfg.HostID = "host-update-test"
	}
	if cfg.HostName == "" {
		cfg.HostName = "update-box"
	}
	cfg.DisableAutoWSS = true
	cfg.SkipCatalogPrewarm = true

	srv, err := daemon.NewServer(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return srv
}

func dialAdminUpdateRPC(
	t *testing.T,
	srv *daemon.Server,
	onNotify func(method string, params json.RawMessage),
) *client.RPCConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       srv.LocalToken(),
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial: %v", err)
	}
	rpcConn := client.NewRPCConn(stream, onNotify, nil)
	t.Cleanup(func() { _ = rpcConn.Close() })

	var hs protocol.AuthHandshakeResponse
	if err := rpcConn.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         srv.LocalToken(),
		ClientName:    "update-test-client",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs); err != nil {
		t.Fatalf("auth.handshake: %v", err)
	}
	return rpcConn
}

func writeTestArtifact(t *testing.T, dir, fileName string, payload []byte) (string, int64) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	fullPath := filepath.Join(dir, fileName)
	if err := os.WriteFile(fullPath, payload, 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", fullPath, err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), int64(len(payload))
}

func writeTestManifest(t *testing.T, dir string, manifest protocol.AppUpdateManifest) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatalf("write manifest.json: %v", err)
	}
}

func TestAppUpdateCheckAndManifestNormalization(t *testing.T) {
	updatesDir := filepath.Join(t.TempDir(), "updates")
	srv := startUpdateTestServer(t, daemon.Config{
		UpdatesDir: updatesDir,
	})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Missing manifest.json is handled gracefully as empty release list.
	var emptyRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, nil, &emptyRes); err != nil {
		t.Fatalf("app.update_check with missing manifest failed: %v", err)
	}
	if emptyRes.Available || len(emptyRes.Releases) != 0 || emptyRes.Release != nil {
		t.Fatalf("expected empty update check result, got %+v", emptyRes)
	}
	if emptyRes.Source != protocol.UpdateSourceDaemon || emptyRes.UpdatesDir != updatesDir {
		t.Fatalf("unexpected source/updatesDir: %+v", emptyRes)
	}

	// 2. Write valid Android local APK + iOS external URL release.
	apkBytes := bytes.Repeat([]byte("SKEIN-APK-DATA-"), 512)
	apkSHA, apkSize := writeTestArtifact(t, updatesDir, "skein-android-0.2.0-200.apk", apkBytes)
	certHex := strings.Repeat("AB", 32)
	builtAt := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)

	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     builtAt,
		Releases: map[string]protocol.AppUpdateRelease{
			"ios": {
				Target:      "iOS",
				ReleaseID:   "ios-0.2.0",
				VersionName: "0.2.0",
				VersionCode: 0,
				ExternalURL: "https://testflight.apple.com/join/skein-example",
				BuiltAt:     builtAt,
			},
			"android": {
				Target:            "Android",
				ReleaseID:         "android-release-200",
				VersionName:       "0.2.0",
				VersionCode:       200,
				MinAndroidSDK:     26,
				FileName:          "skein-android-0.2.0-200.apk",
				SizeBytes:         apkSize,
				SHA256:            "sha256:" + strings.ToUpper(apkSHA),
				SigningCertSHA256: "sha256:" + certHex,
				GitCommit:         "abc1234",
				BuiltAt:           builtAt,
				Notes:             "Self-update build",
			},
		},
	})

	// 3. Empty target lists all releases sorted deterministically by target.
	var listRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{}, &listRes); err != nil {
		t.Fatalf("app.update_check (all): %v", err)
	}
	if !listRes.Available || listRes.Release != nil || len(listRes.Releases) != 2 {
		t.Fatalf("unexpected all-releases result: %+v", listRes)
	}
	if listRes.Releases[0].Target != protocol.UpdateTargetAndroid || listRes.Releases[1].Target != protocol.UpdateTargetIOS {
		t.Fatalf("releases not sorted by target: %+v", listRes.Releases)
	}
	androidRel := listRes.Releases[0]
	if androidRel.Channel != protocol.UpdateChannelRelease ||
		androidRel.Source != protocol.UpdateSourceDaemon ||
		androidRel.SHA256 != apkSHA ||
		androidRel.SigningCertSHA256 != strings.ToLower(certHex) {
		t.Fatalf("android release not normalized as expected: %+v", androidRel)
	}

	// 4. VersionCode comparisons for Android.
	var newerRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "ANDROID",
		CurrentVersionCode: 100,
		CurrentVersionName: "0.2.0",
	}, &newerRes); err != nil {
		t.Fatalf("app.update_check (older code): %v", err)
	}
	if !newerRes.Available || newerRes.Release == nil || newerRes.Release.ReleaseID != "android-release-200" {
		t.Fatalf("expected available=true for versionCode 100 < 200, got %+v", newerRes)
	}

	var equalRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "android",
		CurrentVersionCode: 200,
		CurrentVersionName: "0.2.0",
	}, &equalRes); err != nil {
		t.Fatalf("app.update_check (equal code): %v", err)
	}
	if equalRes.Available || equalRes.Release == nil {
		t.Fatalf("expected available=false with release metadata for equal versionCode, got %+v", equalRes)
	}

	var higherRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "android",
		CurrentVersionCode: 250,
		CurrentVersionName: "0.3.0",
	}, &higherRes); err != nil {
		t.Fatalf("app.update_check (newer installed): %v", err)
	}
	if higherRes.Available {
		t.Fatalf("expected available=false for versionCode 250 > 200, got %+v", higherRes)
	}

	// 5. Semver comparisons for iOS (version_code == 0).
	var iosNewer protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "ios",
		CurrentVersionName: "0.1.9",
	}, &iosNewer); err != nil {
		t.Fatalf("app.update_check (ios older semver): %v", err)
	}
	if !iosNewer.Available || iosNewer.Release == nil || iosNewer.Release.ExternalURL == "" {
		t.Fatalf("expected available=true for iOS 0.1.9 < 0.2.0, got %+v", iosNewer)
	}

	var iosSame protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "ios",
		CurrentVersionName: "0.2.0",
	}, &iosSame); err != nil {
		t.Fatalf("app.update_check (ios equal semver): %v", err)
	}
	if iosSame.Available {
		t.Fatalf("expected available=false for iOS 0.2.0 == 0.2.0, got %+v", iosSame)
	}

	// 6. Unknown target returns available=false and nil release.
	var unknownRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target: "linux",
	}, &unknownRes); err != nil {
		t.Fatalf("app.update_check (unknown target): %v", err)
	}
	if unknownRes.Available || unknownRes.Release != nil {
		t.Fatalf("expected available=false and nil release for unknown target, got %+v", unknownRes)
	}
}

func TestAppUpdateChunkMultiPartReassemblyAndValidation(t *testing.T) {
	updatesDir := filepath.Join(t.TempDir(), "updates")

	// Build a 55 KiB deterministic binary payload spanning multiple MinUpdateChunkBytes (16 KiB) chunks.
	payload := make([]byte, 55*1024+137)
	for i := range payload {
		payload[i] = byte((i*31 + 17) & 0xff)
	}
	apkSHA, apkSize := writeTestArtifact(t, updatesDir, "skein-android-1.apk", payload)

	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				ReleaseID:   "android-rel-1",
				VersionName: "0.1.0",
				VersionCode: 10,
				FileName:    "skein-android-1.apk",
				SizeBytes:   apkSize,
				SHA256:      apkSHA,
			},
			"ios": {
				Target:      protocol.UpdateTargetIOS,
				ReleaseID:   "ios-ext-1",
				VersionName: "0.1.0",
				VersionCode: 10,
				ExternalURL: "https://example.com/ios",
			},
		},
	})

	srv := startUpdateTestServer(t, daemon.Config{UpdatesDir: updatesDir})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Stream chunks requesting max_bytes=1 (must clamp up to MinUpdateChunkBytes=16KiB).
	var assembled bytes.Buffer
	var offset int64
	chunkCount := 0
	for {
		var chunk protocol.AppUpdateChunkResult
		if err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
			Target:    "android",
			ReleaseID: "android-rel-1",
			Offset:    offset,
			MaxBytes:  1,
		}, &chunk); err != nil {
			t.Fatalf("app.update_chunk offset=%d: %v", offset, err)
		}
		chunkCount++
		if chunk.TotalBytes != apkSize || chunk.SHA256 != apkSHA || chunk.Offset != offset {
			t.Fatalf("unexpected chunk metadata at offset=%d: %+v", offset, chunk)
		}
		decoded, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
		if err != nil {
			t.Fatalf("decode base64 chunk: %v", err)
		}
		if !chunk.EOF && len(decoded) != protocol.MinUpdateChunkBytes {
			t.Fatalf("expected non-final chunk clamped to %d bytes, got %d", protocol.MinUpdateChunkBytes, len(decoded))
		}
		assembled.Write(decoded)
		offset += int64(len(decoded))
		if chunk.EOF {
			break
		}
	}

	if chunkCount != 4 {
		t.Fatalf("expected 4 chunks for %d bytes at 16KiB each, got %d", apkSize, chunkCount)
	}
	if !bytes.Equal(assembled.Bytes(), payload) {
		t.Fatal("reassembled bytes do not match original payload")
	}
	gotSum := sha256.Sum256(assembled.Bytes())
	if hex.EncodeToString(gotSum[:]) != apkSHA {
		t.Fatalf("reassembled sha256 mismatch: got %x want %s", gotSum, apkSHA)
	}

	// Exact EOF boundary offset == totalBytes returns empty chunk with EOF=true.
	var eofChunk protocol.AppUpdateChunkResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-1",
		Offset:    apkSize,
	}, &eofChunk); err != nil {
		t.Fatalf("app.update_chunk at EOF boundary: %v", err)
	}
	if !eofChunk.EOF || eofChunk.DataBase64 != "" {
		t.Fatalf("expected empty EOF chunk at offset==size, got %+v", eofChunk)
	}

	// Negative offset rejected.
	err := rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-1",
		Offset:    -1,
	}, nil)
	if !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for negative offset, got %v", err)
	}

	// Offset beyond totalBytes rejected.
	err = rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-1",
		Offset:    apkSize + 1,
	}, nil)
	if !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for out-of-bounds offset, got %v", err)
	}

	// Stale release_id rejected with ErrUpdateNotAvailable / CodeNotFound.
	err = rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-stale",
		Offset:    0,
	}, nil)
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeNotFound || rpcErr.ErrorCode != protocol.ErrUpdateNotAvailable {
		t.Fatalf("expected CodeNotFound/ErrUpdateNotAvailable for stale release_id, got %v", err)
	}

	// External-only release cannot serve binary chunks.
	err = rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "ios",
		ReleaseID: "ios-ext-1",
		Offset:    0,
	}, nil)
	if !protocol.IsErrorCode(err, protocol.ErrUpdateNotAvailable) {
		t.Fatalf("expected ErrUpdateNotAvailable for external release chunk, got %v", err)
	}

	// Publish v2 and refresh -> old release_id is now rejected.
	payloadV2 := bytes.Repeat([]byte("V2-APK-"), 3000)
	shaV2, sizeV2 := writeTestArtifact(t, updatesDir, "skein-android-2.apk", payloadV2)
	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				ReleaseID:   "android-rel-2",
				VersionName: "0.2.0",
				VersionCode: 20,
				FileName:    "skein-android-2.apk",
				SizeBytes:   sizeV2,
				SHA256:      shaV2,
			},
		},
	})
	var refreshRes protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateRefresh, nil, &refreshRes); err != nil {
		t.Fatalf("app.update_refresh: %v", err)
	}
	err = rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-1",
		Offset:    0,
	}, nil)
	if !protocol.IsErrorCode(err, protocol.ErrUpdateNotAvailable) {
		t.Fatalf("expected old release_id to be rejected after refresh, got %v", err)
	}

	// Truncating artifact on disk after load triggers checksum mismatch error on chunk read.
	if err := os.WriteFile(filepath.Join(updatesDir, "skein-android-2.apk"), []byte("truncated"), 0o644); err != nil {
		t.Fatalf("truncate artifact: %v", err)
	}
	err = rpcConn.Call(ctx, protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{
		Target:    "android",
		ReleaseID: "android-rel-2",
		Offset:    0,
	}, nil)
	if !protocol.IsErrorCode(err, protocol.ErrUpdateChecksumMismatch) {
		t.Fatalf("expected ErrUpdateChecksumMismatch when file size changed on disk, got %v", err)
	}
}

func TestLocalDirUpdateProviderRejectsTraversalAndInvalidManifests(t *testing.T) {
	ctx := context.Background()

	newBaseRel := func(dir, fileName string, content []byte) protocol.AppUpdateRelease {
		sha, sz := writeTestArtifact(t, dir, "good.apk", content)
		return protocol.AppUpdateRelease{
			Target:      protocol.UpdateTargetAndroid,
			ReleaseID:   "android-1",
			VersionName: "0.1.0",
			VersionCode: 1,
			FileName:    fileName,
			SizeBytes:   sz,
			SHA256:      sha,
		}
	}

	cases := []struct {
		name  string
		setup func(t *testing.T, updatesDir string)
	}{
		{
			name: "parent path traversal",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "../evil.apk", []byte("payload"))
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "nested slash path",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "nested/app.apk", []byte("payload"))
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "nested backslash path",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, `nested\app.apk`, []byte("payload"))
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "missing artifact file",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "does-not-exist.apk", []byte("payload"))
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "size mismatch",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "good.apk", []byte("payload"))
				rel.SizeBytes += 42
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "bad sha256",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "good.apk", []byte("payload"))
				rel.SHA256 = "not-a-valid-sha256"
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: protocol.UpdateManifestSchemaVersion,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "unsupported schema version",
			setup: func(t *testing.T, updatesDir string) {
				rel := newBaseRel(updatesDir, "good.apk", []byte("payload"))
				writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
					SchemaVersion: 99,
					Releases:      map[string]protocol.AppUpdateRelease{"android": rel},
				})
			},
		},
		{
			name: "malformed json",
			setup: func(t *testing.T, updatesDir string) {
				if err := os.MkdirAll(updatesDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(updatesDir, "manifest.json"), []byte("{invalid"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updatesDir := filepath.Join(t.TempDir(), "updates")
			tc.setup(t, updatesDir)

			provider := daemon.NewLocalDirUpdateProvider(updatesDir)
			_, _, _, err := provider.Reload(ctx)
			if !protocol.IsErrorCode(err, protocol.ErrUpdateInvalidManifest) {
				t.Fatalf("expected ErrUpdateInvalidManifest for %s, got %v", tc.name, err)
			}
		})
	}

	t.Run("symlink escaping updatesDir", func(t *testing.T) {
		base := t.TempDir()
		outside := filepath.Join(base, "secret.apk")
		updatesDir := filepath.Join(base, "updates")
		if err := os.MkdirAll(updatesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		payload := []byte("outside-secret-bytes")
		if err := os.WriteFile(outside, payload, 0o644); err != nil {
			t.Fatal(err)
		}
		linkPath := filepath.Join(updatesDir, "escape.apk")
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Skipf("os.Symlink unsupported in current environment: %v", err)
		}
		sum := sha256.Sum256(payload)
		writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
			SchemaVersion: protocol.UpdateManifestSchemaVersion,
			Releases: map[string]protocol.AppUpdateRelease{
				"android": {
					Target:      protocol.UpdateTargetAndroid,
					ReleaseID:   "android-escape",
					VersionName: "0.1.0",
					VersionCode: 1,
					FileName:    "escape.apk",
					SizeBytes:   int64(len(payload)),
					SHA256:      hex.EncodeToString(sum[:]),
				},
			},
		})
		provider := daemon.NewLocalDirUpdateProvider(updatesDir)
		_, _, _, err := provider.Reload(ctx)
		if !protocol.IsErrorCode(err, protocol.ErrUpdateInvalidManifest) {
			t.Fatalf("expected symlink escape to fail with ErrUpdateInvalidManifest, got %v", err)
		}
	})
}

func TestAppUpdatePushOnRefreshAndBackgroundWatcher(t *testing.T) {
	updatesDir := filepath.Join(t.TempDir(), "updates")
	srv := startUpdateTestServer(t, daemon.Config{
		UpdatesDir:         updatesDir,
		UpdatePollInterval: 30 * time.Millisecond,
	})

	notifyCh := make(chan protocol.AppUpdateAvailablePayload, 8)
	listener := dialAdminUpdateRPC(t, srv, func(method string, params json.RawMessage) {
		if method != protocol.NotifyAppUpdateAvailable {
			return
		}
		var payload protocol.AppUpdateAvailablePayload
		if err := json.Unmarshal(params, &payload); err == nil {
			notifyCh <- payload
		}
	})
	_ = listener

	waitForNotification := func(wantReleaseID string) protocol.AppUpdateAvailablePayload {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case p := <-notifyCh:
				for _, r := range p.Releases {
					if r.ReleaseID == wantReleaseID {
						return p
					}
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s notification with release_id=%q", protocol.NotifyAppUpdateAvailable, wantReleaseID)
			}
		}
	}

	// 1. Background watcher detects new manifest created on disk without explicit refresh.
	sha1, sz1 := writeTestArtifact(t, updatesDir, "skein-v1.apk", []byte("apk-v1-content"))
	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				ReleaseID:   "android-watch-1",
				VersionName: "0.1.0",
				VersionCode: 10,
				FileName:    "skein-v1.apk",
				SizeBytes:   sz1,
				SHA256:      sha1,
			},
		},
	})

	p1 := waitForNotification("android-watch-1")
	if p1.HostID != "host-update-test" || p1.Source != protocol.UpdateSourceDaemon || p1.UpdatesDir != updatesDir || p1.UpdatedAt.IsZero() {
		t.Fatalf("unexpected watcher notification payload: %+v", p1)
	}

	// 2. Background watcher detects manifest updated on disk to v2.
	sha2, sz2 := writeTestArtifact(t, updatesDir, "skein-v2.apk", []byte("apk-v2-content-longer"))
	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC().Add(time.Second),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				ReleaseID:   "android-watch-2",
				VersionName: "0.2.0",
				VersionCode: 20,
				FileName:    "skein-v2.apk",
				SizeBytes:   sz2,
				SHA256:      sha2,
			},
		},
	})
	_ = waitForNotification("android-watch-2")

	// 3. Explicit app.update_refresh immediately pushes notification even if manifest hasn't changed since last poll.
	caller := dialAdminUpdateRPC(t, srv, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Drain any queued notifications first.
	for len(notifyCh) > 0 {
		<-notifyCh
	}

	var refreshRes protocol.AppUpdateCheckResult
	if err := caller.Call(ctx, protocol.MethodAppUpdateRefresh, nil, &refreshRes); err != nil {
		t.Fatalf("app.update_refresh: %v", err)
	}
	if !refreshRes.Available || len(refreshRes.Releases) != 1 || refreshRes.Releases[0].ReleaseID != "android-watch-2" {
		t.Fatalf("unexpected refresh result: %+v", refreshRes)
	}
	p3 := waitForNotification("android-watch-2")
	if len(p3.Releases) != 1 || p3.Releases[0].ReleaseID != "android-watch-2" {
		t.Fatalf("unexpected refresh broadcast payload: %+v", p3)
	}
}

func TestAppUpdateRPCsRejectPeerTokensAndUnauthenticated(t *testing.T) {
	updatesDir := filepath.Join(t.TempDir(), "updates")
	sha, sz := writeTestArtifact(t, updatesDir, "skein.apk", []byte("apk-bytes"))
	writeTestManifest(t, updatesDir, protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			"android": {
				Target:      protocol.UpdateTargetAndroid,
				ReleaseID:   "android-1",
				VersionName: "0.1.0",
				VersionCode: 1,
				FileName:    "skein.apk",
				SizeBytes:   sz,
				SHA256:      sha,
			},
		},
	})

	srv := startUpdateTestServer(t, daemon.Config{UpdatesDir: updatesDir})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Unauthenticated connection must be rejected.
	unauthStream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
	})
	if err != nil {
		t.Fatalf("dial unauthenticated: %v", err)
	}
	unauthConn := client.NewRPCConn(unauthStream, nil, nil)
	defer func() { _ = unauthConn.Close() }()

	for _, method := range []string{
		protocol.MethodAppUpdateCheck,
		protocol.MethodAppUpdateChunk,
		protocol.MethodAppUpdateRefresh,
	} {
		err := unauthConn.Call(ctx, method, map[string]any{}, nil)
		if !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for unauthenticated %s, got %v", method, err)
		}
	}

	// 2. Peer-role connection must be rejected for all update RPCs and must not receive update broadcasts.
	cred, _, err := srv.PeerAuth().IssueForSession("sess-peer-update", "proj-peer-update")
	if err != nil {
		t.Fatalf("IssueForSession: %v", err)
	}
	peerStream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       cred.Token,
	})
	if err != nil {
		t.Fatalf("dial peer stream: %v", err)
	}
	peerNotifCh := make(chan string, 4)
	peerConn := client.NewRPCConn(peerStream, func(method string, _ json.RawMessage) {
		peerNotifCh <- method
	}, nil)
	defer func() { _ = peerConn.Close() }()

	var hs protocol.AuthHandshakeResponse
	if err := peerConn.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         cred.Token,
		ClientName:    "peer-test",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs); err != nil {
		t.Fatalf("peer auth.handshake: %v", err)
	}

	for _, tc := range []struct {
		method string
		params any
	}{
		{protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{}},
		{protocol.MethodAppUpdateChunk, protocol.AppUpdateChunkParams{Target: "android", ReleaseID: "android-1", Offset: 0}},
		{protocol.MethodAppUpdateRefresh, map[string]any{}},
	} {
		err := peerConn.Call(ctx, tc.method, tc.params, nil)
		if !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for peer %s, got %v", tc.method, err)
		}
	}

	// Trigger admin refresh and verify peer connection does NOT receive app.update_available.
	adminConn := dialAdminUpdateRPC(t, srv, nil)
	if err := adminConn.Call(ctx, protocol.MethodAppUpdateRefresh, nil, nil); err != nil {
		t.Fatalf("admin app.update_refresh: %v", err)
	}
	select {
	case m := <-peerNotifCh:
		if m == protocol.NotifyAppUpdateAvailable {
			t.Fatalf("peer connection must not receive %s notifications", protocol.NotifyAppUpdateAvailable)
		}
	case <-time.After(150 * time.Millisecond):
	}
}

type stubExternalUpdateProvider struct {
	releases []protocol.AppUpdateRelease
}

func (s *stubExternalUpdateProvider) Kind() protocol.UpdateSourceKind {
	return protocol.UpdateSourceExternalManifest
}

func (s *stubExternalUpdateProvider) UpdatesDir() string { return "" }

func (s *stubExternalUpdateProvider) Reload(context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	return s.releases, "ext-sig-1", false, nil
}

func (s *stubExternalUpdateProvider) ListReleases() []protocol.AppUpdateRelease {
	return s.releases
}

func (s *stubExternalUpdateProvider) GetRelease(target string) (protocol.AppUpdateRelease, bool) {
	norm := protocol.NormalizeUpdateTarget(target)
	for _, r := range s.releases {
		if r.Target == norm {
			return r, true
		}
	}
	return protocol.AppUpdateRelease{}, false
}

func (s *stubExternalUpdateProvider) ReadChunk(context.Context, string, string, int64, int) (protocol.AppUpdateChunkResult, error) {
	return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "external provider does not serve chunks", nil)
}

func TestCustomUpdateProviderInjection(t *testing.T) {
	srv := startUpdateTestServer(t, daemon.Config{
		UpdateProvider: &stubExternalUpdateProvider{
			releases: []protocol.AppUpdateRelease{
				{
					Target:      protocol.UpdateTargetAndroid,
					Channel:     protocol.UpdateChannelRelease,
					ReleaseID:   "gh-release-42",
					VersionName: "1.0.0",
					VersionCode: 42,
					Source:      protocol.UpdateSourceExternalManifest,
					ExternalURL: "https://github.com/example/skein/releases/download/v1.0.0/skein.apk",
				},
			},
		},
	})
	rpcConn := dialAdminUpdateRPC(t, srv, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var res protocol.AppUpdateCheckResult
	if err := rpcConn.Call(ctx, protocol.MethodAppUpdateCheck, protocol.AppUpdateCheckParams{
		Target:             "android",
		CurrentVersionCode: 10,
	}, &res); err != nil {
		t.Fatalf("app.update_check with custom provider: %v", err)
	}
	if !res.Available || res.Source != protocol.UpdateSourceExternalManifest || res.Release == nil || res.Release.ReleaseID != "gh-release-42" {
		t.Fatalf("unexpected custom provider check result: %+v", res)
	}
}

func TestLoopbackInternalShutdownAuthAndWSSIsolation(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "home")
	srv, err := daemon.NewServer(context.Background(), daemon.Config{
		HomeDir:            homeDir,
		HostID:             "local",
		HostName:           "shutdown-test",
		WSSListen:          "127.0.0.1:0",
		DisableAutoWSS:     false,
		SkipCatalogPrewarm: true,
		WriteEndpoint:      true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	loopbackURL := "http://" + srv.LoopbackAddr() + "/internal/shutdown"

	// 1. GET must be rejected with 405 Method Not Allowed.
	resp, err := http.Get(loopbackURL)
	if err != nil {
		t.Fatalf("GET /internal/shutdown: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /internal/shutdown status = %d, want 405", resp.StatusCode)
	}

	// 2. POST without token or with wrong token must be rejected with 401.
	badReq, _ := http.NewRequest(http.MethodPost, loopbackURL, nil)
	badReq.Header.Set("Authorization", "Bearer wrong-token")
	resp, err = http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("POST wrong token: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST wrong token status = %d, want 401", resp.StatusCode)
	}

	// 3. WSS listener must NEVER expose /internal/shutdown (404 Not Found).
	wssClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	wssReq, _ := http.NewRequest(http.MethodPost, "https://"+srv.WSSAddr()+"/internal/shutdown", nil)
	wssReq.Header.Set("Authorization", "Bearer "+srv.LocalToken())
	resp, err = wssClient.Do(wssReq)
	if err != nil {
		t.Fatalf("POST WSS /internal/shutdown: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("WSS /internal/shutdown status = %d, want 404 (must be loopback-only)", resp.StatusCode)
	}

	// 4. Client ShutdownLocalDaemon gracefully shuts down server and cleans up daemon.json.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.ShutdownLocalDaemon(ctx, homeDir); err != nil {
		t.Fatalf("ShutdownLocalDaemon: %v", err)
	}
	select {
	case <-srv.ShutdownDone():
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for server ShutdownDone")
	}
	if _, statErr := os.Stat(filepath.Join(homeDir, "daemon.json")); !os.IsNotExist(statErr) {
		t.Fatalf("expected daemon.json removed after graceful shutdown, stat err=%v", statErr)
	}
}
