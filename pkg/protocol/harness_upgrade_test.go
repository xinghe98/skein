package protocol

import "testing"

func TestNormalizeAndCompareHarnessVersions(t *testing.T) {
	if got := NormalizeHarnessVersion("omp/19.1.1"); got != "19.1.1" {
		t.Fatalf("NormalizeHarnessVersion(omp/19.1.1) = %q, want 19.1.1", got)
	}
	if got := NormalizeHarnessVersion("codex-cli 0.172.0"); got != "0.172.0" {
		t.Fatalf("NormalizeHarnessVersion(codex-cli 0.172.0) = %q, want 0.172.0", got)
	}
	if got := NormalizeHarnessVersion("v1.19.6"); got != "1.19.6" {
		t.Fatalf("NormalizeHarnessVersion(v1.19.6) = %q, want 1.19.6", got)
	}
	if cmp := CompareHarnessVersions("1.37.0", "1.17.2"); cmp <= 0 {
		t.Fatalf("expected 1.37.0 > 1.17.2, got %d", cmp)
	}
	if cmp := CompareHarnessVersions("omp/19.1.1", "19.1.1"); cmp != 0 {
		t.Fatalf("expected omp/19.1.1 == 19.1.1, got %d", cmp)
	}
	if cmp := CompareHarnessVersions("0.171.0", "0.172.0"); cmp >= 0 {
		t.Fatalf("expected 0.171.0 < 0.172.0, got %d", cmp)
	}
}

func TestStripANSIEscapesAndHelpers(t *testing.T) {
	raw := "\x1b[32mUpdating...\x1b[0m\r\nstep 1\rstep 2 done\n"
	got := StripANSIEscapes(raw)
	want := "Updating...\nstep 2 done\n"
	if got != want {
		t.Fatalf("StripANSIEscapes = %q, want %q", got, want)
	}
	if !IsStructuredHarness(HarnessCodex) || IsStructuredHarness(HarnessPTY) {
		t.Fatalf("IsStructuredHarness mismatch")
	}
	if !IsHarnessUpgradeActive(HarnessUpgradePhaseUpgrading) || IsHarnessUpgradeActive(HarnessUpgradePhaseIdle) {
		t.Fatalf("IsHarnessUpgradeActive mismatch")
	}
	count := CountHarnessUpdatesAvailable([]HarnessUpgradeState{
		{Kind: HarnessDroid, CheckStatus: HarnessUpdateCheckAvailable},
		{Kind: HarnessCodex, CheckStatus: HarnessUpdateCheckUpToDate},
		{Kind: HarnessOpenCode, CheckStatus: HarnessUpdateCheckAvailable},
	})
	if count != 2 {
		t.Fatalf("CountHarnessUpdatesAvailable = %d, want 2", count)
	}
}
