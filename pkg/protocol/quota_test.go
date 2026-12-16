package protocol

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMaskAccountLabel(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"alice.smith@gmail.com", "a***@gmail.com"},
		{"a@x.io", "a***@x.io"},
		{"l***@gmail.com", "l***@gmail.com"},
		{"an*", "an*"},
		{"org_1234567890", "or***90"},
		{"short", "sh***"},
		{"ab", "a***"},
	}
	for _, tc := range cases {
		if got := MaskAccountLabel(tc.in); got != tc.want {
			t.Errorf("MaskAccountLabel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestApplyElapsedQuotaResetsNeverFabricatesFullQuota(t *testing.T) {
	fetched := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	resetSoon := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	resetLater := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC)

	in := []UsageQuotaWindow{
		{
			ID:               "5h",
			Label:            "5h",
			UsedPercent:      56,
			RemainingPercent: 44,
			HasPercent:       true,
			ResetsAt:         &resetSoon,
			Status:           QuotaWindowOK,
		},
		{
			ID:               "weekly",
			Label:            "Weekly",
			UsedPercent:      85,
			RemainingPercent: 15,
			HasPercent:       true,
			ResetsAt:         &resetLater,
			Status:           QuotaWindowWarning,
		},
	}

	out := ApplyElapsedQuotaResets(in, &fetched, now)
	if len(out) != 2 {
		t.Fatalf("len(out) = %d, want 2", len(out))
	}
	// Expired 5h window must be marked reset_pending with NotReadSince and HasPercent=false.
	if out[0].NotReadSince == nil || !out[0].NotReadSince.Equal(resetSoon) {
		t.Fatalf("expired window NotReadSince = %v, want %v", out[0].NotReadSince, resetSoon)
	}
	if out[0].ResetsAt != nil {
		t.Fatalf("expired window ResetsAt = %v, want nil", out[0].ResetsAt)
	}
	if out[0].HasPercent || out[0].Status != QuotaWindowResetPending {
		t.Fatalf("expired window must not fabricate percent: %+v", out[0])
	}
	// Non-expired weekly window must remain intact.
	if out[1].RemainingPercent != 15 || !out[1].HasPercent || out[1].Status != QuotaWindowWarning {
		t.Fatalf("future window unexpectedly changed: %+v", out[1])
	}
	// Original slice must not be mutated.
	if !in[0].HasPercent || in[0].NotReadSince != nil {
		t.Fatalf("ApplyElapsedQuotaResets mutated input slice: %+v", in[0])
	}
}

func TestNormalizePlanLabelAndWindowStatus(t *testing.T) {
	if got := NormalizePlanLabel("promax"); got != "Pro Max" {
		t.Fatalf("NormalizePlanLabel(promax) = %q, want Pro Max", got)
	}
	if got := NormalizePlanLabel("self_serve_business_usage_based"); got != "Business" {
		t.Fatalf("NormalizePlanLabel(business) = %q, want Business", got)
	}
	if got := NormalizePlanLabel("unknown"); got != "" {
		t.Fatalf("NormalizePlanLabel(unknown) = %q, want empty", got)
	}

	now := time.Now().UTC()
	if got := ComputeQuotaWindowStatus(10, true, &now); got != QuotaWindowResetPending {
		t.Fatalf("status with NotReadSince = %q, want reset_pending", got)
	}
	if got := ComputeQuotaWindowStatus(100, true, nil); got != QuotaWindowExhausted {
		t.Fatalf("status at 100%% = %q, want exhausted", got)
	}
	if got := ComputeQuotaWindowStatus(82, true, nil); got != QuotaWindowWarning {
		t.Fatalf("status at 82%% = %q, want warning", got)
	}
	if got := ComputeQuotaWindowStatus(40, true, nil); got != QuotaWindowOK {
		t.Fatalf("status at 40%% = %q, want ok", got)
	}
	if got := ComputeQuotaWindowStatus(0, false, nil); got != QuotaWindowUnknown {
		t.Fatalf("status without percent = %q, want unknown", got)
	}
}

func TestUsageQuotasJSONRoundTripAndClone(t *testing.T) {
	now := time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC)
	resetAt := now.Add(3 * time.Hour)
	used := 12.5
	limit := 100.0
	rem := 87.5

	in := UsageQuotasResult{
		HostID: "host-local",
		Entries: []UsageQuotaEntry{
			{
				ID:           "host-local:codex",
				HostID:       "host-local",
				Harness:      HarnessCodex,
				Provider:     "openai",
				DisplayName:  "Codex CLI",
				Brand:        BrandCodex,
				AccountLabel: "a***@example.com",
				Plan:         "Plus",
				Status:       QuotaStatusReady,
				Source:       QuotaSourceCodexRPC,
				Windows: []UsageQuotaWindow{
					{
						ID:               "primary",
						Label:            "5h",
						WindowKind:       QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      15,
						RemainingPercent: 85,
						HasPercent:       true,
						AmountUsed:       &used,
						AmountLimit:      &limit,
						AmountRemaining:  &rem,
						Unit:             "usd",
						ResetsAt:         &resetAt,
						Status:           QuotaWindowOK,
					},
				},
				CreditsBalance:    "120 credits",
				ResetCreditsAvail: 1,
				FetchedAt:         &now,
			},
		},
		GeneratedAt: now,
	}

	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal UsageQuotasResult: %v", err)
	}
	var out UsageQuotasResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal UsageQuotasResult: %v", err)
	}
	if out.HostID != in.HostID || len(out.Entries) != 1 || len(out.Entries[0].Windows) != 1 {
		t.Fatalf("round-trip mismatch: %+v", out)
	}
	if MethodUsageQuotas != "usage.quotas" || NotifyUsageQuotasUpdated != "usage.quotas_updated" {
		t.Fatalf("unexpected method/notify constants: %q / %q", MethodUsageQuotas, NotifyUsageQuotasUpdated)
	}

	cloned := CloneUsageQuotasResult(&in)
	cloned.Entries[0].Windows[0].RemainingPercent = 1
	*cloned.Entries[0].Windows[0].AmountUsed = 99
	if in.Entries[0].Windows[0].RemainingPercent != 85 || *in.Entries[0].Windows[0].AmountUsed != 12.5 {
		t.Fatalf("CloneUsageQuotasResult aliased original pointers")
	}
}
