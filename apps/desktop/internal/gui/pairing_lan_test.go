package gui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPairingBundleSelectWSSCandidateReencodesQRWithoutCandidates(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	baseNow := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	lanURL := "wss://192.168.1.50:49280/ws"
	wgURL := "wss://10.66.66.2:49280/ws"

	app.setActivePairingBundle(&protocol.PairingBundle{
		SchemaVersion:         protocol.SchemaVersion,
		HostName:              "workstation",
		WSSURL:                lanURL,
		WSSCandidates:         []string{lanURL, wgURL},
		CertFingerprintSHA256: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		OneTimeCode:           "SKN-4210-8899",
		ExpiresAt:             baseNow.Add(5 * time.Minute),
	})

	if app.activePairBundle == nil {
		t.Fatal("expected activePairBundle to be set")
	}
	if app.activePairQR == nil {
		t.Fatal("expected activePairQR to be encoded")
	}

	rawInitial, err := marshalPairingBundleForTransfer(app.activePairBundle, false)
	if err != nil {
		t.Fatalf("marshalPairingBundleForTransfer initial: %v", err)
	}
	initialJSON := string(rawInitial)
	if strings.Contains(initialJSON, "wss_candidates") {
		t.Fatalf("expected transfer JSON to omit wss_candidates, got %s", initialJSON)
	}
	if !strings.Contains(initialJSON, lanURL) {
		t.Fatalf("expected transfer JSON to contain %q, got %s", lanURL, initialJSON)
	}

	origQR := app.activePairQR
	origModules := append([]bool(nil), origQR.Modules...)

	app.selectPairingWSSURL(wgURL)

	if app.activePairBundle.WSSURL != wgURL {
		t.Fatalf("expected activePairBundle.WSSURL=%q, got %q", wgURL, app.activePairBundle.WSSURL)
	}
	if len(app.activePairBundle.WSSCandidates) != 2 {
		t.Fatalf("expected activePairBundle.WSSCandidates preserved (len=2), got %v", app.activePairBundle.WSSCandidates)
	}
	if app.activePairQR == nil {
		t.Fatal("expected activePairQR to be re-encoded after selecting candidate")
	}
	if app.activePairQR == origQR || (app.activePairQR.Size == origQR.Size && slices.Equal(app.activePairQR.Modules, origModules)) {
		t.Fatal("expected QR matrix to change after switching WSS candidate")
	}

	rawSwitched, err := marshalPairingBundleForTransfer(app.activePairBundle, true)
	if err != nil {
		t.Fatalf("marshalPairingBundleForTransfer switched: %v", err)
	}
	switchedJSON := string(rawSwitched)
	if strings.Contains(switchedJSON, "wss_candidates") {
		t.Fatalf("expected switched transfer JSON to omit wss_candidates, got %s", switchedJSON)
	}
	if !strings.Contains(switchedJSON, wgURL) {
		t.Fatalf("expected switched transfer JSON to contain %q, got %s", wgURL, switchedJSON)
	}

	// Verify interactive address switcher pills and Copy Bundle JSON inside the Remote Hosts modal.
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	app.openRemoteHostsModal()
	tt.Frame()

	if !tt.HasText("192.168.1.50:49280") || !tt.HasText("10.66.66.2:49280") {
		t.Fatalf("expected compact candidate chips in pairing modal; texts=%v", tt.Texts())
	}
	if err := tt.Click("192.168.1.50:49280"); err != nil {
		t.Fatalf("click LAN candidate chip: %v", err)
	}
	if app.activePairBundle.WSSURL != lanURL {
		t.Fatalf("expected clicking LAN pill to select %q, got %q", lanURL, app.activePairBundle.WSSURL)
	}
	if err := tt.Click(app.msgs().RemoteCopyBundleJSON()); err != nil {
		t.Fatalf("click Copy Bundle JSON: %v", err)
	}
	copied := app.readClipboardText()
	if strings.Contains(copied, "wss_candidates") || !strings.Contains(copied, lanURL) {
		t.Fatalf("expected copied JSON to carry %q without wss_candidates, got %s", lanURL, copied)
	}

	if got := compactWSSAddressLabel(lanURL); got != "192.168.1.50:49280" {
		t.Fatalf("compactWSSAddressLabel(%q) = %q, want 192.168.1.50:49280", lanURL, got)
	}
	if got := compactWSSAddressLabel("not a url"); got != "not a url" {
		t.Fatalf("compactWSSAddressLabel fallback = %q, want %q", got, "not a url")
	}
}
