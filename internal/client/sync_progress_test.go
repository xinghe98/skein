package client

import (
	"math"
	"testing"
)

func TestSyncProgressPercent(t *testing.T) {
	tests := []struct {
		name      string
		localSeq  uint64
		targetSeq uint64
		wantPct   int
		wantOK    bool
	}{
		{name: "unknown_target_zero", localSeq: 0, targetSeq: 0, wantPct: 0, wantOK: false},
		{name: "unknown_target_nonzero_local", localSeq: 42, targetSeq: 0, wantPct: 0, wantOK: false},
		{name: "start_zero", localSeq: 0, targetSeq: 200, wantPct: 0, wantOK: true},
		{name: "small_fraction_floors_to_zero", localSeq: 1, targetSeq: 1000, wantPct: 0, wantOK: true},
		{name: "exact_twenty_percent", localSeq: 10, targetSeq: 50, wantPct: 20, wantOK: true},
		{name: "exact_seventy_five_percent", localSeq: 84, targetSeq: 112, wantPct: 75, wantOK: true},
		{name: "non_integer_floors", localSeq: 5, targetSeq: 7, wantPct: 71, wantOK: true},
		{name: "nearly_complete_never_claims_100", localSeq: 9999, targetSeq: 10000, wantPct: 99, wantOK: true},
		{name: "exact_complete", localSeq: 10000, targetSeq: 10000, wantPct: 100, wantOK: true},
		{name: "overshoot_clamps_to_100", localSeq: 12000, targetSeq: 10000, wantPct: 100, wantOK: true},
		{name: "large_uint64_no_overflow_in_progress", localSeq: math.MaxUint64 - 1, targetSeq: math.MaxUint64, wantPct: 99, wantOK: true},
		{name: "large_uint64_half", localSeq: math.MaxUint64 / 2, targetSeq: math.MaxUint64, wantPct: 50, wantOK: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotPct, gotOK := SyncProgressPercent(tc.localSeq, tc.targetSeq)
			if gotPct != tc.wantPct || gotOK != tc.wantOK {
				t.Fatalf("SyncProgressPercent(%d, %d) = (%d, %v), want (%d, %v)",
					tc.localSeq, tc.targetSeq, gotPct, gotOK, tc.wantPct, tc.wantOK)
			}
		})
	}
}
