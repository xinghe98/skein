package daemon_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

type noopMobileEventListener struct{}

func (noopMobileEventListener) OnEventJSON(string, int64, string)            {}
func (noopMobileEventListener) OnConnectionState(string, string, bool, string) {}

func writeTestReleaseArtifact(
	t *testing.T,
	updatesDir string,
	versionCode int64,
	versionName string,
	payload []byte,
) protocol.AppUpdateRelease {
	t.Helper()
	if err := os.MkdirAll(updatesDir, 0o700); err != nil {
		t.Fatalf("mkdir updatesDir: %v", err)
	}
	fileName := "skein-android-release-" + versionName + ".apk"
	if versionCode > 100 {
		fileName = "skein-android-release-" + versionName + "-v2.apk"
	}
	apkPath := filepath.Join(updatesDir, fileName)
	if err := os.WriteFile(apkPath, payload, 0o600); err != nil {
		t.Fatalf("write apk payload: %v", err)
	}
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	rel := protocol.AppUpdateRelease{
		Target:            protocol.UpdateTargetAndroid,
		Channel:           protocol.UpdateChannelRelease,
		ReleaseID:         "android-release-" + hexSum[:12],
		VersionName:       versionName,
		VersionCode:       versionCode,
		MinAndroidSDK:     26,
		FileName:          fileName,
		SizeBytes:         int64(len(payload)),
		SHA256:            hexSum,
		SigningCertSHA256: hexSum,
		GitCommit:         "16b1cd5",
		BuiltAt:           time.Now().UTC(),
		Notes:             "Release test build",
		Source:            protocol.UpdateSourceDaemon,
	}
	manifest := protocol.AppUpdateManifest{
		SchemaVersion: protocol.UpdateManifestSchemaVersion,
		UpdatedAt:     time.Now().UTC(),
		Releases: map[string]protocol.AppUpdateRelease{
			protocol.UpdateTargetAndroid: rel,
		},
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(updatesDir, "manifest.json"), raw, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return rel
}

func TestDaemonToMobileBridgeAppUpdateEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	updatesDir := filepath.Join(homeDir, "updates")

	// 1.2 MiB synthetic APK payload spanning multiple 512 KiB chunks.
	payloadV1 := bytes.Repeat([]byte("SKEIN-APK-V1-PAYLOAD-"), 62000)
	relV1 := writeTestReleaseArtifact(t, updatesDir, 100, "0.1.0", payloadV1)

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-e2e",
		HostName:           "Workstation",
		LoopbackListen:     "127.0.0.1:0",
		LocalToken:         "tok-e2e-update-secret",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		UpdatesDir:         updatesDir,
		UpdatePollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	bridge := mobile.NewBridge(noopMobileEventListener{})
	defer bridge.Close()

	hostJSON, err := json.Marshal(protocol.HostInfo{
		ID:      "host-e2e",
		Name:    "Workstation",
		Mode:    protocol.TransportLocal,
		Address: srv.LoopbackWSURL(),
	})
	if err != nil {
		t.Fatalf("marshal HostInfo: %v", err)
	}
	if err := bridge.AddLocalOrSSHHostJSON(string(hostJSON), "tok-e2e-update-secret"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-e2e"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := bridge.HydrateHostWorkspaceJSON("host-e2e"); err != nil {
		t.Fatalf("HydrateHostWorkspaceJSON: %v", err)
	}

	// 1. Hydration populates HostedUpdates in SnapshotJSON immediately.
	snapJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var snap client.StateSnapshot
	if err := json.Unmarshal([]byte(snapJSON), &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if len(snap.Hosts) != 1 || len(snap.Hosts[0].HostedUpdates) != 1 {
		t.Fatalf("expected 1 hydrated hosted update, got hosts=%+v", snap.Hosts)
	}
	if snap.Hosts[0].HostedUpdates[0].ReleaseID != relV1.ReleaseID {
		t.Fatalf("expected release %q, got %q", relV1.ReleaseID, snap.Hosts[0].HostedUpdates[0].ReleaseID)
	}

	// 2. Explicit check detects available update when currentVersionCode=1.
	checkRaw, err := bridge.CheckAppUpdateJSON("host-e2e", protocol.UpdateTargetAndroid, 1, "0.1.0")
	if err != nil {
		t.Fatalf("CheckAppUpdateJSON: %v", err)
	}
	var checkRes protocol.AppUpdateCheckResult
	if err := json.Unmarshal([]byte(checkRaw), &checkRes); err != nil {
		t.Fatalf("unmarshal check result: %v", err)
	}
	if !checkRes.Available || checkRes.Release == nil || checkRes.Release.VersionCode != 100 {
		t.Fatalf("expected update available v100, got %+v", checkRes)
	}

	// 3. Stream download directly to disk via Bridge and verify byte-for-byte + SHA-256.
	destDir := filepath.Join(t.TempDir(), "skein_updates")
	if _, err := bridge.StartAppUpdateDownloadJSON("host-e2e", protocol.UpdateTargetAndroid, relV1.ReleaseID, destDir); err != nil {
		t.Fatalf("StartAppUpdateDownloadJSON: %v", err)
	}

	var dlState protocol.AppUpdateDownloadState
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		raw := bridge.AppUpdateDownloadStateJSON()
		if err := json.Unmarshal([]byte(raw), &dlState); err != nil {
			t.Fatalf("unmarshal download state: %v", err)
		}
		if dlState.Phase == protocol.UpdateDownloadPhaseReady || dlState.Phase == protocol.UpdateDownloadPhaseFailed {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if dlState.Phase != protocol.UpdateDownloadPhaseReady {
		t.Fatalf("expected download ready, got %+v", dlState)
	}
	downloadedBytes, err := os.ReadFile(dlState.LocalPath)
	if err != nil {
		t.Fatalf("read downloaded apk: %v", err)
	}
	if !bytes.Equal(downloadedBytes, payloadV1) {
		t.Fatalf("downloaded APK bytes mismatch (got %d bytes, want %d)", len(downloadedBytes), len(payloadV1))
	}

	// 4. Publish v2 on disk and verify watcher pushes NotifyAppUpdateAvailable into Bridge snapshot in real time.
	payloadV2 := bytes.Repeat([]byte("SKEIN-APK-V2-NEW-"), 40000)
	relV2 := writeTestReleaseArtifact(t, updatesDir, 200, "0.2.0", payloadV2)

	deadline = time.Now().Add(5 * time.Second)
	seenV2 := false
	for time.Now().Before(deadline) {
		raw, sErr := bridge.SnapshotJSON()
		if sErr == nil {
			var s client.StateSnapshot
			if json.Unmarshal([]byte(raw), &s) == nil && len(s.Hosts) == 1 && len(s.Hosts[0].HostedUpdates) == 1 {
				if s.Hosts[0].HostedUpdates[0].ReleaseID == relV2.ReleaseID &&
					s.Hosts[0].HostedUpdates[0].VersionCode == 200 {
					seenV2 = true
					break
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !seenV2 {
		t.Fatalf("timed out waiting for real-time app.update_available push of release %q", relV2.ReleaseID)
	}
}
