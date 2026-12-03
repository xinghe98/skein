package mobile_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

type captureListener struct {
	lastHost string
	lastMode string
}

func (l *captureListener) OnEventJSON(string, int64, string) {}
func (l *captureListener) OnConnectionState(hostID, mode string, _ bool, _ string) {
	l.lastHost = hostID
	l.lastMode = mode
}

func TestMobileBridgePairingAndZeroMyGoDependency(t *testing.T) {
	// 1. Verify pkg/mobile never pulls in desktop UI (mygo).
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/pkg/mobile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		if strings.Contains(strings.TrimSpace(pkg), "github.com/egoist/mygo") {
			t.Fatalf("pkg/mobile must not depend on mygo, found %q", pkg)
		}
	}

	// 2. Verify QR PairingBundle registration with WSS + Relay fallback metadata.
	raw, err := os.ReadFile(filepath.Join("..", "..", "protocol", "fixtures", "pairing_bundle.json"))
	if err != nil {
		t.Fatalf("read pairing_bundle fixture: %v", err)
	}

	listener := &captureListener{}
	bridge := mobile.NewBridge(listener)
	defer bridge.Close()

	hostJSON, err := bridge.RegisterPairingJSON(string(raw))
	if err != nil {
		t.Fatalf("RegisterPairingJSON: %v", err)
	}

	var host protocol.HostInfo
	if err := json.Unmarshal([]byte(hostJSON), &host); err != nil {
		t.Fatalf("unmarshal HostInfo: %v", err)
	}
	if host.Mode != protocol.TransportWSS || host.RelayRouteID == "" {
		t.Fatalf("expected WSS primary + RelayRouteID populated, got %+v", host)
	}
	if got := bridge.PendingOneTimeCode(host.ID); got != "SKN-9482-7310" {
		t.Fatalf("PendingOneTimeCode(%q) = %q, want %q", host.ID, got, "SKN-9482-7310")
	}
	if exp := bridge.PendingPairingExpiresAtUnixMs(host.ID); exp <= 0 {
		t.Fatalf("expected positive PendingPairingExpiresAtUnixMs, got %d", exp)
	}
	if listener.lastHost != host.ID || listener.lastMode != string(protocol.TransportWSS) {
		t.Fatalf("unexpected listener callback state: %+v", listener)
	}
}
