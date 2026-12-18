package daemon

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type fakeUpgradableDriver struct {
	mu           sync.Mutex
	kind         protocol.HarnessKind
	displayName  string
	version      string
	available    bool
	supportsChk  bool
	supportsUpg  bool
	checkRes     adapter.HarnessUpdateCheckResult
	probeCalls   int
	modelCalls   int
}

var (
	_ adapter.Driver          = (*fakeUpgradableDriver)(nil)
	_ adapter.HarnessUpgrader = (*fakeUpgradableDriver)(nil)
	_ adapter.ModelDiscoverer = (*fakeUpgradableDriver)(nil)
)

func (d *fakeUpgradableDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *fakeUpgradableDriver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.probeCalls++
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: d.displayName,
		Available:   d.available,
		Version:     d.version,
		BinaryPath:  "/fake/bin/" + string(d.kind),
	}, nil
}

func (d *fakeUpgradableDriver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	return nil, errors.New("not implemented in upgrade test")
}

func (d *fakeUpgradableDriver) ContextFingerprint(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return "fp-" + d.version, nil
}

func (d *fakeUpgradableDriver) DiscoverModels(ctx context.Context) (adapter.ModelDiscoveryResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.modelCalls++
	return adapter.ModelDiscoveryResult{
		Models: []protocol.ModelInfo{{ID: "m-" + d.version, DisplayName: "Model " + d.version}},
	}, nil
}

func (d *fakeUpgradableDriver) DiscoveryTimeout() time.Duration { return 2 * time.Second }

func (d *fakeUpgradableDriver) ResolveUpgradePlan(ctx context.Context, customCommand []string) (adapter.HarnessUpgradePlan, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return adapter.HarnessUpgradePlan{
		SupportsCheck:   d.supportsChk,
		SupportsUpgrade: d.supportsUpg && d.available,
		Method:          "native",
		CommandPreview:  string(d.kind) + " update",
		UpgradeBinary:   "/fake/bin/" + string(d.kind),
		UpgradeArgs:     []string{"update"},
	}, nil
}

func (d *fakeUpgradableDriver) CheckForUpdate(ctx context.Context, currentVersion string, customCommand []string) (adapter.HarnessUpdateCheckResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.checkRes, nil
}

