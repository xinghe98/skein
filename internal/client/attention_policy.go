package client

import "time"

// Canonical cross-platform timing and noise-suppression policy constants shared
// across Desktop and Mobile clients (Layer 1 single source of truth).
const (
	AttentionQuietWindowMs   = 1000
	AttentionQuietWindow     = AttentionQuietWindowMs * time.Millisecond
	AttentionReadDwellMs     = 1000
	AttentionReadDwell       = AttentionReadDwellMs * time.Millisecond
	AttentionEscalateRingMs  = 30_000
	AttentionEscalateRing    = AttentionEscalateRingMs * time.Millisecond
	AttentionEscalateNudgeMs = 120_000
	AttentionEscalateNudge   = AttentionEscalateNudgeMs * time.Millisecond
	AttentionChattyWindowMs  = 300_000
	AttentionChattyWindow    = AttentionChattyWindowMs * time.Millisecond
	AttentionChattyThreshold = 3
)

// EscalationTier classifies how urgently an unresolved attention wait should be
// surfaced across Desktop and Mobile badges/banners.
type EscalationTier string

const (
	EscalationNone  EscalationTier = "none"
	EscalationRing  EscalationTier = "ring"
	EscalationNudge EscalationTier = "nudge"
)

// EvaluateEscalationTier maps an elapsed waiting duration to its canonical
// escalation tier:
//   - < 30s:         EscalationNone
//   - [30s, 120s):   EscalationRing
//   - >= 120s:       EscalationNudge
func EvaluateEscalationTier(waitingDuration time.Duration) EscalationTier {
	if waitingDuration >= AttentionEscalateNudge {
		return EscalationNudge
	}
	if waitingDuration >= AttentionEscalateRing {
		return EscalationRing
	}
	return EscalationNone
}

// ShouldSuppressDoneInSight reports whether completion notifications/chimes
// should stay quiet because the user is actively viewing the completed thread
// in a focused app window and done-in-sight quiet mode is enabled.
func ShouldSuppressDoneInSight(viewingThread, appFocused, doneInSightQuiet bool) bool {
	return doneInSightQuiet && viewingThread && appFocused
}

// RecordAttentionPing prunes timestamps older than AttentionChattyWindow
// relative to now, appends now, and reports whether the resulting ping count
// meets or exceeds AttentionChattyThreshold (indicating the UI may offer a
// one-tap mute shortcut for a chatty session).
func RecordAttentionPing(history []time.Time, now time.Time) (pruned []time.Time, shouldOfferMute bool) {
	cutoff := now.Add(-AttentionChattyWindow)
	pruned = make([]time.Time, 0, len(history)+1)
	for _, ts := range history {
		if ts.IsZero() || ts.Before(cutoff) {
			continue
		}
		pruned = append(pruned, ts)
	}
	pruned = append(pruned, now)
	return pruned, len(pruned) >= AttentionChattyThreshold
}
