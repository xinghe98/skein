package protocol

import "testing"

func TestEventAdvancesSessionActivityClassification(t *testing.T) {
	milestones := []EventType{
		EventSessionCreated,
		EventTurnStarted,
		EventTurnSteered,
		EventTurnCompleted,
		EventApprovalRequested,
		EventSessionError,
	}
	for _, typ := range milestones {
		if !EventAdvancesSessionActivity(typ) {
			t.Errorf("EventAdvancesSessionActivity(%q) = false, want true", typ)
		}
	}

	nonMilestones := []EventType{
		EventSessionUpdated,
		EventSessionDeleted,
		EventTurnQueued,
		EventMessageDelta,
		EventMessageCompleted,
		EventThoughtDelta,
		EventWorkLogEntry,
		EventToolCallStarted,
		EventToolCallUpdated,
		EventDiffUpdated,
		EventPlanUpdated,
		EventCommandsUpdated,
		EventApprovalResolved,
		EventPeerMessage,
		EventPeerPresenceUpdated,
		EventPeerOverlapUpdated,
		EventPeerPolicyUpdated,
	}
	for _, typ := range nonMilestones {
		if EventAdvancesSessionActivity(typ) {
			t.Errorf("EventAdvancesSessionActivity(%q) = true, want false", typ)
		}
	}
}
