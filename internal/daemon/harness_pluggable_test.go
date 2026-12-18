package daemon

import (
	"context"
	"testing"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPluggableSixthHarnessEndToEnd(t *testing.T) {
	const sixthKind protocol.HarnessKind = "claude"
	protocol.RegisterHarnessDescriptor(protocol.HarnessDescriptor{
		Kind:                  sixthKind,
		DisplayName:           "Claude Code",
		ShortLabel:            "Claude",
		QuotaDisplayName:      "Claude Code",
		DefaultModelHint:      "claude acp",
		Brand:                 protocol.BrandAnthropic,
		Aliases:               []string{"claude-code"},
		Order:                 60,
		QuotaOrder:            60,
		FoldUnsupportedQuotas: true,
		Structured:            true,
	})
	defer protocol.UnregisterHarnessDescriptor(sixthKind)

	drv := &fakeUpgradableDriver{
		kind:        sixthKind,
		displayName: "Claude Code",
		version:     "2.1.66",
		available:   true,
		supportsChk: true,
		supportsUpg: true,
		checkRes: adapter.HarnessUpdateCheckResult{
			Status:        protocol.HarnessUpdateCheckAvailable,
			LatestVersion: "2.2.0",
		},
	}

	orch := NewOrchestrator(OrchestratorConfig{
		Drivers: []adapter.Driver{drv},
	})
	defer func() { _ = orch.Close() }()

	// 1. ProbeAll automatically enriches descriptor metadata (Brand, ShortLabel, Order, SupportsUpgrade)
	probed := orch.ProbeAll(context.Background())
	if len(probed) != 1 {
		t.Fatalf("expected 1 probed harness, got %d", len(probed))
	}
	hi := probed[0]
	if hi.Kind != sixthKind || hi.ShortLabel != "Claude" || hi.Brand != protocol.BrandAnthropic || hi.Order != 60 {
		t.Fatalf("expected descriptor metadata enriched on HarnessInfo, got %+v", hi)
	}
	if !hi.SupportsUpgrade || !hi.SupportsUpgradeCheck {
		t.Fatalf("expected SupportsUpgrade & SupportsUpgradeCheck true, got %+v", hi)
	}

	// 2. HarnessUpgradeManager automatically manages the 6th harness (including alias resolution!)
	mgr := NewHarnessUpgradeManager("host-plug", orch, map[string][]string{
		"claude-code": {"claude", "update"},
	}, nil)
	defer mgr.Close()

	res, err := mgr.CheckUpdates(context.Background(), sixthKind, true)
	if err != nil {
		t.Fatalf("CheckUpdates on 6th harness failed: %v", err)
	}
	if len(res.States) != 1 || res.States[0].CheckStatus != protocol.HarnessUpdateCheckAvailable || res.States[0].LatestVersion != "2.2.0" {
		t.Fatalf("unexpected upgrade check result for 6th harness: %+v", res.States)
	}

	// 3. UsageQuotaManager automatically handles 6th harness without QuotaFetcher as unsupported with descriptor display name
	qRes, err := orch.GetUsageQuotas(context.Background(), protocol.UsageQuotasParams{Harness: sixthKind})
	if err != nil {
		t.Fatalf("GetUsageQuotas on 6th harness failed: %v", err)
	}
	if len(qRes.Entries) != 1 || qRes.Entries[0].Harness != sixthKind || qRes.Entries[0].Status != protocol.QuotaStatusUnsupported {
		t.Fatalf("expected automatic unsupported quota entry for 6th harness, got %+v", qRes.Entries)
	}
	if qRes.Entries[0].DisplayName != "Claude Code" {
		t.Fatalf("expected descriptor quota display name 'Claude Code', got %q", qRes.Entries[0].DisplayName)
	}
}
