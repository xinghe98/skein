package client

import (
	"testing"
	"time"
)

func TestAttentionPolicyConstants(t *testing.T) {
	if AttentionQuietWindowMs != 1000 || AttentionQuietWindow != 1000*time.Millisecond {
		t.Fatalf("unexpected quiet window: %dms / %v", AttentionQuietWindowMs, AttentionQuietWindow)
	}
	if AttentionReadDwellMs != 1000 || AttentionReadDwell != 1000*time.Millisecond {
		t.Fatalf("unexpected read dwell: %dms / %v", AttentionReadDwellMs, AttentionReadDwell)
	}
	if AttentionEscalateRingMs != 30_000 || AttentionEscalateRing != 30*time.Second {
		t.Fatalf("unexpected ring threshold: %dms / %v", AttentionEscalateRingMs, AttentionEscalateRing)
	}
	if AttentionEscalateNudgeMs != 120_000 || AttentionEscalateNudge != 120*time.Second {
		t.Fatalf("unexpected nudge threshold: %dms / %v", AttentionEscalateNudgeMs, AttentionEscalateNudge)
	}
	if AttentionChattyWindowMs != 300_000 || AttentionChattyWindow != 5*time.Minute {
		t.Fatalf("unexpected chatty window: %dms / %v", AttentionChattyWindowMs, AttentionChattyWindow)
	}
	if AttentionChattyThreshold != 3 {
		t.Fatalf("unexpected chatty threshold: %d", AttentionChattyThreshold)
	}
}

func TestEvaluateEscalationTier(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		want EscalationTier
	}{
		{name: "negative clock skew", d: -5 * time.Second, want: EscalationNone},
		{name: "zero", d: 0, want: EscalationNone},
		{name: "just under ring", d: 30*time.Second - time.Millisecond, want: EscalationNone},
		{name: "exact ring boundary", d: 30 * time.Second, want: EscalationRing},
		{name: "mid ring", d: 75 * time.Second, want: EscalationRing},
		{name: "just under nudge", d: 120*time.Second - time.Millisecond, want: EscalationRing},
		{name: "exact nudge boundary", d: 120 * time.Second, want: EscalationNudge},
		{name: "long wait", d: 10 * time.Minute, want: EscalationNudge},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EvaluateEscalationTier(tc.d); got != tc.want {
				t.Fatalf("EvaluateEscalationTier(%v) = %q, want %q", tc.d, got, tc.want)
			}
		})
	}
}

func TestShouldSuppressDoneInSight(t *testing.T) {
	cases := []struct {
		viewing bool
		focused bool
		quiet   bool
		want    bool
	}{
		{true, true, true, true},
		{false, true, true, false},
		{true, false, true, false},
		{true, true, false, false},
		{false, false, false, false},
	}
	for _, tc := range cases {
		if got := ShouldSuppressDoneInSight(tc.viewing, tc.focused, tc.quiet); got != tc.want {
			t.Fatalf("ShouldSuppressDoneInSight(%v, %v, %v) = %v, want %v",
				tc.viewing, tc.focused, tc.quiet, got, tc.want)
		}
	}
}

func TestRecordAttentionPing(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// 1. First two pings stay below threshold.
	hist, offer := RecordAttentionPing(nil, base)
	if len(hist) != 1 || offer || !hist[0].Equal(base) {
		t.Fatalf("ping 1 = (%v, %v), want len=1 offer=false", hist, offer)
	}
	hist, offer = RecordAttentionPing(hist, base.Add(1*time.Minute))
	if len(hist) != 2 || offer {
		t.Fatalf("ping 2 = (%v, %v), want len=2 offer=false", hist, offer)
	}

	// 2. Third ping within 5m triggers shouldOfferMute.
	hist, offer = RecordAttentionPing(hist, base.Add(2*time.Minute))
	if len(hist) != 3 || !offer {
		t.Fatalf("ping 3 = (%v, %v), want len=3 offer=true", hist, offer)
	}

	// 3. Exact 5m boundary is kept; entries strictly older than 5m and zero timestamps are pruned.
	in := []time.Time{
		{},
		base.Add(-time.Nanosecond),        // strictly older than 5m at base+5m -> pruned
		base,                              // exact 5m boundary at base+5m -> kept
		base.Add(2 * time.Minute),         // within 5m -> kept
	}
	inCopy := append([]time.Time(nil), in...)
	pruned, offer := RecordAttentionPing(in, base.Add(5*time.Minute))
	if len(pruned) != 3 || !offer {
		t.Fatalf("boundary prune = (len=%d, offer=%v, vals=%v), want len=3 offer=true", len(pruned), offer, pruned)
	}
	// Caller slice must not be mutated.
	for i := range in {
		if !in[i].Equal(inCopy[i]) {
			t.Fatalf("caller history slice mutated at %d: %v -> %v", i, inCopy[i], in[i])
		}
	}

	// 4. After > 5m of quiet, old pings expire and offer drops back to false.
	prunedLater, offerLater := RecordAttentionPing(pruned, base.Add(11*time.Minute))
	if len(prunedLater) != 1 || offerLater {
		t.Fatalf("after expiry = (len=%d, offer=%v), want len=1 offer=false", len(prunedLater), offerLater)
	}
}
