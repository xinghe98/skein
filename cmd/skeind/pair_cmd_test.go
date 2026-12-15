package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSkeindPairCLIInviteListAndRevokeAgainstDaemon(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "skein-pair-home")

	srv, err := daemon.NewServer(context.Background(), daemon.Config{
		HomeDir:            homeDir,
		HostID:             "local",
		HostName:           "headless-linux-box",
		DaemonVersion:      daemonVersion,
		LoopbackListen:     "127.0.0.1:0",
		WSSListen:          "127.0.0.1:0",
		WriteEndpoint:      true,
		SkipCatalogPrewarm: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	// 1. `skeind pair invite -home <dir>` renders human summary + compact JSON + terminal QR.
	var stdout, stderr bytes.Buffer
	code := runPairCLIWithIO(context.Background(), []string{"invite", "-home", homeDir}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("pair invite exit=%d stderr=%s", code, stderr.String())
	}
	outText := stdout.String()
	if !strings.Contains(outText, "Skein Pairing Invite (headless-linux-box)") {
		t.Fatalf("missing invite header: %s", outText)
	}
	if !strings.Contains(outText, "SKN-") {
		t.Fatalf("missing short pairing code: %s", outText)
	}
	if !strings.Contains(outText, "Scan QR code with Skein Mobile:") || !strings.Contains(outText, "█") {
		t.Fatalf("expected terminal QR code output, got: %s", outText)
	}

	// 2. `skeind pair invite -home <dir> -wss-url <override> -json` returns clean PairingBundle JSON.
	stdout.Reset()
	stderr.Reset()
	overrideURL := "wss://server.example.net:49280/ws"
	code = runPairCLIWithIO(context.Background(), []string{
		"invite", "-home", homeDir, "-wss-url", overrideURL, "-json",
	}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("pair invite -json exit=%d stderr=%s", code, stderr.String())
	}
	var bundle protocol.PairingBundle
	if err := json.Unmarshal(stdout.Bytes(), &bundle); err != nil {
		t.Fatalf("unmarshal PairingBundle JSON: %v\nraw=%s", err, stdout.String())
	}
	if bundle.WSSURL != overrideURL {
		t.Fatalf("WSSURL=%q, want %q", bundle.WSSURL, overrideURL)
	}
	if len(bundle.WSSCandidates) != 0 {
		t.Fatalf("expected wss_candidates omitted from transfer bundle, got %v", bundle.WSSCandidates)
	}
	if !strings.HasPrefix(bundle.OneTimeCode, "SKN-") {
		t.Fatalf("unexpected OneTimeCode: %q", bundle.OneTimeCode)
	}

	// 3. Exchange the invite via WSS `auth.pair` so a paired client exists to list and revoke.
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dialCancel()
	stream, err := transport.NewWSSDialer().Dial(dialCtx, transport.EndpointConfig{
		HostID:                "remote-test",
		PrimaryMode:           protocol.TransportWSS,
		Address:               srv.WSSURL(),
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	})
	if err != nil {
		t.Fatalf("dial WSS for auth.pair: %v", err)
	}
	pairRPC := client.NewRPCConn(stream, nil, nil)
	var pairResp protocol.PairExchangeResponse
	if err := pairRPC.Call(dialCtx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "Test-Phone",
		ClientPlatform:        "ios",
		OneTimeCode:           bundle.OneTimeCode,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	}, &pairResp); err != nil {
		_ = pairRPC.Close()
		t.Fatalf("auth.pair failed: %v", err)
	}
	_ = pairRPC.Close()

	// 4. `skeind pair list -home <dir> -json` returns the newly paired client.
	stdout.Reset()
	stderr.Reset()
	code = runPairCLIWithIO(context.Background(), []string{"list", "-home", homeDir, "-json"}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("pair list -json exit=%d stderr=%s", code, stderr.String())
	}
	var clients []pairmodel.PairedClient
	if err := json.Unmarshal(stdout.Bytes(), &clients); err != nil {
		t.Fatalf("unmarshal paired clients: %v\nraw=%s", err, stdout.String())
	}
	if len(clients) != 1 || clients[0].ClientName != "Test-Phone" || clients[0].Revoked {
		t.Fatalf("unexpected paired clients: %+v", clients)
	}
	clientID := clients[0].ID

	// 5. `skeind pair revoke -home <dir> -id <id> -json` revokes the client.
	stdout.Reset()
	stderr.Reset()
	code = runPairCLIWithIO(context.Background(), []string{"revoke", "-home", homeDir, "-id", clientID, "-json"}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("pair revoke exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"ok": true`) {
		t.Fatalf("expected ok=true from pair revoke, got %s", stdout.String())
	}

	// 6. Verify client is now revoked in human-readable `skeind pair list`.
	stdout.Reset()
	stderr.Reset()
	code = runPairCLIWithIO(context.Background(), []string{"list", "-home", homeDir}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("pair list exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "status=revoked") {
		t.Fatalf("expected revoked status in pair list output, got %s", stdout.String())
	}
}

func TestSkeindPairCLIUsageAndErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runPairCLIWithIO(context.Background(), nil, &stdout, &stderr, nil); code != 0 {
		t.Fatalf("empty args exit=%d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "skeind pair invite") {
		t.Fatalf("expected usage text, got %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runPairCLIWithIO(context.Background(), []string{"bogus"}, &stdout, &stderr, nil); code != 2 {
		t.Fatalf("unknown subcommand exit=%d, want 2", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runPairCLIWithIO(context.Background(), []string{"revoke"}, &stdout, &stderr, nil); code != 2 {
		t.Fatalf("revoke without id exit=%d, want 2", code)
	}
}