func TestHarnessUpgradeManagerLifecycleAndBusyGuard(t *testing.T) {
	drv := &fakeUpgradableDriver{
		kind:        protocol.HarnessDroid,
		displayName: "Droid",
		version:     "1.17.2",
		available:   true,
		supportsChk: true,
		supportsUpg: true,
		checkRes: adapter.HarnessUpdateCheckResult{
			Status:        protocol.HarnessUpdateCheckAvailable,
			LatestVersion: "1.37.0",
			OutputTail:    "! Update available: 1.37.0",
		},
	}

	orch := NewOrchestrator(OrchestratorConfig{
		Drivers: []adapter.Driver{drv},
	})
	defer func() { _ = orch.Close() }()

	var broadcastsMu sync.Mutex
	var broadcasts []protocol.HarnessUpgradeUpdatedPayload

	mgr := NewHarnessUpgradeManager("host-test", orch, nil, func(p protocol.HarnessUpgradeUpdatedPayload) {
		broadcastsMu.Lock()
		broadcasts = append(broadcasts, p)
		broadcastsMu.Unlock()
	})
	defer mgr.Close()

	// 1. Check updates
	chkRes, err := mgr.CheckUpdates(context.Background(), protocol.HarnessDroid, true)
	if err != nil {
		t.Fatalf("CheckUpdates failed: %v", err)
	}
	if len(chkRes.States) != 1 || chkRes.States[0].CheckStatus != protocol.HarnessUpdateCheckAvailable || chkRes.States[0].LatestVersion != "1.37.0" {
		t.Fatalf("unexpected check result: %+v", chkRes.States)
	}

	// 2. Simulate an active session using droid -> non-force upgrade must fail with ERR_HARNESS_UPGRADE_BUSY_SESSIONS
	orch.liveMu.Lock()
	orch.live["sess-active-1"] = &liveSession{sessionID: "sess-active-1", harness: protocol.HarnessDroid}
	orch.liveMu.Unlock()

	_, err = mgr.StartUpgrade(context.Background(), protocol.HarnessDroid, false)
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrHarnessUpgradeBusySessions {
		t.Fatalf("expected ERR_HARNESS_UPGRADE_BUSY_SESSIONS, got %v", err)
	}

	// 3. Force upgrade succeeds, streams output, re-probes new version, and refreshes models
	mgr.runnerFn = func(ctx context.Context, plan adapter.HarnessUpgradePlan, onChunk func(string)) error {
		onChunk("\x1b[32mDownloading 1.37.0...\x1b[0m\n")
		drv.mu.Lock()
		drv.version = "1.37.0"
		drv.mu.Unlock()
		onChunk("Installed 1.37.0 successfully.\n")
		return nil
	}

	startRes, err := mgr.StartUpgrade(context.Background(), protocol.HarnessDroid, true)
	if err != nil {
		t.Fatalf("forced StartUpgrade failed: %v", err)
	}
	if len(startRes.States) != 1 || startRes.States[0].Phase != protocol.HarnessUpgradePhaseUpgrading {
		t.Fatalf("expected initial upgrading phase, got %+v", startRes.States)
	}

	deadline := time.Now().Add(5 * time.Second)
	var final protocol.HarnessUpgradeState
	for time.Now().Before(deadline) {
		st, stErr := mgr.Status(context.Background(), protocol.HarnessDroid)
		if stErr == nil && len(st.States) == 1 && !protocol.IsHarnessUpgradeActive(st.States[0].Phase) {
			final = st.States[0]
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if final.Phase != protocol.HarnessUpgradePhaseSucceeded {
		t.Fatalf("expected succeeded phase, got %+v", final)
	}
	if final.PreviousVersion != "1.17.2" || final.CurrentVersion != "1.37.0" {
		t.Fatalf("expected version 1.17.2 -> 1.37.0, got %+v", final)
	}
	if final.OutputTail == "" || final.CheckStatus != protocol.HarnessUpdateCheckUpToDate {
		t.Fatalf("expected clean output tail and up_to_date check_status, got %+v", final)
	}

	drv.mu.Lock()
	modelCalls := drv.modelCalls
	drv.mu.Unlock()
	if modelCalls == 0 {
		t.Fatalf("expected post-upgrade model catalog refresh to invoke DiscoverModels")
	}

	broadcastsMu.Lock()
	bCount := len(broadcasts)
	broadcastsMu.Unlock()
	if bCount < 2 {
		t.Fatalf("expected upgrade broadcasts, got %d", bCount)
	}
}

func TestHarnessUpgradeManagerCancel(t *testing.T) {
	drv := &fakeUpgradableDriver{
		kind:        protocol.HarnessOpenCode,
		displayName: "OpenCode",
		version:     "1.19.6",
		available:   true,
		supportsChk: true,
		supportsUpg: true,
	}
	orch := NewOrchestrator(OrchestratorConfig{Drivers: []adapter.Driver{drv}})
	defer func() { _ = orch.Close() }()

	mgr := NewHarnessUpgradeManager("host-test", orch, nil, nil)
	defer mgr.Close()

	started := make(chan struct{})
	mgr.runnerFn = func(ctx context.Context, plan adapter.HarnessUpgradePlan, onChunk func(string)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}

	if _, err := mgr.StartUpgrade(context.Background(), protocol.HarnessOpenCode, false); err != nil {
		t.Fatalf("StartUpgrade failed: %v", err)
	}
	<-started

	cancelRes, err := mgr.CancelUpgrade(context.Background(), protocol.HarnessOpenCode)
	if err != nil {
		t.Fatalf("CancelUpgrade failed: %v", err)
	}
	if len(cancelRes.States) != 1 || cancelRes.States[0].Phase != protocol.HarnessUpgradePhaseCancelled {
		t.Fatalf("expected cancelled phase, got %+v", cancelRes.States)
	}
}
